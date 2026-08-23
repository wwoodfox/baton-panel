package proxy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

const defaultMihomoConfigPath = "/etc/mihomo/config.yaml"

// Catalog persists the nodes that belong to the transparent proxy selector.
// It deliberately never returns proxy credentials to the panel.
type Catalog interface {
	List(context.Context) ([]Node, error)
	Add(context.Context, string) (Node, error)
	Delete(context.Context, string) error
}

// DirectClient is a hotspot client that remains handled by Mihomo DNS while
// its outbound traffic uses the direct policy.
type DirectClient struct {
	IP string `json:"ip"`
}

// ClientPolicy manages source-IP exceptions ahead of the default proxy rule.
type ClientPolicy interface {
	ListDirectClients(context.Context) ([]DirectClient, error)
	AddDirectClient(context.Context, string) (DirectClient, error)
	DeleteDirectClient(context.Context, string) error
}

type catalogService interface {
	Active(context.Context, string) (bool, error)
	Restart(context.Context, string) error
}

type mihomoCatalogService struct{}

func (mihomoCatalogService) Active(ctx context.Context, service string) (bool, error) {
	return systemdService{}.Active(ctx, service)
}

func (mihomoCatalogService) Restart(ctx context.Context, service string) error {
	output, err := exec.CommandContext(ctx, "systemctl", "restart", service).CombinedOutput()
	if err != nil {
		return fmt.Errorf("重启代理服务 %q 失败: %s", service, strings.TrimSpace(string(output)))
	}
	return nil
}

// MihomoCatalog updates only the proxy list and its selector references. The
// rest of the Mihomo configuration remains intact, regardless of whether the
// source file uses JSON or YAML syntax.
type MihomoCatalog struct {
	path     string
	selector string
	service  string
	system   catalogService
	mu       sync.Mutex
}

type CatalogOption func(*MihomoCatalog)

func WithCatalogService(service catalogService) CatalogOption {
	return func(c *MihomoCatalog) {
		if service != nil {
			c.system = service
		}
	}
}

func NewMihomoCatalog(path, selector, service string, opts ...CatalogOption) *MihomoCatalog {
	if strings.TrimSpace(path) == "" {
		path = defaultMihomoConfigPath
	}
	if strings.TrimSpace(selector) == "" {
		selector = defaultSelector
	}
	if strings.TrimSpace(service) == "" {
		service = "mihomo"
	}
	catalog := &MihomoCatalog{
		path:     path,
		selector: selector,
		service:  service,
		system:   mihomoCatalogService{},
	}
	for _, opt := range opts {
		opt(catalog)
	}
	return catalog
}

func (c *MihomoCatalog) List(ctx context.Context) ([]Node, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	config, _, err := c.readConfig()
	if err != nil {
		return nil, err
	}
	return nodesForSelector(config, c.selector)
}

