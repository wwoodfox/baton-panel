package modem

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// SMSListener 通过 D-Bus 监听 ModemManager 的 Messaging.Added 信号，
// 并辅以 15 秒轮询兜底，把收到的短信持久化到 JSON 文件。
type SMSListener struct {
	mu       sync.RWMutex
	cache    map[int]SMS // 内存缓存，index → SMS
	cacheFile string
	modemPath dbus.ObjectPath
	stop     context.CancelFunc
}

const (
	mmService    = "org.freedesktop.ModemManager1"
	mmMessaging  = "org.freedesktop.ModemManager1.Modem.Messaging"
	mmSMSIface   = "org.freedesktop.ModemManager1.Sms"
	dbusProps    = "org.freedesktop.DBus.Properties"
	smsStateReceived uint32 = 3
	pollInterval      = 15 * time.Second
)

// NewSMSListener 创建监听器。cacheFile 是持久化 JSON 路径，modemPath 如
// "/org/freedesktop/ModemManager1/Modem/0"。
func NewSMSListener(cacheFile, modemPath string) *SMSListener {
	l := &SMSListener{
		cache:     make(map[int]SMS),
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

	// 读 State（直接属性）
	stateVar, err := obj.GetProperty(mmSMSIface + ".State")
	if err != nil {
		return
	}
	state, ok := stateVar.Value().(uint32)
	if !ok || state != smsStateReceived {
		return
	}

	// Content 是 a{sv}（字典），含 Number/Text
	number := ""
	text := ""
	contentVar, err := obj.GetProperty(mmSMSIface + ".Content")
	if err == nil {
		if content, ok := contentVar.Value().(map[string]dbus.Variant); ok {
			if v, ok := content["Number"]; ok {
				number, _ = v.Value().(string)
			}
			if v, ok := content["Text"]; ok {
				text, _ = v.Value().(string)
			}
		}
	}

	// Properties 是 a{sv}，含 Timestamp/Smsc/Storage
	timestamp := ""
	smsc := ""
	storage := ""
	propsVar, err := obj.GetProperty(mmSMSIface + ".Properties")
	if err == nil {
		if props, ok := propsVar.Value().(map[string]dbus.Variant); ok {
			if v, ok := props["Timestamp"]; ok {
				timestamp, _ = v.Value().(string)
			}
			if v, ok := props["Smsc"]; ok {
				smsc, _ = v.Value().(string)
			}
			if v, ok := props["Storage"]; ok {
				storage, _ = v.Value().(string)
			}
		}
	}

	idx := smsIndexFromPath(string(path))
	sms := SMS{
		Index:     idx,
		Path:      string(path),
		Number:    number,
		Text:      text,
		Timestamp: timestamp,
		State:     "received",
		SMSC:      smsc,
		Storage:   storage,
	}

	l.mu.Lock()
	if existing, ok := l.cache[idx]; ok && !live {
		sms.Timestamp = existing.Timestamp
	}
	if live && timestamp == "" {
		sms.Timestamp = time.Now().Format("2006-01-02T15:04:05Z07:00")
	}
	l.cache[idx] = sms
	l.mu.Unlock()
	l.save()

	// live 收到后延迟删除（避免 ModemManager 一直占着 SMS 对象）
	if live {
		go func(p dbus.ObjectPath) {
			time.Sleep(5 * time.Second)
			conn.Object(mmService, p).Call(mmMessaging+".Delete", 0)
		}(path)
	}
}

// GetAll 返回所有已收到的短信（按时间倒序）。
func (l *SMSListener) GetAll() []SMS {
	l.mu.RLock()
	defer l.mu.RUnlock()
	list := make([]SMS, 0, len(l.cache))
	for _, s := range l.cache {
		list = append(list, s)
	}
	sortSMSByTimeDesc(list)
	return list
}

// Delete 从缓存删除一条。
func (l *SMSListener) Delete(idx int) {
	l.mu.Lock()
	delete(l.cache, idx)
	l.mu.Unlock()
	l.save()
}

// DeleteAll 清空缓存。
func (l *SMSListener) DeleteAll() int {
	l.mu.Lock()
	n := len(l.cache)
	l.cache = make(map[int]SMS)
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
		l.cache[s.Index] = s
	}
	l.mu.Unlock()
}
