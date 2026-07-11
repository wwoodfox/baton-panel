package modem

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// SMSListener 通过 D-Bus 监听 ModemManager 的 Messaging.Added 信号，
// 并辅以 15 秒轮询兜底，把收到的短信持久化到 JSON 文件。
type SMSListener struct {
	mu        sync.RWMutex
	cache     map[string]SMS // 内存缓存，stable ID → SMS
	cacheFile string
	modemPath dbus.ObjectPath
	stop      context.CancelFunc
}

const (
	mmService               = "org.freedesktop.ModemManager1"
	mmMessaging             = "org.freedesktop.ModemManager1.Modem.Messaging"
	mmSMSIface              = "org.freedesktop.ModemManager1.Sms"
	dbusProps               = "org.freedesktop.DBus.Properties"
	smsStateReceived uint32 = 3
	pollInterval            = 15 * time.Second
)

// NewSMSListener 创建监听器。cacheFile 是持久化 JSON 路径，modemPath 如
// "/org/freedesktop/ModemManager1/Modem/0"。
func NewSMSListener(cacheFile, modemPath string) *SMSListener {
	l := &SMSListener{
		cache:     make(map[string]SMS),
		cacheFile: cacheFile,
		modemPath: dbus.ObjectPath(modemPath),
	}
	l.load()
	return l
}

// Start 启动 D-Bus 信号监听 + 轮询兜底。阻塞调用，应在 goroutine 里跑。
func (l *SMSListener) Start(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	l.mu.Lock()
	l.stop = cancel
	l.mu.Unlock()

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if err := l.run(ctx); err != nil {
			time.Sleep(5 * time.Second)
		}
	}
}

// Stop 停止监听。
func (l *SMSListener) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stop != nil {
		l.stop()
	}
}

// run 连接 D-Bus，注册信号匹配，监听 + 轮询。
func (l *SMSListener) run(ctx context.Context) error {
	conn, err := dbus.SystemBus()
	if err != nil {
		return fmt.Errorf("连接系统总线: %w", err)
	}
	defer conn.Close()

	// 注册 Added 信号匹配
	match := fmt.Sprintf(
		"type='signal',sender='%s',interface='%s',member='Added',path='%s'",
		mmService, mmMessaging, l.modemPath,
	)
	if err := conn.BusObject().Call("org.freedesktop.DBus.AddMatch", 0, match).Err; err != nil {
		return fmt.Errorf("注册信号匹配: %w", err)
	}
	defer conn.BusObject().Call("org.freedesktop.DBus.RemoveMatch", 0, match)

	// 信号 channel
	ch := make(chan *dbus.Signal)
	conn.Signal(ch)

	// 启动时先轮询一次（拉取已存的短信）
	l.pollOnce(conn)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case sig := <-ch:
			// Added(o:path, b:received)
			if len(sig.Body) < 2 {
				continue
			}
			smsPath, ok := sig.Body[0].(dbus.ObjectPath)
			if !ok {
				continue
			}
			received, _ := sig.Body[1].(bool)
			if !received {
				continue
			}
			l.ingestSMS(conn, smsPath, true)
		case <-ticker.C:
			l.pollOnce(conn)
		}
	}
}

// pollOnce 扫描 ModemManager 的短信列表，把所有 received 状态的短信拉进来。
func (l *SMSListener) pollOnce(conn *dbus.Conn) {
	obj := conn.Object(mmService, l.modemPath)
	var paths []dbus.ObjectPath
	if err := obj.Call(mmMessaging+".List", 0).Store(&paths); err != nil {
		return
	}
	for _, p := range paths {
		l.ingestSMS(conn, p, false)
	}
}

