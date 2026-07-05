package modem

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ATClient 通过串口设备（/dev/wwan0at0）发送 AT 命令。
// 高通基带的 AT 端口是字符设备，可直接读写。
type ATClient struct {
	port string
	mu   sync.Mutex
}

var errATNoFinal = errors.New("no final result code")

// NewATClient 创建 AT 客户端。port 形如 "/dev/wwan0at0"。
func NewATClient(port string) *ATClient {
	if port == "" {
		port = "/dev/wwan0at0"
	}
	return &ATClient{port: port}
}

// Send 发送一条 AT 命令，等待响应（含 OK/ERROR）或超时。
// 返回去掉命令回显和最终结果码（OK/ERROR）后的纯响应行。
func (a *ATClient) Send(cmd string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := a.sendOnce(cmd)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if !errors.Is(err, errATNoFinal) {
			return resp, err
		}
		time.Sleep(150 * time.Millisecond)
	}
	return "", lastErr
}

func (a *ATClient) sendOnce(cmd string) (string, error) {
	f, err := os.OpenFile(a.port, os.O_RDWR, 0)
	if err != nil {
		return "", fmt.Errorf("打开 %s: %w", a.port, err)
	}
	defer f.Close()

	// 清空接收缓冲区里的残留数据
	buf := make([]byte, 4096)
	for {
		f.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
		n, _ := f.Read(buf)
		if n == 0 {
			break
		}
	}

	// 发送命令（以 \r 结尾）
	if _, err := f.WriteString(cmd + "\r"); err != nil {
		return "", fmt.Errorf("写入命令: %w", err)
	}

	// 读响应，直到遇到 OK / ERROR / +CMS ERROR，或超时
	var resp strings.Builder
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		f.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, err := f.Read(buf)
		if n > 0 {
			resp.Write(buf[:n])
			s := resp.String()
			if strings.Contains(s, "OK\r\n") || strings.Contains(s, "ERROR\r\n") ||
				strings.Contains(s, "+CMS ERROR") || strings.Contains(s, "+CME ERROR") {
				break
			}
		}
		if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
			// 超时不算错误，继续读
			break
		}
	}

	return parseATResponse(cmd, resp.String())
}

// parseATResponse 清理 AT 响应：去掉命令回显、最终结果码，保留中间数据行。
func parseATResponse(cmd, resp string) (string, error) {
	var lines []string
	hasFinal := false
	var finalErr string
	for _, line := range splitATLines(resp) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// 跳过命令回显（如 "AT+CMGL=4"）
		if strings.HasPrefix(strings.ToUpper(line), strings.ToUpper(cmd)) {
			continue
		}
		upper := strings.ToUpper(line)
		switch {
		case upper == "OK":
			hasFinal = true
			continue
		case upper == "ERROR" || strings.HasPrefix(upper, "+CMS ERROR") || strings.HasPrefix(upper, "+CME ERROR"):
			hasFinal = true
			finalErr = line
			continue
		}
		lines = append(lines, line)
	}
	cleaned := strings.Join(lines, "\n")
	if finalErr != "" {
		return cleaned, fmt.Errorf("%s: %s", cmd, finalErr)
	}
	if !hasFinal {
		return cleaned, fmt.Errorf("%s: %w", cmd, errATNoFinal)
	}
	return cleaned, nil
}

func splitATLines(resp string) []string {
	resp = strings.ReplaceAll(resp, "\r\n", "\n")
	resp = strings.ReplaceAll(resp, "\r", "\n")
	return strings.Split(resp, "\n")
}

// InitSMSStorage 初始化短信存储：切到 ME + 开启 CNMI 上报。
// 返回执行结果摘要。
func (a *ATClient) InitSMSStorage() (string, error) {
	var results []string

	// 1. 设置首选存储为 SM（SIM/UIM），三个参数分别是 read/write/recv。
	// 这个高通 410 固件的 QMI WMS route 默认落在 UIM，优先看 SM 更不容易漏短信。
	if resp, err := a.Send(`AT+CPMS="SM","SM","SM"`); err != nil {
		return "", fmt.Errorf("CPMS: %w", err)
	} else {
		results = append(results, "CPMS: "+nonEmpty(resp))
	}

	// 2. 新短信指示模式：直接存到存储区并上报
	if resp, err := a.Send("AT+CNMI=2,1,0,0,0"); err != nil {
		return "", fmt.Errorf("CNMI: %w", err)
	} else {
		results = append(results, "CNMI: ok")
		_ = resp
	}

	// 3. 短信格式：文本模式（便于直接读取内容）
	if _, err := a.Send("AT+CMGF=1"); err != nil {
		return "", fmt.Errorf("CMGF: %w", err)
	}
	results = append(results, "CMGF: text mode")

	return strings.Join(results, "; "), nil
}