func (c *MihomoCatalog) Add(ctx context.Context, rawURI string) (Node, error) {
	entry, node, err := parseNodeURI(rawURI)
	if err != nil {
		return Node{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	err = c.mutate(ctx, func(config map[string]any) error {
		proxies, err := proxyEntries(config)
		if err != nil {
			return err
		}
		for _, proxy := range proxies {
			if stringValue(proxy["name"]) == node.Tag {
				return fmt.Errorf("代理节点 %q 已存在", node.Tag)
			}
		}

		group, err := selectorGroup(config, c.selector)
		if err != nil {
			return err
		}
		groupNodes, err := groupNodeNames(group)
		if err != nil {
			return err
		}
		config["proxies"] = append(proxies, entry)
		group["proxies"] = append(groupNodes, node.Tag)
		return nil
	})
	if err != nil {
		return Node{}, err
	}
	return node, nil
}

func (c *MihomoCatalog) Delete(ctx context.Context, tag string) error {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return errors.New("代理节点不能为空")
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mutate(ctx, func(config map[string]any) error {
		proxies, err := proxyEntries(config)
		if err != nil {
			return err
		}
		found := false
		filtered := make([]map[string]any, 0, len(proxies))
		for _, proxy := range proxies {
			if stringValue(proxy["name"]) == tag {
				found = true
				continue
			}
			filtered = append(filtered, proxy)
		}
		if !found {
			return fmt.Errorf("未找到代理节点 %q", tag)
		}

		config["proxies"] = proxyMapsToValues(filtered)
		groups, err := proxyGroups(config)
		if err != nil {
			return err
		}
		for _, group := range groups {
			names, err := groupNodeNames(group)
			if err != nil {
				return err
			}
			updated := make([]string, 0, len(names))
			for _, name := range names {
				if name != tag {
					updated = append(updated, name)
				}
			}
			group["proxies"] = updated
		}
		return nil
	})
}

func (c *MihomoCatalog) ListDirectClients(ctx context.Context) ([]DirectClient, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	config, _, err := c.readConfig()
	if err != nil {
		return nil, err
	}
	return directClients(config)
}

func (c *MihomoCatalog) AddDirectClient(ctx context.Context, rawIP string) (DirectClient, error) {
	client, err := parseDirectClient(rawIP)
	if err != nil {
		return DirectClient{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	err = c.mutate(ctx, func(config map[string]any) error {
		rules, err := configRules(config)
		if err != nil {
			return err
		}
		for _, rule := range rules {
			if isDirectClientRule(rule, client.IP) {
				return fmt.Errorf("客户端 %s 已设为直连", client.IP)
			}
		}

		directRule := directClientRule(client.IP)
		updated := make([]string, 0, len(rules)+1)
		updated = append(updated, directRule)
		updated = append(updated, rules...)
		config["rules"] = stringsToValues(updated)
		return nil
	})
	if err != nil {
		return DirectClient{}, err
	}
	return client, nil
}

func (c *MihomoCatalog) DeleteDirectClient(ctx context.Context, rawIP string) error {
	client, err := parseDirectClient(rawIP)
	if err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mutate(ctx, func(config map[string]any) error {
		rules, err := configRules(config)
		if err != nil {
			return err
		}
		found := false
		updated := make([]string, 0, len(rules))
		for _, rule := range rules {
			if isDirectClientRule(rule, client.IP) {
				found = true
				continue
			}
			updated = append(updated, rule)
		}
		if !found {
			return fmt.Errorf("客户端 %s 未设置直连", client.IP)
		}
		config["rules"] = stringsToValues(updated)
		return nil
	})
}

func (c *MihomoCatalog) mutate(ctx context.Context, change func(map[string]any) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	config, original, err := c.readConfig()
	if err != nil {
		return err
	}
	if err := change(config); err != nil {
		return err
	}
	active, err := c.system.Active(ctx, c.service)
	if err != nil {
		return err
	}

	updated, err := yaml.Marshal(config)
	if err != nil {
		return fmt.Errorf("编码 Mihomo 配置失败: %w", err)
	}
	if err := c.writeConfig(updated); err != nil {
		return err
	}
	if !active {
		return nil
	}
	if err := c.system.Restart(ctx, c.service); err == nil {
		return nil
	} else {
		restartErr := err
		if restoreErr := c.writeConfig(original); restoreErr != nil {
			return fmt.Errorf("新配置无法启动，恢复原配置失败: %w", restoreErr)
		}
		if restoreErr := c.system.Restart(ctx, c.service); restoreErr != nil {
			return fmt.Errorf("新配置无法启动且回滚失败: %w", restoreErr)
		}
		return fmt.Errorf("新配置无法启动，已恢复原配置: %w", restartErr)
	}
}

func (c *MihomoCatalog) readConfig() (map[string]any, []byte, error) {
	raw, err := os.ReadFile(c.path)
	if err != nil {
		return nil, nil, fmt.Errorf("读取 Mihomo 配置失败: %w", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal(raw, &config); err != nil {
		return nil, nil, fmt.Errorf("解析 Mihomo 配置失败: %w", err)
	}
	if config == nil {
		return nil, nil, errors.New("Mihomo 配置为空")
	}
	return config, raw, nil
}

func (c *MihomoCatalog) writeConfig(content []byte) error {
	info, err := os.Stat(c.path)
	if err != nil {
		return fmt.Errorf("读取 Mihomo 配置权限失败: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(c.path), ".baton-panel-mihomo-*")
	if err != nil {
		return fmt.Errorf("创建临时配置失败: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(info.Mode()); err != nil {
		_ = temp.Close()
		return fmt.Errorf("设置临时配置权限失败: %w", err)
	}
	if _, err := temp.Write(content); err != nil {
		_ = temp.Close()
		return fmt.Errorf("写入临时配置失败: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("关闭临时配置失败: %w", err)
	}
	if err := os.Rename(tempPath, c.path); err != nil {
		return fmt.Errorf("替换 Mihomo 配置失败: %w", err)
	}
	return nil
}

func nodesForSelector(config map[string]any, selector string) ([]Node, error) {
	proxies, err := proxyEntries(config)
	if err != nil {
		return nil, err
	}
	known := make(map[string]map[string]any, len(proxies))
	for _, proxy := range proxies {
		known[stringValue(proxy["name"])] = proxy
	}
	group, err := selectorGroup(config, selector)
	if err != nil {
		return nil, err
	}
	names, err := groupNodeNames(group)
	if err != nil {
		return nil, err
	}
	nodes := make([]Node, 0, len(names))
	for _, name := range names {
		if proxy, ok := known[name]; ok {
			nodes = append(nodes, Node{Tag: name, Type: displayProxyType(stringValue(proxy["type"]))})
		}
	}
	return nodes, nil
}

func proxyEntries(config map[string]any) ([]map[string]any, error) {
	values, ok := config["proxies"].([]any)
	if !ok {
		return nil, errors.New("Mihomo 配置缺少 proxies")
	}
	entries := make([]map[string]any, 0, len(values))
	for _, value := range values {
		entry, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("Mihomo proxies 配置格式不正确")
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func proxyMapsToValues(entries []map[string]any) []any {
	values := make([]any, 0, len(entries))
	for _, entry := range entries {
		values = append(values, entry)
	}
	return values
}

func proxyGroups(config map[string]any) ([]map[string]any, error) {
	values, ok := config["proxy-groups"].([]any)
	if !ok {
		return nil, errors.New("Mihomo 配置缺少 proxy-groups")
	}
	groups := make([]map[string]any, 0, len(values))
	for _, value := range values {
		group, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("Mihomo proxy-groups 配置格式不正确")
		}
		groups = append(groups, group)
	}
	return groups, nil
}

func selectorGroup(config map[string]any, selector string) (map[string]any, error) {
	groups, err := proxyGroups(config)
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		if stringValue(group["name"]) == selector {
			return group, nil
		}
	}
	return nil, fmt.Errorf("Mihomo 配置中未找到选择器 %q", selector)
}

func groupNodeNames(group map[string]any) ([]string, error) {
	values, ok := group["proxies"].([]any)
	if !ok {
		return nil, errors.New("代理选择器的 proxies 配置格式不正确")
	}
	names := make([]string, 0, len(values))
	for _, value := range values {
		name := stringValue(value)
		if name == "" {
			return nil, errors.New("代理选择器包含无效节点")
		}
		names = append(names, name)
	}
	return names, nil
}

func configRules(config map[string]any) ([]string, error) {
	values, ok := config["rules"].([]any)
	if !ok {
		return nil, errors.New("Mihomo 配置缺少 rules")
	}
	rules := make([]string, 0, len(values))
	for _, value := range values {
		rule := stringValue(value)
		if rule == "" {
			return nil, errors.New("Mihomo rules 配置格式不正确")
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func stringsToValues(items []string) []any {
	values := make([]any, 0, len(items))
	for _, item := range items {
		values = append(values, item)
	}
	return values
}

func directClients(config map[string]any) ([]DirectClient, error) {
	rules, err := configRules(config)
	if err != nil {
		return nil, err
	}
	clients := make([]DirectClient, 0)
	for _, rule := range rules {
		parts := strings.Split(rule, ",")
		if len(parts) < 3 || !strings.EqualFold(strings.TrimSpace(parts[0]), "SRC-IP-CIDR") || !strings.EqualFold(strings.TrimSpace(parts[2]), "DIRECT") {
			continue
		}
		prefix, err := netip.ParsePrefix(strings.TrimSpace(parts[1]))
		if err != nil || !prefix.Addr().Is4() || prefix.Bits() != 32 {
			continue
		}
		clients = append(clients, DirectClient{IP: prefix.Addr().String()})
	}
	return clients, nil
}

func parseDirectClient(rawIP string) (DirectClient, error) {
	address, err := netip.ParseAddr(strings.TrimSpace(rawIP))
	if err != nil || !address.Is4() || address.IsUnspecified() || address.IsLoopback() || address.IsMulticast() {
		return DirectClient{}, errors.New("客户端 IPv4 地址无效")
	}
	return DirectClient{IP: address.String()}, nil
}

func directClientRule(ip string) string {
	return "SRC-IP-CIDR," + ip + "/32,DIRECT"
}

func isDirectClientRule(rule, ip string) bool {
	return strings.EqualFold(strings.ReplaceAll(strings.TrimSpace(rule), " ", ""), directClientRule(ip))
}

func parseNodeURI(raw string) (map[string]any, Node, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(raw), "vmess://") {
		return parseVMessURI(raw)
	}
	if strings.HasPrefix(strings.ToLower(raw), "vless://") {
		return parseVLESSURI(raw)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, Node{}, fmt.Errorf("解析代理链接失败: %w", err)
	}
	protocol := strings.ToLower(parsed.Scheme)
	if protocol != "hysteria2" && protocol != "anytls" {
		return nil, Node{}, errors.New("目前仅支持 hysteria2://、anytls://、vmess://（HTTP）和 vless://（WebSocket）链接")
	}
	if parsed.Hostname() == "" {
		return nil, Node{}, errors.New("代理链接缺少服务器地址")
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || port < 1 || port > 65535 {
		return nil, Node{}, errors.New("代理链接端口无效")
	}
	if parsed.User == nil || parsed.User.Username() == "" {
		return nil, Node{}, errors.New("代理链接缺少密码")
	}

	name := strings.TrimSpace(parsed.Fragment)
	if name == "" {
		name = protocol + "-" + parsed.Hostname()
	}
	query := parsed.Query()
	entry := map[string]any{
		"name":             name,
		"type":             protocol,
		"server":           parsed.Hostname(),
		"port":             port,
		"password":         parsed.User.Username(),
		"udp":              queryBool(query.Get("udp"), true),
		"skip-cert-verify": queryBool(query.Get("insecure"), false),
	}
	if sni := firstValue(query.Get("sni"), query.Get("peer")); sni != "" {
		entry["sni"] = sni
	}
	if alpn := splitComma(query.Get("alpn")); len(alpn) > 0 {
		entry["alpn"] = alpn
	}

	switch protocol {
	case "hysteria2":
		if ports := strings.TrimSpace(query.Get("mport")); ports != "" {
			entry["ports"] = ports
		}
		if fingerprint := strings.TrimSpace(query.Get("hpkp")); fingerprint != "" {
			entry["fingerprint"] = fingerprint
		}
	case "anytls":
		if fingerprint := strings.TrimSpace(query.Get("fingerprint")); fingerprint != "" {
			entry["client-fingerprint"] = fingerprint
		}
	}

	return entry, Node{Tag: name, Type: displayProxyType(protocol)}, nil
}

func parseVMessURI(raw string) (map[string]any, Node, error) {
	payload := raw[len("vmess://"):]
	if entry, node, ok := parseLegacyVMess(payload); ok {
		return entry, node, nil
	}
	if authority, suffix, ok := decodeSubscriptionAuthority(payload); ok {
		raw = "vmess://" + authority + suffix
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, Node{}, fmt.Errorf("解析 VMess 链接失败: %w", err)
	}
	if parsed.Hostname() == "" {
		return nil, Node{}, errors.New("VMess 链接缺少服务器地址")
	}
	if parsed.User == nil || parsed.User.Username() == "" {
		return nil, Node{}, errors.New("VMess 链接缺少 UUID")
	}
	query := parsed.Query()
	cipher, uuid := parseVMessCredentials(parsed.User)
	port, err := parsePort(parsed.Port())
	if err != nil {
		return nil, Node{}, err
	}
	name := firstValue(parsed.Fragment, query.Get("remarks"), query.Get("remark"))
	if name == "" {
		name = "vmess-" + parsed.Hostname()
	}
	return buildVMessNode(vmessOptions{
		Name:           name,
		Server:         parsed.Hostname(),
		Port:           port,
		UUID:           uuid,
		AlterID:        firstValue(query.Get("alterId"), query.Get("aid")),
		Cipher:         firstValue(query.Get("encryption"), query.Get("cipher"), cipher),
		Network:        firstValue(query.Get("type"), query.Get("network"), query.Get("obfs")),
		Host:           firstValue(query.Get("host"), query.Get("obfsParam")),
		Path:           query.Get("path"),
		Method:         query.Get("method"),
		TLS:            firstValue(query.Get("security"), query.Get("tls")),
		ServerName:     firstValue(query.Get("sni"), query.Get("servername"), query.Get("peer")),
		ALPN:           query.Get("alpn"),
		Fingerprint:    firstValue(query.Get("fp"), query.Get("fingerprint")),
		SkipCertVerify: firstValue(query.Get("allowInsecure"), query.Get("insecure")),
		PacketEncoding: firstValue(query.Get("packet-encoding"), query.Get("packetEncoding")),
	})
}

func parseVLESSURI(raw string) (map[string]any, Node, error) {
	payload := raw[len("vless://"):]
	if authority, suffix, ok := decodeSubscriptionAuthority(payload); ok {
		raw = "vless://" + authority + suffix
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, Node{}, fmt.Errorf("解析 VLESS 链接失败: %w", err)
	}
	if parsed.Hostname() == "" {
		return nil, Node{}, errors.New("VLESS 链接缺少服务器地址")
	}
	uuid := parseVLESSCredentials(parsed.User)
	if uuid == "" {
		return nil, Node{}, errors.New("VLESS 链接缺少 UUID")
	}
	port, err := parsePort(parsed.Port())
	if err != nil {
		return nil, Node{}, err
	}
	query := parsed.Query()
	name := firstValue(parsed.Fragment, query.Get("remarks"), query.Get("remark"))
	if name == "" {
		name = "vless-" + parsed.Hostname()
	}
	return buildVLESSNode(vlessOptions{
		Name:           name,
		Server:         parsed.Hostname(),
		Port:           port,
		UUID:           uuid,
		Network:        firstValue(query.Get("type"), query.Get("network"), query.Get("obfs")),
		Host:           firstValue(query.Get("host"), query.Get("obfsParam")),
		Path:           query.Get("path"),
		TLS:            firstValue(query.Get("security"), query.Get("tls")),
		ServerName:     firstValue(query.Get("sni"), query.Get("servername"), query.Get("peer")),
		ALPN:           query.Get("alpn"),
		Fingerprint:    firstValue(query.Get("fp"), query.Get("fingerprint")),
		SkipCertVerify: firstValue(query.Get("allowInsecure"), query.Get("insecure")),
		Flow:           query.Get("flow"),
		Encryption:     query.Get("encryption"),
		PacketEncoding: firstValue(query.Get("packet-encoding"), query.Get("packetEncoding")),
		UDP:            queryBool(query.Get("udp"), true),
	})
}

// Some subscription providers Base64-encode the whole URI authority while
// leaving query parameters in plain text. This supports both VMess and VLESS.
func decodeSubscriptionAuthority(payload string) (authority, suffix string, ok bool) {
	index := strings.IndexAny(payload, "?#")
	encoded := payload
	if index >= 0 {
		encoded, suffix = payload[:index], payload[index:]
	}
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		decoded, err := encoding.DecodeString(encoded)
		if err != nil {
			continue
		}
		candidate := string(decoded)
		if strings.Contains(candidate, "@") && strings.Contains(candidate, ":") {
			return candidate, suffix, true
		}
	}
	return "", "", false
}

// Some subscription providers encode the VMess cipher and UUID together as
// Base64("auto:<uuid>") in the URI userinfo instead of using raw UUID syntax.
func parseVMessCredentials(user *url.Userinfo) (cipher, uuid string) {
	if user == nil {
		return "", ""
	}
	raw := user.Username()
	if password, ok := user.Password(); ok {
		return raw, password
	}
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		decoded, err := encoding.DecodeString(raw)
		if err != nil {
			continue
		}
		parts := strings.SplitN(string(decoded), ":", 2)
		if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
			return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		}
	}
	return "", raw
}

func parseVLESSCredentials(user *url.Userinfo) string {
	if user == nil {
		return ""
	}
	if password, ok := user.Password(); ok && strings.TrimSpace(password) != "" {
		return strings.TrimSpace(password)
	}
	return strings.TrimSpace(user.Username())
}

func parseLegacyVMess(payload string) (map[string]any, Node, bool) {
	payload = strings.SplitN(payload, "#", 2)[0]
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		decoded, err := encoding.DecodeString(payload)
		if err != nil || !json.Valid(decoded) {
			continue
		}
		var link map[string]any
		if json.Unmarshal(decoded, &link) != nil {
			return nil, Node{}, false
		}
		port, err := parsePort(stringValueAny(link["port"]))
		if err != nil {
			return nil, Node{}, false
		}
		entry, node, err := buildVMessNode(vmessOptions{
			Name:           firstValue(stringValueAny(link["ps"]), "vmess-"+stringValueAny(link["add"])),
			Server:         stringValueAny(link["add"]),
			Port:           port,
			UUID:           stringValueAny(link["id"]),
			AlterID:        stringValueAny(link["aid"]),
			Cipher:         stringValueAny(link["scy"]),
			Network:        firstValue(stringValueAny(link["net"]), stringValueAny(link["type"])),
			Host:           stringValueAny(link["host"]),
			Path:           stringValueAny(link["path"]),
			Method:         stringValueAny(link["method"]),
			TLS:            stringValueAny(link["tls"]),
			ServerName:     stringValueAny(link["sni"]),
			ALPN:           stringValueAny(link["alpn"]),
			Fingerprint:    stringValueAny(link["fp"]),
			SkipCertVerify: stringValueAny(link["allowInsecure"]),
			PacketEncoding: stringValueAny(link["packetEncoding"]),
		})
		return entry, node, err == nil
	}
	return nil, Node{}, false
}

type vmessOptions struct {
	Name, Server, UUID, AlterID, Cipher, Network, Host, Path, Method, TLS, ServerName, ALPN, Fingerprint, SkipCertVerify, PacketEncoding string
	Port                                                                                                                                 int
}

func buildVMessNode(options vmessOptions) (map[string]any, Node, error) {
	if options.Server == "" {
		return nil, Node{}, errors.New("VMess 链接缺少服务器地址")
	}
	if options.UUID == "" {
		return nil, Node{}, errors.New("VMess 链接缺少 UUID")
	}
	if strings.ToLower(options.Network) != "http" {
		return nil, Node{}, errors.New("目前仅支持 VMess HTTP 传输节点")
	}
	alterID := 0
	if strings.TrimSpace(options.AlterID) != "" {
		value, err := strconv.Atoi(options.AlterID)
		if err != nil || value < 0 {
			return nil, Node{}, errors.New("VMess alterId 无效")
		}
		alterID = value
	}
	entry := map[string]any{
		"name":             options.Name,
		"type":             "vmess",
		"server":           options.Server,
		"port":             options.Port,
		"uuid":             options.UUID,
		"alterId":          alterID,
		"cipher":           firstValue(options.Cipher, "auto"),
		"udp":              true,
		"network":          "http",
		"tls":              tlsEnabled(options.TLS),
		"skip-cert-verify": queryBool(options.SkipCertVerify, false),
	}
	if serverName := strings.TrimSpace(options.ServerName); serverName != "" {
		entry["servername"] = serverName
	}
	if alpn := splitComma(options.ALPN); len(alpn) > 0 {
		entry["alpn"] = alpn
	}
	if fingerprint := strings.TrimSpace(options.Fingerprint); fingerprint != "" {
		entry["client-fingerprint"] = fingerprint
	}
	if encoding := strings.TrimSpace(options.PacketEncoding); encoding != "" {
		if encoding != "packetaddr" && encoding != "xudp" {
			return nil, Node{}, errors.New("VMess UDP 编码仅支持 packetaddr 或 xudp")
		}
		entry["packet-encoding"] = encoding
	}
	path := strings.TrimSpace(options.Path)
	if path == "" {
		path = "/"
	}
	httpOptions := map[string]any{"method": firstValue(strings.ToUpper(strings.TrimSpace(options.Method)), "GET"), "path": []string{path}}
	if hosts := splitComma(options.Host); len(hosts) > 0 {
		httpOptions["headers"] = map[string][]string{"Host": hosts}
	}
	entry["http-opts"] = httpOptions
	return entry, Node{Tag: options.Name, Type: "VMess HTTP"}, nil
}

type vlessOptions struct {
	Name, Server, UUID, Network, Host, Path, TLS, ServerName, ALPN, Fingerprint, SkipCertVerify, Flow, Encryption, PacketEncoding string
	Port                                                                                                                          int
	UDP                                                                                                                           bool
}

func buildVLESSNode(options vlessOptions) (map[string]any, Node, error) {
	if options.Server == "" {
		return nil, Node{}, errors.New("VLESS 链接缺少服务器地址")
	}
	if options.UUID == "" {
		return nil, Node{}, errors.New("VLESS 链接缺少 UUID")
	}
	network := strings.ToLower(strings.TrimSpace(options.Network))
	if network == "websocket" {
		network = "ws"
	}
	if network != "ws" {
		return nil, Node{}, errors.New("目前仅支持 VLESS WebSocket 传输节点")
	}

	path := strings.TrimSpace(options.Path)
	if path == "" {
		path = "/"
	}
	wsOptions := map[string]any{"path": path}
	if host := strings.TrimSpace(options.Host); host != "" {
		wsOptions["headers"] = map[string]string{"Host": host}
	}

	entry := map[string]any{
		"name":             options.Name,
		"type":             "vless",
		"server":           options.Server,
		"port":             options.Port,
		"uuid":             options.UUID,
		"udp":              options.UDP,
		"tls":              tlsEnabled(options.TLS),
		"skip-cert-verify": queryBool(options.SkipCertVerify, false),
		"encryption":       strings.TrimSpace(options.Encryption),
		"network":          "ws",
		"ws-opts":          wsOptions,
	}
	if serverName := strings.TrimSpace(options.ServerName); serverName != "" {
		entry["servername"] = serverName
	}
	if alpn := splitComma(options.ALPN); len(alpn) > 0 {
		entry["alpn"] = alpn
	}
	if fingerprint := strings.TrimSpace(options.Fingerprint); fingerprint != "" {
		entry["client-fingerprint"] = fingerprint
	}
	if flow := strings.TrimSpace(options.Flow); flow != "" {
		entry["flow"] = flow
	}
	if encoding := strings.TrimSpace(options.PacketEncoding); encoding != "" {
		if encoding != "packetaddr" && encoding != "xudp" {
			return nil, Node{}, errors.New("VLESS UDP 编码仅支持 packetaddr 或 xudp")
		}
		entry["packet-encoding"] = encoding
	}
	return entry, Node{Tag: options.Name, Type: "VLESS"}, nil
}

func parsePort(value string) (int, error) {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("代理链接端口无效")
	}
	return port, nil
}

func stringValueAny(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	default:
		return ""
	}
}

func queryBool(value string, fallback bool) bool {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err == nil {
		return parsed
	}
	return value == "1"
}

func tlsEnabled(value string) bool {
	return strings.EqualFold(value, "tls") || value == "1" || strings.EqualFold(value, "true")
}

func firstValue(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func splitComma(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			result = append(result, part)
		}
	}
	return result
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

func displayProxyType(value string) string {
	switch strings.ToLower(value) {
	case "hysteria2":
		return "Hysteria2"
	case "anytls":
		return "AnyTLS"
	case "vmess":
		return "VMess"
	case "vless":
		return "VLESS"
	case "direct":
		return "Direct"
	default:
		return value
	}
}
