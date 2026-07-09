package modem

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	callPollInterval = 3 * time.Second
	maxCallHistory   = 50
)

// Call 描述一条 ModemManager 语音通话记录。
type Call struct {
	Index       int    `json:"index"`
	Path        string `json:"path"`
	Number      string `json:"number"`
	Direction   string `json:"direction"`   // incoming / outgoing / unknown
	State       string `json:"state"`       // ringing-in / active / terminated ...
	StateReason string `json:"stateReason"` // incoming-new / terminated ...
	StartedAt   string `json:"startedAt"`
	UpdatedAt   string `json:"updatedAt"`
	EndedAt     string `json:"endedAt"`
	Active      bool   `json:"active"`
	Missed      bool   `json:"missed"`
}

// CallMonitor 轮询 AT+CLCC 当前通话表，缓存最近通话和未接来电。
type CallMonitor struct {
	mu        sync.RWMutex
	cacheFile string
	history   []Call
	stop      context.CancelFunc
}

func NewCallMonitor(cacheFile string) *CallMonitor {
	m := &CallMonitor{cacheFile: cacheFile}
	m.load()
	return m
}

func (m *CallMonitor) Start(ctx context.Context, svc *Service) {
	ctx, cancel := context.WithCancel(ctx)
	m.mu.Lock()
	m.stop = cancel
	m.mu.Unlock()

	m.pollOnce(svc)
	ticker := time.NewTicker(callPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.pollOnce(svc)
		}
	}
}

func (m *CallMonitor) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stop != nil {
		m.stop()
	}
}

func (m *CallMonitor) pollOnce(svc *Service) {
	calls, err := svc.listCallsDirect()
	if err != nil {
		return
	}
	m.mu.Lock()
	m.history = applyCallSnapshot(m.history, calls, time.Now(), maxCallHistory)
	m.mu.Unlock()
	m.save()
}

func (m *CallMonitor) GetAll() []Call {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := append([]Call(nil), m.history...)
	if out == nil {
		out = []Call{}
	}
	sortCalls(out)
	return out
}

func (m *CallMonitor) ClearEnded() int {
	m.mu.Lock()
	var kept []Call
	cleared := 0
	for _, c := range m.history {
		if c.Active {
			kept = append(kept, c)
		} else {
			cleared++
		}
	}
	m.history = kept
	m.mu.Unlock()
	m.save()
	return cleared
}