// ProbeSMS 检查当前 AT 端口是否能完成短信相关命令。
func (a *ATClient) ProbeSMS() error {
	if _, err := a.Send("AT"); err != nil {
		return err
	}
	if _, err := a.Send("AT+CMGF=1"); err != nil {
		return err
	}
	if _, err := a.Send(`AT+CPMS="SM","SM","SM"`); err != nil {
		return err
	}
	if _, err := a.Send(`AT+CMGL="ALL"`); err != nil {
		return err
	}
	return nil
}

// ListSMSAT 用 AT 命令读取所有短信（文本模式）。
// 返回解析后的短信列表，绕过 ModemManager。
func (a *ATClient) ListSMSAT() ([]SMS, error) {
	// 先确保文本模式
	if _, err := a.Send("AT+CMGF=1"); err != nil {
		return nil, err
	}

	stores := defaultSMSStores()
	if resp, err := a.Send("AT+CPMS=?"); err == nil {
		if parsed := parseCPMSSupportedStores(resp); len(parsed) > 0 {
			stores = parsed
		}
	}

	var list []SMS
	var firstErr error
	for _, store := range stores {
		if _, err := a.Send(fmt.Sprintf(`AT+CPMS="%s","%s","%s"`, store, store, store)); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		resp, err := a.Send(`AT+CMGL="ALL"`)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		list = append(list, parseCMGLTextWithStorage(resp, store)...)
	}
	if list == nil {
		if firstErr != nil {
			return nil, firstErr
		}
		return []SMS{}, nil
	}
	return list, nil
}

func defaultSMSStores() []string {
	return []string{"SM", "ME", "MT", "SR"}
}

func parseCPMSSupportedStores(resp string) []string {
	order := defaultSMSStores()
	found := make(map[string]bool)
	re := regexp.MustCompile(`"([A-Z]{2})"`)
	for _, match := range re.FindAllStringSubmatch(resp, -1) {
		found[strings.ToUpper(match[1])] = true
	}
	var stores []string
	for _, store := range order {
		if found[store] {
			stores = append(stores, store)
		}
	}
	return stores
}

func parseCMGLTextWithStorage(resp, store string) []SMS {
	list := parseCMGLText(resp)
	for i := range list {
		list[i].Storage = strings.ToLower(store)
	}
	return list
}

// parseCMGLText 解析 AT+CMGL 文本模式响应。
// 文本模式响应形如：
//
//	+CMGL: 1,"REC READ","10086","","24/07/05,14:30:00+32"
//	短信内容第一行
//	短信内容可能多行
//	+CMGL: 2,"REC UNREAD","10010","","24/07/05,14:31:00+32"
//	第二条内容
func parseCMGLText(resp string) []SMS {
	list := make([]SMS, 0)
	lines := strings.Split(resp, "\n")
	i := 0
	for i < len(lines) {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "+CMGL:") {
			i++
			continue
		}
		// 解析 +CMGL 头
		sms := parseCMGLHeader(line)
		i++
		// 收集后续非 +CMGL 行作为内容
		var content []string
		for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "+CMGL:") {
			content = append(content, lines[i])
			i++
		}
		sms.Text = strings.TrimSpace(strings.Join(content, "\n"))
		list = append(list, sms)
	}
	return list
}

// parseCMGLHeader 解析 +CMGL: 头部行。
// 形如: +CMGL: 1,"REC READ","10086","","24/07/05,14:30:00+32"
func parseCMGLHeader(line string) SMS {
	sms := SMS{}
	// 去掉 "+CMGL: " 前缀
	s := strings.TrimPrefix(line, "+CMGL:")
	s = strings.TrimSpace(s)
	// 按逗号分割，但引号内可能含逗号，简单按状态机切分
	fields := splitCSV(s)
	if len(fields) >= 1 {
		sms.Index = parseInt(strings.TrimSpace(fields[0]))
	}
	if len(fields) >= 2 {
		sms.State = strings.Trim(fields[1], `"`)
	}
	if len(fields) >= 3 {
		sms.Number = strings.Trim(fields[2], `"`)
	}
	// fields[3] 是 name（通常空）
	if len(fields) >= 5 {
		sms.Timestamp = strings.Trim(fields[4], `"`)
	}
	return sms
}

// splitCSV 简单的 CSV 切分（处理引号内的逗号）。
func splitCSV(s string) []string {
	var fields []string
	var cur strings.Builder
	inQuote := false
	for _, r := range s {
		switch {
		case r == '"':
			inQuote = !inQuote
			cur.WriteRune(r)
		case r == ',' && !inQuote:
			fields = append(fields, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	fields = append(fields, cur.String())
	return fields
}