// ingestSMS 从 SMS 对象读取属性，若是 received 则存入缓存。
func (l *SMSListener) ingestSMS(conn *dbus.Conn, path dbus.ObjectPath, live bool) {
	obj := conn.Object(mmService, path)

	props, err := readSMSDBusProperties(obj)
	if err != nil {
		return
	}
	sms, ok := smsFromDBusProperties(string(path), props)
	if !ok {
		return
	}

	if live && sms.Timestamp == "" {
		sms.Timestamp = time.Now().Format("2006-01-02T15:04:05Z07:00")
	}
	l.upsert(sms)
	l.save()

	// live 收到后延迟删除（避免 ModemManager 一直占着 SMS 对象）
	if live {
		go func(p dbus.ObjectPath) {
			time.Sleep(5 * time.Second)
			conn.Object(mmService, p).Call(mmMessaging+".Delete", 0)
		}(path)
	}
}

func (l *SMSListener) upsert(sms SMS) {
	l.mu.Lock()
	defer l.mu.Unlock()
	id := smsStableID(sms)
	sms.ID = id
	if existing, ok := l.cache[id]; ok {
		sms = mergeSMSFields(existing, sms)
		sms.ID = id
	}
	l.cache[id] = sms
}

func readSMSDBusProperties(obj dbus.BusObject) (map[string]dbus.Variant, error) {
	props := map[string]dbus.Variant{}
	if err := obj.Call(dbusProps+".GetAll", 0, mmSMSIface).Store(&props); err == nil {
		return props, nil
	}

	var firstErr error
	for _, name := range []string{"State", "Number", "Text", "Timestamp", "SMSC", "Smsc", "Storage", "Content", "Properties"} {
		v, err := obj.GetProperty(mmSMSIface + "." + name)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		props[name] = v
	}
	if _, ok := props["State"]; !ok && firstErr != nil {
		return nil, firstErr
	}
	return props, nil
}

func smsFromDBusProperties(path string, props map[string]dbus.Variant) (SMS, bool) {
	state, ok := uint32FromVariant(props["State"])
	if !ok || state != smsStateReceived {
		return SMS{}, false
	}
	idx := smsIndexFromPath(path)
	if idx < 0 {
		return SMS{}, false
	}

	sms := SMS{
		Index:   idx,
		Path:    path,
		State:   "received",
		Number:  firstStringProperty(props, "Number"),
		Text:    firstStringProperty(props, "Text"),
		SMSC:    firstStringProperty(props, "SMSC", "Smsc"),
		Storage: storageFromVariant(props["Storage"]),
	}
	sms.Timestamp = normalizeSMSTimestamp(firstStringProperty(props, "Timestamp"))

	if content, ok := mapFromVariant(props["Content"]); ok {
		if sms.Number == "" {
			sms.Number = firstStringProperty(content, "Number")
		}
		if sms.Text == "" {
			sms.Text = firstStringProperty(content, "Text")
		}
	}
	if legacyProps, ok := mapFromVariant(props["Properties"]); ok {
		if sms.Timestamp == "" {
			sms.Timestamp = normalizeSMSTimestamp(firstStringProperty(legacyProps, "Timestamp"))
		}
		if sms.SMSC == "" {
			sms.SMSC = firstStringProperty(legacyProps, "SMSC", "Smsc")
		}
		if sms.Storage == "" {
			sms.Storage = storageFromVariant(legacyProps["Storage"])
		}
	}

	return sms, true
}

func mergeSMSFields(existing, fresh SMS) SMS {
	if fresh.Number == "" {
		fresh.Number = existing.Number
	}
	if fresh.Text == "" {
		fresh.Text = existing.Text
	}
	if fresh.Timestamp == "" {
		fresh.Timestamp = existing.Timestamp
	}
	if fresh.State == "" {
		fresh.State = existing.State
	}
	if fresh.SMSC == "" {
		fresh.SMSC = existing.SMSC
	}
	if fresh.Storage == "" {
		fresh.Storage = existing.Storage
	}
	return fresh
}

func firstStringProperty(props map[string]dbus.Variant, keys ...string) string {
	for _, key := range keys {
		if v, ok := props[key]; ok {
			if s := stringFromVariant(v); s != "" {
				return s
			}
		}
	}
	return ""
}