func (m *CallMonitor) save() {
	if m.cacheFile == "" {
		return
	}
	if dir := filepath.Dir(m.cacheFile); dir != "" {
		os.MkdirAll(dir, 0o755)
	}
	m.mu.RLock()
	list := append([]Call(nil), m.history...)
	m.mu.RUnlock()
	if list == nil {
		list = []Call{}
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	os.WriteFile(m.cacheFile, data, 0o644)
}

func (m *CallMonitor) load() {
	if m.cacheFile == "" {
		return
	}
	data, err := os.ReadFile(m.cacheFile)
	if err != nil {
		return
	}
	var list []Call
	if err := json.Unmarshal(data, &list); err != nil {
		return
	}
	m.history = list
}

func (s *Service) SetCallMonitor(m *CallMonitor) {
	s.callMonitor = m
}

func (s *Service) ListCalls() ([]Call, error) {
	if s.callMonitor != nil {
		return s.callMonitor.GetAll(), nil
	}
	return s.listCallsDirect()
}

func (s *Service) ClearCallHistory() (int, error) {
	if s.callMonitor != nil {
		return s.callMonitor.ClearEnded(), nil
	}
	return 0, nil
}

func (s *Service) listCallsDirect() ([]Call, error) {
	idx, err := s.resolvedIndex()
	if err != nil {
		return nil, err
	}
	out, err := run("mmcli", "-m", strconv.Itoa(idx), "--command=AT+CLCC")
	if err != nil {
		return nil, err
	}
	calls := parseCLCCCalls(out)
	now := time.Now().Format(time.RFC3339)
	for i := range calls {
		if calls[i].StartedAt == "" {
			calls[i].StartedAt = now
		}
		if calls[i].UpdatedAt == "" {
			calls[i].UpdatedAt = now
		}
	}
	sortCalls(calls)
	return calls, nil
}

func parseVoiceCallList(out string) []string {
	re := regexp.MustCompile(`/org/freedesktop/ModemManager1/Call/\d+`)
	return re.FindAllString(out, -1)
}

func parseCLCCCalls(out string) []Call {
	calls := []Call{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		idx := strings.Index(line, "+CLCC:")
		if idx < 0 {
			continue
		}
		fields := parseCLCCFields(line[idx+len("+CLCC:"):])
		if len(fields) < 5 {
			continue
		}
		callID, err := strconv.Atoi(strings.TrimSpace(fields[0]))
		if err != nil {
			continue
		}
		if strings.TrimSpace(fields[3]) != "0" {
			continue
		}
		direction := normalizeCLCCDirection(fields[1])
		state := normalizeCLCCState(fields[2])
		reason := "unknown"
		if direction == "incoming" && (state == "ringing-in" || state == "waiting") {
			reason = "incoming-new"
		}
		number := ""
		if len(fields) >= 6 {
			number = nonEmpty(fields[5])
		}
		call := Call{
			Index:       callID,
			Path:        "at-clcc-" + strconv.Itoa(callID),
			Number:      number,
			Direction:   direction,
			State:       state,
			StateReason: reason,
			Active:      isActiveCallState(state),
			Missed:      isMissedCall(direction, state, reason),
		}
		calls = append(calls, call)
	}
	sortCalls(calls)
	return calls
}

func parseCLCCFields(raw string) []string {
	raw = strings.TrimSpace(raw)
	raw = strings.Trim(raw, "'")
	reader := csv.NewReader(strings.NewReader(raw))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	reader.LazyQuotes = true
	fields, err := reader.Read()
	if err != nil {
		return nil
	}
	for i := range fields {
		fields[i] = strings.TrimSpace(fields[i])
	}
	return fields
}

func parseCallFromKV(path string, kv map[string]string) Call {
	if p := nonEmpty(kv["call.dbus-path"]); p != "" {
		path = p
	}
	state := normalizeCallState(firstKV(kv, "call.properties.state", "call.state"))
	direction := normalizeCallDirection(firstKV(kv, "call.properties.direction", "call.direction"))
	reason := normalizeCallStateReason(firstKV(kv, "call.properties.state-reason", "call.state-reason"))
	return Call{
		Index:       callIndexFromPath(path),
		Path:        path,
		Number:      nonEmpty(firstKV(kv, "call.properties.number", "call.number")),
		Direction:   direction,
		State:       state,
		StateReason: reason,
		Active:      isActiveCallState(state),
		Missed:      isMissedCall(direction, state, reason),
	}
}

func applyCallSnapshot(history []Call, active []Call, now time.Time, limit int) []Call {
	stamp := now.Format(time.RFC3339)
	byPath := make(map[string]Call, len(history)+len(active))
	seen := make(map[string]bool, len(active))
	for _, call := range history {
		byPath[call.Path] = call
	}

	for _, fresh := range active {
		if fresh.Path == "" {
			continue
		}
		existing, ok := byPath[fresh.Path]
		if ok {
			if fresh.StartedAt == "" {
				fresh.StartedAt = existing.StartedAt
			}
			if fresh.Number == "" {
				fresh.Number = existing.Number
			}
			if fresh.Direction == "" || fresh.Direction == "unknown" {
				fresh.Direction = existing.Direction
			}
		}
		if fresh.StartedAt == "" {
			fresh.StartedAt = stamp
		}
		fresh.UpdatedAt = stamp
		fresh.EndedAt = ""
		fresh.Active = true
		fresh.Missed = false
		byPath[fresh.Path] = fresh
		seen[fresh.Path] = true
	}

	for path, call := range byPath {
		if !call.Active || seen[path] {
			continue
		}
		missed := isUnansweredIncoming(call)
		call.Active = false
		call.UpdatedAt = stamp
		call.EndedAt = stamp
		if call.State == "" || isActiveCallState(call.State) {
			call.State = "terminated"
		}
		call.Missed = missed
		byPath[path] = call
	}

	next := make([]Call, 0, len(byPath))
	for _, call := range byPath {
		next = append(next, call)
	}
	sortCalls(next)
	if limit > 0 && len(next) > limit {
		next = next[:limit]
	}
	return next
}

func sortCalls(calls []Call) {
	sort.SliceStable(calls, func(i, j int) bool {
		return calls[i].UpdatedAt > calls[j].UpdatedAt
	})
}

func callIndexFromPath(path string) int {
	re := regexp.MustCompile(`/Call/(\d+)$`)
	m := re.FindStringSubmatch(path)
	if len(m) < 2 {
		return -1
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return -1
	}
	return n
}

func firstKV(kv map[string]string, keys ...string) string {
	for _, key := range keys {
		if v := nonEmpty(kv[key]); v != "" {
			return v
		}
	}
	return ""
}

func normalizeCallDirection(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "1":
		return "incoming"
	case "2":
		return "outgoing"
	case "incoming", "outgoing":
		return s
	default:
		return "unknown"
	}
}

func normalizeCLCCDirection(s string) string {
	s = strings.TrimSpace(s)
	switch s {
	case "0":
		return "outgoing"
	case "1":
		return "incoming"
	default:
		return "unknown"
	}
}

func normalizeCLCCState(s string) string {
	s = strings.TrimSpace(s)
	switch s {
	case "0":
		return "active"
	case "1":
		return "held"
	case "2":
		return "dialing"
	case "3":
		return "ringing-out"
	case "4":
		return "ringing-in"
	case "5":
		return "waiting"
	default:
		return "unknown"
	}
}

func normalizeCallState(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "_", "-")
	switch s {
	case "0":
		return "unknown"
	case "1":
		return "dialing"
	case "2":
		return "ringing-out"
	case "3":
		return "ringing-in"
	case "4":
		return "active"
	case "5":
		return "held"
	case "6":
		return "waiting"
	case "7":
		return "terminated"
	case "":
		return "unknown"
	default:
		return s
	}
}

func normalizeCallStateReason(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "_", "-")
	switch s {
	case "0":
		return "unknown"
	case "1":
		return "outgoing-started"
	case "2":
		return "incoming-new"
	case "3":
		return "accepted"
	case "4":
		return "terminated"
	case "5":
		return "refused-or-busy"
	case "6":
		return "error"
	case "7":
		return "audio-setup-failed"
	case "8":
		return "transferred"
	case "9":
		return "deflected"
	case "":
		return "unknown"
	default:
		return s
	}
}

func isActiveCallState(state string) bool {
	switch state {
	case "terminated", "unknown", "":
		return false
	default:
		return true
	}
}

func isMissedCall(direction, state, reason string) bool {
	return direction == "incoming" && state == "terminated" && (reason == "incoming-new" || reason == "refused-or-busy")
}

func isUnansweredIncoming(call Call) bool {
	if call.Direction != "incoming" {
		return false
	}
	switch call.State {
	case "active", "held":
		return false
	default:
		return true
	}
}
