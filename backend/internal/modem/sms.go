package modem

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// SMS 描述一条短信。
type SMS struct {
	ID        string `json:"id"`
	Index     int    `json:"index"`
	Path      string `json:"path"`
	Number    string `json:"number"`    // 发送方号码
	Text      string `json:"text"`      // 短信内容
	Timestamp string `json:"timestamp"` // 接收时间
	State     string `json:"state"`     // received / sent / pending
	SMSC      string `json:"smsc"`      // 短信中心
	Storage   string `json:"storage"`   // sm / me
}

// ListSMS 列出所有短信。
// 优先用 D-Bus 监听器的内存缓存（实时、不依赖 mmcli 轮询），失败回退 mmcli。
func (s *Service) ListSMS() ([]SMS, error) {
	// 方式 1: D-Bus 监听器缓存（推荐）
	if s.listener != nil {
		return s.listener.GetAll(), nil
	}
	// 方式 2: mmcli 回退
	idx, err := s.resolvedIndex()
	if err != nil {
		return nil, err
	}
	out, err := run("mmcli", "-m", strconv.Itoa(idx), "--messaging-list-sms", "-K")
	if err != nil {
		return nil, err
	}
	paths := parseSMSList(out)
	if len(paths) == 0 {
		return []SMS{}, nil
	}
	var list []SMS
	for _, p := range paths {
		sms, err := s.getSMS(p)
		if err != nil {
			continue
		}
		list = append(list, sms)
	}
	sortSMSByTimeDesc(list)
	return list, nil
}

// InitSMS 触发监听器立即轮询一次，并返回当前状态。
func (s *Service) InitSMS() (string, error) {
	if s.listener == nil {
		return "listener 未启用", nil
	}
	list := s.listener.GetAll()
	return fmt.Sprintf("D-Bus 监听已启用，缓存 %d 条短信", len(list)), nil
}

// parseSMSList 从 --messaging-list-sms -K 输出提取所有 SMS path。
// 输出形如: sms-list[1]: /org/freedesktop/ModemManager1/SMS/0
func parseSMSList(out string) []string {
	var paths []string
	re := regexp.MustCompile(`/org/freedesktop/ModemManager1/SMS/\d+`)
	for _, m := range re.FindAllString(out, -1) {
		paths = append(paths, m)
	}
	return paths
}

// getSMS 用 mmcli -s <idx> -K 获取单条短信详情。
func (s *Service) getSMS(path string) (SMS, error) {
	idx := smsIndexFromPath(path)
	if idx < 0 {
		return SMS{}, errInvalidSMSPath
	}
	out, err := run("mmcli", "-s", strconv.Itoa(idx), "-K")
	if err != nil {
		return SMS{}, err
	}
	kv := parseKV(out)
	sms := SMS{
		Index:     idx,
		Path:      path,
		Number:    nonEmpty(kv["sms.content.number"]),
		Text:      nonEmpty(kv["sms.content.text"]),
		Timestamp: normalizeSMSTimestamp(nonEmpty(kv["sms.properties.timestamp"])),
		State:     nonEmpty(kv["sms.properties.state"]),
		SMSC:      nonEmpty(kv["sms.properties.smsc"]),
		Storage:   nonEmpty(kv["sms.properties.storage"]),
	}
	// 短信内容字段可能是 sms.content.text 或 sms.PDU
	if sms.Text == "" {
		sms.Text = nonEmpty(kv["sms.content.text"])
	}
	return sms, nil
}

// smsIndexFromPath 从 /org/freedesktop/ModemManager1/SMS/12 提取 12。
func smsIndexFromPath(path string) int {
	re := regexp.MustCompile(`/SMS/(\d+)$`)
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

// DeleteSMS 删除指定短信。优先走 listener 缓存，回退 mmcli。
func (s *Service) DeleteSMS(id string, smsIdx int, storage string) error {
	if s.listener != nil {
		s.listener.Delete(id, smsIdx)
	}
	_, err := run("mmcli", "-s", strconv.Itoa(smsIdx), "--delete")
	return err
}

// DeleteAllSMS 清空所有短信。
func (s *Service) DeleteAllSMS() (int, error) {
	if s.listener != nil {
		n := s.listener.DeleteAll()
		// 再尝试用 mmcli 清理 modem 上的残留
		idx, err := s.resolvedIndex()
		if err == nil {
			out, _ := run("mmcli", "-m", strconv.Itoa(idx), "--messaging-list-sms", "-K")
			for _, p := range parseSMSList(out) {
				if i := smsIndexFromPath(p); i >= 0 {
					run("mmcli", "-s", strconv.Itoa(i), "--delete")
				}
			}
		}
		return n, nil
	}
	// 回退：纯 mmcli
	list, err := s.ListSMS()
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, sms := range list {
		if err := s.DeleteSMS(sms.ID, sms.Index, sms.Storage); err == nil {
			deleted++
		}
	}
	return deleted, nil
}

// sortSMSByTimeDesc 按时间倒序排序（新短信在前）。
// 时间格式形如 "2026-07-05T14:30:00+08:00"，无法解析的排到最后。
func sortSMSByTimeDesc(list []SMS) {
	// 简单冒泡：稳定且数据量小
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			if parseSMSTime(list[j].Timestamp).After(parseSMSTime(list[i].Timestamp)) {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
}

// parseSMSTime 解析短信时间戳。
func parseSMSTime(s string) time.Time {
	s = normalizeSMSTimestamp(s)
	if s == "" {
		return time.Time{}
	}
	// 尝试 RFC3339（带时区）
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	// 尝试 "2006-01-02T15:04:05" （无时区）
	if t, err := time.Parse("2006-01-02T15:04:05", s); err == nil {
		return t
	}
	// 尝试 "2006-01-02 15:04:05"
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t
	}
	return time.Time{}
}

func normalizeSMSTimestamp(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	shortTZ := regexp.MustCompile(`([T ][0-9]{2}:[0-9]{2}:[0-9]{2})([+-][0-9]{2})$`)
	if shortTZ.MatchString(s) {
		return s + ":00"
	}
	return s
}

// errInvalidSMSPath 表示短信路径无法解析索引。
var errInvalidSMSPath = &invalidPathError{}

type invalidPathError struct{}

func (e *invalidPathError) Error() string { return "无效的 SMS path" }