func stringFromVariant(v dbus.Variant) string {
	switch value := v.Value().(type) {
	case string:
		return value
	case []byte:
		return string(value)
	default:
		return ""
	}
}

func uint32FromVariant(v dbus.Variant) (uint32, bool) {
	switch value := v.Value().(type) {
	case uint32:
		return value, true
	case uint16:
		return uint32(value), true
	case byte:
		return uint32(value), true
	case int32:
		if value >= 0 {
			return uint32(value), true
		}
	case int:
		if value >= 0 {
			return uint32(value), true
		}
	}
	return 0, false
}

func storageFromVariant(v dbus.Variant) string {
	if s := stringFromVariant(v); s != "" {
		return strings.ToLower(s)
	}
	u, ok := uint32FromVariant(v)
	if !ok {
		return ""
	}
	switch u {
	case 1:
		return "sm"
	case 2:
		return "me"
	case 3:
		return "mt"
	case 4:
		return "sr"
	case 5:
		return "bm"
	case 6:
		return "ta"
	default:
		return ""
	}
}

func mapFromVariant(v dbus.Variant) (map[string]dbus.Variant, bool) {
	switch value := v.Value().(type) {
	case map[string]dbus.Variant:
		return value, true
	case map[string]interface{}:
		out := make(map[string]dbus.Variant, len(value))
		for k, v := range value {
			out[k] = dbus.MakeVariant(v)
		}
		return out, true
	default:
		return nil, false
	}
}

// GetAll 返回所有已收到的短信（按时间倒序）。
func (l *SMSListener) GetAll() []SMS {
	l.mu.RLock()
	defer l.mu.RUnlock()
	list := make([]SMS, 0, len(l.cache))
	for _, s := range l.cache {
		if s.ID == "" {
			s.ID = smsStableID(s)
		}
		list = append(list, s)
	}
	sortSMSByTimeDesc(list)
	return list
}

// Delete 从缓存删除一条。
func (l *SMSListener) Delete(id string, idx int) {
	l.mu.Lock()
	if id != "" {
		delete(l.cache, id)
	} else {
		for key, sms := range l.cache {
			if sms.Index == idx {
				delete(l.cache, key)
			}
		}
	}
	l.mu.Unlock()
	l.save()
}

// DeleteAll 清空缓存。
func (l *SMSListener) DeleteAll() int {
	l.mu.Lock()
	n := len(l.cache)
	l.cache = make(map[string]SMS)
	l.mu.Unlock()
	l.save()
	return n
}

// save 持久化缓存到 JSON 文件。
func (l *SMSListener) save() {
	if l.cacheFile == "" {
		return
	}
	if dir := filepath.Dir(l.cacheFile); dir != "" {
		os.MkdirAll(dir, 0o755)
	}
	l.mu.RLock()
	list := make([]SMS, 0, len(l.cache))
	for _, s := range l.cache {
		if s.ID == "" {
			s.ID = smsStableID(s)
		}
		list = append(list, s)
	}
	l.mu.RUnlock()
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	os.WriteFile(l.cacheFile, data, 0o644)
}

// load 从 JSON 文件加载缓存。
func (l *SMSListener) load() {
	if l.cacheFile == "" {
		return
	}
	data, err := os.ReadFile(l.cacheFile)
	if err != nil {
		return
	}
	var list []SMS
	if err := json.Unmarshal(data, &list); err != nil {
		return
	}
	l.mu.Lock()
	for _, s := range list {
		if s.ID == "" {
			s.ID = smsStableID(s)
		}
		l.cache[s.ID] = s
	}
	l.mu.Unlock()
}

func smsStableID(s SMS) string {
	parts := []string{
		normalizeSMSTimestamp(s.Timestamp),
		strings.TrimSpace(s.Number),
		strings.TrimSpace(s.Text),
	}
	raw := strings.Join(parts, "\x00")
	if strings.Trim(raw, "\x00 ") == "" {
		raw = strings.TrimSpace(s.Path)
	}
	sum := sha1.Sum([]byte(raw))
	return fmt.Sprintf("sms-%x", sum[:])
}
