package proxy

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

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

// SubscriptionCatalog manages remote node collections separately from manual nodes.
type SubscriptionCatalog interface {
	ListSubscriptions(context.Context) ([]Subscription, error)
	AddSubscription(context.Context, string, string) (Subscription, error)
	RefreshSubscription(context.Context, string) (Subscription, error)
	DeleteSubscription(context.Context, string) error
}

// Subscription is a remote node collection managed by the panel.
type Subscription struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	URL          string    `json:"url"`
	NodeCount    int       `json:"node_count"`
	IgnoredCount int       `json:"ignored_count"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type subscriptionRecord struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	URL          string            `json:"url"`
	Nodes        []string          `json:"nodes"`
	NodeNames    map[string]string `json:"node_names,omitempty"`
	IgnoredCount int               `json:"ignored_count"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

func (s subscriptionRecord) summary() Subscription {
	return Subscription{ID: s.ID, Name: s.Name, URL: s.URL, NodeCount: len(s.Nodes), IgnoredCount: s.IgnoredCount, UpdatedAt: s.UpdatedAt}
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
	path              string
	selector          string
	service           string
	system            catalogService
	subscriptionsPath string
	httpClient        *http.Client
	localProxyClient  *http.Client
	tunnelHTTPClient  *http.Client
	tunnelAvailable   func() bool
	mu                sync.Mutex
}

type CatalogOption func(*MihomoCatalog)

func WithCatalogService(service catalogService) CatalogOption {
	return func(c *MihomoCatalog) {
		if service != nil {
			c.system = service
		}
	}
}

// WithSubscriptionStore overrides the sidecar metadata path used to track
// nodes that belong to remote subscriptions.
func WithSubscriptionStore(path string) CatalogOption {
	return func(c *MihomoCatalog) {
		if strings.TrimSpace(path) != "" {
			c.subscriptionsPath = path
		}
	}
}

func WithSubscriptionHTTPClient(client *http.Client) CatalogOption {
	return func(c *MihomoCatalog) {
		if client != nil {
			c.httpClient = client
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
		path:              path,
		selector:          selector,
		service:           service,
		system:            mihomoCatalogService{},
		subscriptionsPath: filepath.Join(filepath.Dir(path), "baton-panel-subscriptions.json"),
		httpClient:        newSubscriptionDirectClient(8 * time.Second),
		localProxyClient:  newSubscriptionLocalProxyClient(12 * time.Second),
		tunnelHTTPClient:  newSubscriptionTunnelHTTPClient(12 * time.Second),
		tunnelAvailable: func() bool {
			info, err := os.Stat("/sys/class/net/" + mihomoTunnelInterface)
			return err == nil && info.IsDir()
		},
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
	nodes, err := nodesForSelector(config, c.selector)
	if err != nil {
		return nil, err
	}
	subscriptions, err := c.readSubscriptions()
	if err != nil {
		return nil, err
	}
	owners := make(map[string]subscriptionRecord)
	for _, subscription := range subscriptions {
		for _, tag := range subscription.Nodes {
			owners[tag] = subscription
		}
	}
	for index := range nodes {
		if owner, ok := owners[nodes[index].Tag]; ok {
			nodes[index].SubscriptionID = owner.ID
			nodes[index].SubscriptionName = owner.Name
			if name := owner.NodeNames[nodes[index].Tag]; name != "" {
				nodes[index].Name = name
			}
		}
	}
	return nodes, nil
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
	subscriptions, err := c.readSubscriptions()
	if err != nil {
		return err
	}
	for _, subscription := range subscriptions {
		for _, subscriptionTag := range subscription.Nodes {
			if subscriptionTag == tag {
				return fmt.Errorf("节点 %q 属于订阅 %q，只能删除该订阅", tag, subscription.Name)
			}
		}
	}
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

func (c *MihomoCatalog) ListSubscriptions(ctx context.Context) ([]Subscription, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	records, err := c.readSubscriptions()
	if err != nil {
		return nil, err
	}
	result := make([]Subscription, 0, len(records))
	for _, record := range records {
		result = append(result, record.summary())
	}
	return result, nil
}

func (c *MihomoCatalog) AddSubscription(ctx context.Context, name, rawURL string) (Subscription, error) {
	subscriptionURL, err := normalizeSubscriptionURL(rawURL)
	if err != nil {
		return Subscription{}, err
	}
	entries, nodes, ignored, err := c.downloadSubscription(ctx, subscriptionURL)
	if err != nil {
		return Subscription{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	records, err := c.readSubscriptions()
	if err != nil {
		return Subscription{}, err
	}
	for _, record := range records {
		if record.URL == subscriptionURL {
			return Subscription{}, errors.New("该订阅已存在")
		}
	}
	if strings.TrimSpace(name) == "" {
		parsed, _ := url.Parse(subscriptionURL)
		name = parsed.Hostname()
	}
	recordID := newSubscriptionID()
	entries, nodes, nodeNames := namespaceSubscriptionNodes(recordID, entries, nodes)
	record := subscriptionRecord{ID: recordID, Name: strings.TrimSpace(name), URL: subscriptionURL, Nodes: nodeTags(nodes), NodeNames: nodeNames, IgnoredCount: ignored, UpdatedAt: time.Now().UTC()}
	updatedRecords := append(append([]subscriptionRecord(nil), records...), record)
	if err := c.writeSubscriptions(updatedRecords); err != nil {
		return Subscription{}, err
	}
	if err := c.mutate(ctx, func(config map[string]any) error {
		return replaceSubscriptionNodes(config, c.selector, nil, entries, nodes)
	}); err != nil {
		_ = c.writeSubscriptions(records)
		return Subscription{}, err
	}
	return record.summary(), nil
}

func (c *MihomoCatalog) RefreshSubscription(ctx context.Context, id string) (Subscription, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Subscription{}, errors.New("订阅 ID 不能为空")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	records, err := c.readSubscriptions()
	if err != nil {
		return Subscription{}, err
	}
	index := subscriptionIndex(records, id)
	if index < 0 {
		return Subscription{}, errors.New("未找到订阅")
	}
	entries, nodes, ignored, err := c.downloadSubscription(ctx, records[index].URL)
	if err != nil {
		return Subscription{}, err
	}
	oldRecord := records[index]
	entries, nodes, nodeNames := namespaceSubscriptionNodes(oldRecord.ID, entries, nodes)
	updatedRecord := oldRecord
	updatedRecord.Nodes = nodeTags(nodes)
	updatedRecord.NodeNames = nodeNames
	updatedRecord.IgnoredCount = ignored
	updatedRecord.UpdatedAt = time.Now().UTC()
	updatedRecords := append([]subscriptionRecord(nil), records...)
	updatedRecords[index] = updatedRecord
	if err := c.writeSubscriptions(updatedRecords); err != nil {
		return Subscription{}, err
	}
	if err := c.mutate(ctx, func(config map[string]any) error {
		return replaceSubscriptionNodes(config, c.selector, oldRecord.Nodes, entries, nodes)
	}); err != nil {
		_ = c.writeSubscriptions(records)
		return Subscription{}, err
	}
	return updatedRecord.summary(), nil
}

func (c *MihomoCatalog) DeleteSubscription(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("订阅 ID 不能为空")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	records, err := c.readSubscriptions()
	if err != nil {
		return err
	}
	index := subscriptionIndex(records, id)
	if index < 0 {
		return errors.New("未找到订阅")
	}
	oldRecord := records[index]
	updatedRecords := append([]subscriptionRecord(nil), records[:index]...)
	updatedRecords = append(updatedRecords, records[index+1:]...)
	if err := c.writeSubscriptions(updatedRecords); err != nil {
		return err
	}
	if err := c.mutate(ctx, func(config map[string]any) error {
		return replaceSubscriptionNodes(config, c.selector, oldRecord.Nodes, nil, nil)
	}); err != nil {
		_ = c.writeSubscriptions(records)
		return err
	}
	return nil
}

func normalizeSubscriptionURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("订阅地址无效")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", errors.New("订阅地址仅支持 HTTP 或 HTTPS")
	}
	parsed.Fragment = ""
	return parsed.String(), nil
}

func newSubscriptionID() string {
	bytes := make([]byte, 8)
	if _, err := rand.Read(bytes); err == nil {
		return hex.EncodeToString(bytes)
	}
	return strconv.FormatInt(time.Now().UnixNano(), 36)
}

func subscriptionIndex(records []subscriptionRecord, id string) int {
	for index, record := range records {
		if record.ID == id {
			return index
		}
	}
	return -1
}

func nodeTags(nodes []Node) []string {
	tags := make([]string, 0, len(nodes))
	for _, node := range nodes {
		tags = append(tags, node.Tag)
	}
	return tags
}

// Mihomo requires globally unique proxy names, while subscription feeds often
// reuse names from manual nodes or other feeds. Keep a private config tag and
// retain the provider's original name exclusively for the panel display.
func namespaceSubscriptionNodes(subscriptionID string, entries []map[string]any, nodes []Node) ([]map[string]any, []Node, map[string]string) {
	namespacedEntries := make([]map[string]any, 0, len(entries))
	namespacedNodes := make([]Node, 0, len(nodes))
	displayNames := make(map[string]string, len(nodes))
	for index, node := range nodes {
		tag := fmt.Sprintf("subscription-%s-%d", subscriptionID, index+1)
		entry := make(map[string]any, len(entries[index]))
		for key, value := range entries[index] {
			entry[key] = value
		}
		entry["name"] = tag
		displayName := node.Name
		if displayName == "" {
			displayName = node.Tag
		}
		node.Tag = tag
		node.Name = displayName
		namespacedEntries = append(namespacedEntries, entry)
		namespacedNodes = append(namespacedNodes, node)
		displayNames[tag] = displayName
	}
	return namespacedEntries, namespacedNodes, displayNames
}

func (c *MihomoCatalog) readSubscriptions() ([]subscriptionRecord, error) {
	data, err := os.ReadFile(c.subscriptionsPath)
	if os.IsNotExist(err) {
		return []subscriptionRecord{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取订阅信息失败: %w", err)
	}
	var records []subscriptionRecord
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, fmt.Errorf("解析订阅信息失败: %w", err)
	}
	if records == nil {
		return []subscriptionRecord{}, nil
	}
	return records, nil
}

func (c *MihomoCatalog) writeSubscriptions(records []subscriptionRecord) error {
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return fmt.Errorf("编码订阅信息失败: %w", err)
	}
	directory := filepath.Dir(c.subscriptionsPath)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return fmt.Errorf("创建订阅目录失败: %w", err)
	}
	temp, err := os.CreateTemp(directory, ".baton-panel-subscriptions-*")
	if err != nil {
		return fmt.Errorf("创建订阅临时文件失败: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("设置订阅文件权限失败: %w", err)
	}
	if _, err := temp.Write(append(data, '\n')); err != nil {
		_ = temp.Close()
		return fmt.Errorf("写入订阅信息失败: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("关闭订阅文件失败: %w", err)
	}
	if err := os.Rename(tempPath, c.subscriptionsPath); err != nil {
		return fmt.Errorf("保存订阅信息失败: %w", err)
	}
	return nil
}

func (c *MihomoCatalog) downloadSubscription(ctx context.Context, subscriptionURL string) ([]map[string]any, []Node, int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, subscriptionURL, nil)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("创建订阅请求失败: %w", err)
	}
	request.Header.Set("Accept", "text/plain, application/octet-stream;q=0.9, */*;q=0.1")
	request.Header.Set("User-Agent", "clash.meta")
	response, err := c.requestSubscription(ctx, request)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("拉取订阅失败: %s", subscriptionRequestFailure(err))
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, nil, 0, fmt.Errorf("订阅服务器返回 %s", response.Status)
	}
	const maxSubscriptionSize = 4 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maxSubscriptionSize+1))
	if err != nil {
		return nil, nil, 0, fmt.Errorf("读取订阅内容失败: %w", err)
	}
	if len(body) > maxSubscriptionSize {
		return nil, nil, 0, errors.New("订阅内容超过 4 MB 限制")
	}
	entries, nodes, ignored := parseSubscriptionContent(body)
	if len(entries) == 0 {
		decoded, ok := decodeSubscriptionContent(body)
		if ok {
			entries, nodes, ignored = parseSubscriptionContent(decoded)
			if len(entries) == 0 {
				entries, nodes, ignored = parseSubscriptionYAML(decoded)
			}
		}
		if len(entries) == 0 {
			entries, nodes, ignored = parseSubscriptionYAML(body)
		}
	}
	if len(entries) == 0 {
		return nil, nil, 0, errors.New("订阅中没有可导入的节点")
	}
	seen := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		if _, exists := seen[node.Tag]; exists {
			return nil, nil, 0, fmt.Errorf("订阅包含重复节点名称 %q", node.Tag)
		}
		seen[node.Tag] = struct{}{}
	}
	return entries, nodes, ignored, nil
}

func (c *MihomoCatalog) requestSubscription(ctx context.Context, request *http.Request) (*http.Response, error) {
	response, err := c.httpClient.Do(request)
	if err == nil {
		return response, err
	}
	if response, proxyErr := retrySubscriptionRequest(ctx, c.localProxyClient, request, 3); proxyErr == nil {
		return response, nil
	}
	if c.tunnelHTTPClient == nil || c.tunnelAvailable == nil || !c.tunnelAvailable() {
		return nil, err
	}
	response, tunnelErr := retrySubscriptionRequest(ctx, c.tunnelHTTPClient, request, 3)
	if tunnelErr == nil {
		return response, nil
	}
	return nil, tunnelErr
}

func retrySubscriptionRequest(ctx context.Context, client *http.Client, request *http.Request, attempts int) (*http.Response, error) {
	if client == nil {
		return nil, errors.New("订阅代理不可用")
	}
	var requestErr error
	for attempt := 0; attempt < attempts; attempt++ {
		response, err := client.Do(request.Clone(ctx))
		if err == nil {
			return response, nil
		}
		requestErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt < attempts-1 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(750 * time.Millisecond):
			}
		}
	}
	return nil, requestErr
}

func newSubscriptionLocalProxyClient(timeout time.Duration) *http.Client {
	proxyURL, err := url.Parse("http://127.0.0.1:7890")
	if err != nil {
		return nil
	}
	transport := newSubscriptionTransport()
	transport.Proxy = http.ProxyURL(proxyURL)
	return &http.Client{Transport: transport, Timeout: timeout}
}

func newSubscriptionDirectClient(timeout time.Duration) *http.Client {
	return &http.Client{Transport: newSubscriptionTransport(), Timeout: timeout}
}

// A number of subscription servers advertise HTTP/2 but intermittently break
// its stream setup. Subscription fetching is a small, infrequent transfer, so
// HTTP/1.1 is the more compatible choice here.
func newSubscriptionTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ForceAttemptHTTP2 = false
	transport.TLSNextProto = make(map[string]func(string, *tls.Conn) http.RoundTripper)
	transport.TLSClientConfig = &tls.Config{NextProtos: []string{"http/1.1"}}
	return transport
}

func subscriptionRequestFailure(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "连接超时"
	}
	var requestError *url.Error
	if errors.As(err, &requestError) && requestError.Timeout() {
		return "连接超时"
	}
	return "网络连接失败"
}

func parseSubscriptionContent(data []byte) ([]map[string]any, []Node, int) {
	content := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	if content == "" {
		return nil, nil, 0
	}
	entries := make([]map[string]any, 0)
	nodes := make([]Node, 0)
	ignored := 0
	for _, line := range strings.Fields(content) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		entry, node, err := parseNodeURI(line)
		if err != nil {
			ignored++
			continue
		}
		entries = append(entries, entry)
		nodes = append(nodes, node)
	}
	return entries, nodes, ignored
}

// Some providers expose a complete Clash/Mihomo YAML configuration instead of
// a URI list. Import only its concrete outbound proxies; groups and rules stay
// with the provider and never alter the stick's own routing configuration.
func parseSubscriptionYAML(data []byte) ([]map[string]any, []Node, int) {
	var config map[string]any
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, nil, 0
	}
	entries, err := proxyEntries(config)
	if err != nil {
		return nil, nil, 0
	}
	nodes := make([]Node, 0, len(entries))
	filtered := make([]map[string]any, 0, len(entries))
	ignored := 0
	for _, entry := range entries {
		name := stringValue(entry["name"])
		proxyType := strings.ToLower(stringValue(entry["type"]))
		if name == "" || proxyType == "" || isSubscriptionGroup(proxyType) {
			ignored++
			continue
		}
		filtered = append(filtered, entry)
		nodes = append(nodes, Node{Tag: name, Type: displayProxyType(proxyType)})
	}
	return filtered, nodes, ignored
}

func isSubscriptionGroup(proxyType string) bool {
	switch proxyType {
	case "direct", "reject", "reject-drop", "pass", "relay", "selector", "url-test", "fallback", "load-balance":
		return true
	default:
		return false
	}
}

func decodeSubscriptionContent(data []byte) ([]byte, bool) {
	encoded := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, string(data))
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		decoded, err := encoding.DecodeString(encoded)
		if err == nil && len(decoded) > 0 {
			return decoded, true
		}
	}
	return nil, false
}

func replaceSubscriptionNodes(config map[string]any, selector string, removedTags []string, additions []map[string]any, nodes []Node) error {
	removed := make(map[string]struct{}, len(removedTags))
	for _, tag := range removedTags {
		removed[tag] = struct{}{}
	}
	proxies, err := proxyEntries(config)
	if err != nil {
		return err
	}
	known := make(map[string]struct{}, len(proxies))
	filteredProxies := make([]map[string]any, 0, len(proxies)+len(additions))
	for _, proxy := range proxies {
		tag := stringValue(proxy["name"])
		if _, remove := removed[tag]; remove {
			continue
		}
		known[tag] = struct{}{}
		filteredProxies = append(filteredProxies, proxy)
	}
	for index, node := range nodes {
		if _, exists := known[node.Tag]; exists {
			return fmt.Errorf("节点名称 %q 已被手动节点或其他订阅使用", node.Tag)
		}
		known[node.Tag] = struct{}{}
		filteredProxies = append(filteredProxies, additions[index])
	}

	groups, err := proxyGroups(config)
	if err != nil {
		return err
	}
	foundSelector := false
	for _, group := range groups {
		names, err := groupNodeNames(group)
		if err != nil {
			return err
		}
		updated := make([]string, 0, len(names)+len(nodes))
		for _, name := range names {
			if _, remove := removed[name]; !remove {
				updated = append(updated, name)
			}
		}
		if stringValue(group["name"]) == selector {
			foundSelector = true
			updated = append(updated, nodeTags(nodes)...)
		}
		group["proxies"] = stringsToValues(updated)
	}
	if !foundSelector {
		return fmt.Errorf("Mihomo 配置中未找到选择器 %q", selector)
	}
	config["proxies"] = proxyMapsToValues(filteredProxies)
	return nil
}

// A subscription must not take ownership of a manually managed node with the
// same name. Keep that existing node intact and import the rest of the feed.
func filterSubscriptionNodeConflicts(config map[string]any, removedTags []string, entries []map[string]any, nodes []Node) ([]map[string]any, []Node, int, error) {
	if len(entries) != len(nodes) {
		return nil, nil, 0, errors.New("订阅节点数据不完整")
	}
	removed := make(map[string]struct{}, len(removedTags))
	for _, tag := range removedTags {
		removed[tag] = struct{}{}
	}
	proxies, err := proxyEntries(config)
	if err != nil {
		return nil, nil, 0, err
	}
	known := make(map[string]struct{}, len(proxies))
	for _, proxy := range proxies {
		tag := stringValue(proxy["name"])
		if _, removing := removed[tag]; !removing {
			known[tag] = struct{}{}
		}
	}
	filteredEntries := make([]map[string]any, 0, len(entries))
	filteredNodes := make([]Node, 0, len(nodes))
	skipped := 0
	for index, node := range nodes {
		if _, exists := known[node.Tag]; exists {
			skipped++
			continue
		}
		known[node.Tag] = struct{}{}
		filteredEntries = append(filteredEntries, entries[index])
		filteredNodes = append(filteredNodes, node)
	}
	return filteredEntries, filteredNodes, skipped, nil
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
			nodes = append(nodes, Node{Tag: name, Name: name, Type: displayProxyType(stringValue(proxy["type"]))})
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
	if strings.HasPrefix(strings.ToLower(raw), "vless\\://") {
		raw = "vless://" + raw[len("vless\\://"):]
	}
	if strings.HasPrefix(strings.ToLower(raw), "vmess://") {
		return parseVMessURI(raw)
	}
	if strings.HasPrefix(strings.ToLower(raw), "vless://") {
		return parseVLESSURI(raw)
	}
	if strings.HasPrefix(strings.ToLower(raw), "ss://") {
		return parseShadowsocksURI(raw)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, Node{}, fmt.Errorf("解析代理链接失败: %w", err)
	}
	protocol := strings.ToLower(parsed.Scheme)
	if protocol != "hysteria2" && protocol != "anytls" {
		return nil, Node{}, errors.New("目前仅支持 hysteria2://、anytls://、vmess://（HTTP）、vless:// 和 ss:// 链接")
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

// parseShadowsocksURI supports both SIP002 and legacy Shadowsocks share links.
// SIP002 encodes only method:password before the server address; legacy links
// encode the complete method:password@server:port authority.
func parseShadowsocksURI(raw string) (map[string]any, Node, error) {
	payload := raw[len("ss://"):]
	if authority, suffix, ok := decodeShadowsocksAuthority(payload); ok {
		raw = "ss://" + authority + suffix
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, Node{}, fmt.Errorf("解析 Shadowsocks 链接失败: %w", err)
	}
	if parsed.Hostname() == "" {
		return nil, Node{}, errors.New("Shadowsocks 链接缺少服务器地址")
	}
	port, err := parsePort(parsed.Port())
	if err != nil {
		return nil, Node{}, err
	}
	if parsed.User == nil || parsed.User.Username() == "" {
		return nil, Node{}, errors.New("Shadowsocks 链接缺少加密方式和密码")
	}

	credentials := parsed.User.Username()
	if decoded, ok := decodeBase64Text(credentials); ok && strings.Contains(decoded, ":") {
		credentials = decoded
	} else if password, hasPassword := parsed.User.Password(); hasPassword {
		credentials += ":" + password
	}
	cipher, password, ok := strings.Cut(credentials, ":")
	if !ok || strings.TrimSpace(cipher) == "" || password == "" {
		return nil, Node{}, errors.New("Shadowsocks 链接缺少加密方式或密码")
	}

	query := parsed.Query()
	name := strings.TrimSpace(parsed.Fragment)
	if name == "" {
		name = "ss-" + parsed.Hostname()
	}
	entry := map[string]any{
		"name":     name,
		"type":     "ss",
		"server":   parsed.Hostname(),
		"port":     port,
		"cipher":   cipher,
		"password": password,
		"udp":      queryBool(query.Get("udp"), true),
	}
	return entry, Node{Tag: name, Type: displayProxyType("ss")}, nil
}

func decodeShadowsocksAuthority(payload string) (authority, suffix string, ok bool) {
	authority, suffix = splitURIAuthority(payload)
	if strings.Contains(authority, "@") {
		return "", "", false
	}
	decoded, decodedOK := decodeBase64Text(authority)
	if !decodedOK || !strings.Contains(decoded, "@") {
		return "", "", false
	}
	return decoded, suffix, true
}

func splitURIAuthority(payload string) (authority, suffix string) {
	cut := len(payload)
	for _, delimiter := range []string{"?", "#"} {
		if index := strings.Index(payload, delimiter); index >= 0 && index < cut {
			cut = index
		}
	}
	return payload[:cut], payload[cut:]
}

func decodeBase64Text(value string) (string, bool) {
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		decoded, err := encoding.DecodeString(value)
		if err == nil && len(decoded) > 0 {
			return string(decoded), true
		}
	}
	return "", false
}

func parseVMessURI(raw string) (map[string]any, Node, error) {
	payload := raw[len("vmess://"):]
	if entry, node, ok := parseLegacyVMess(payload); ok {
		return entry, node, nil
	}
	if authority, suffix, ok := decodeVMessAuthority(payload); ok {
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
	if authority, suffix, ok := decodeVLESSAuthority(payload); ok {
		raw = "vless://" + authority + suffix
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, Node{}, fmt.Errorf("解析 VLESS 链接失败: %w", err)
	}
	if parsed.Hostname() == "" {
		return nil, Node{}, errors.New("VLESS 链接缺少服务器地址")
	}
	if parsed.User == nil || strings.TrimSpace(parsed.User.Username()) == "" {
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
		UUID:           parsed.User.Username(),
		Network:        firstValue(query.Get("type"), query.Get("network"), query.Get("obfs")),
		Security:       query.Get("security"),
		TLS:            query.Get("tls"),
		Encryption:     query.Get("encryption"),
		Flow:           query.Get("flow"),
		ServerName:     firstValue(query.Get("sni"), query.Get("servername"), query.Get("peer")),
		ALPN:           query.Get("alpn"),
		Fingerprint:    firstValue(query.Get("fp"), query.Get("client-fingerprint"), query.Get("fingerprint")),
		SkipCertVerify: firstValue(query.Get("allowInsecure"), query.Get("insecure")),
		PacketEncoding: firstValue(query.Get("packet-encoding"), query.Get("packetEncoding")),
		PublicKey:      firstValue(query.Get("pbk"), query.Get("public-key"), query.Get("publicKey")),
		ShortID:        firstValue(query.Get("sid"), query.Get("short-id"), query.Get("shortId")),
		Host:           firstValue(query.Get("host"), query.Get("obfsParam")),
		Path:           query.Get("path"),
		Method:         query.Get("method"),
		ServiceName:    firstValue(query.Get("serviceName"), query.Get("service"), query.Get("grpc-service-name")),
		XHTTPMode:      query.Get("mode"),
		UDP:            queryBool(query.Get("udp"), true),
	})
}

// Some legacy VLESS subscriptions Base64-encode the whole authority. A few
// providers additionally prefix it with a colon, so normalize both forms.
func decodeVLESSAuthority(payload string) (authority, suffix string, ok bool) {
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
		candidate := strings.TrimPrefix(string(decoded), ":")
		if strings.Contains(candidate, "@") && strings.Contains(candidate, ":") {
			return candidate, suffix, true
		}
	}
	return "", "", false
}

// Some subscription providers Base64-encode the whole VMess authority, for
// example Base64("auto:<uuid>@host:port"), while leaving its query parameters
// in plain text.
func decodeVMessAuthority(payload string) (authority, suffix string, ok bool) {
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

type vlessOptions struct {
	Name, Server, UUID, Network, Security, TLS, Encryption, Flow, ServerName, ALPN, Fingerprint, SkipCertVerify, PacketEncoding, PublicKey, ShortID, Host, Path, Method, ServiceName, XHTTPMode string
	Port                                                                                                                                                                                        int
	UDP                                                                                                                                                                                         bool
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
		"tls":              strings.EqualFold(options.TLS, "tls") || options.TLS == "1" || strings.EqualFold(options.TLS, "true"),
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

func buildVLESSNode(options vlessOptions) (map[string]any, Node, error) {
	if options.Server == "" {
		return nil, Node{}, errors.New("VLESS 链接缺少服务器地址")
	}
	if options.UUID == "" {
		return nil, Node{}, errors.New("VLESS 链接缺少 UUID")
	}

	network := normalizeVLESSTransport(options.Network)
	security := strings.ToLower(strings.TrimSpace(options.Security))
	if security == "reality" && strings.TrimSpace(options.PublicKey) == "" {
		return nil, Node{}, errors.New("VLESS Reality 链接缺少公钥（pbk）")
	}
	encryption := strings.TrimSpace(options.Encryption)
	if strings.EqualFold(encryption, "none") {
		encryption = ""
	}
	entry := map[string]any{
		"name":             options.Name,
		"type":             "vless",
		"server":           options.Server,
		"port":             options.Port,
		"uuid":             options.UUID,
		"udp":              options.UDP,
		"network":          network,
		"tls":              security == "tls" || security == "reality" || queryBool(options.TLS, false),
		"encryption":       encryption,
		"skip-cert-verify": queryBool(options.SkipCertVerify, false),
	}
	if flow := strings.TrimSpace(options.Flow); flow != "" {
		entry["flow"] = flow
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
			return nil, Node{}, errors.New("VLESS UDP 编码仅支持 packetaddr 或 xudp")
		}
		entry["packet-encoding"] = encoding
	}
	if security == "reality" {
		entry["reality-opts"] = map[string]any{
			"public-key": strings.TrimSpace(options.PublicKey),
			"short-id":   strings.TrimSpace(options.ShortID),
		}
	}

	path := strings.TrimSpace(options.Path)
	if path == "" {
		path = "/"
	}
	switch network {
	case "ws":
		wsOptions := map[string]any{"path": path}
		if host := strings.TrimSpace(options.Host); host != "" {
			wsOptions["headers"] = map[string]string{"Host": host}
		}
		entry["ws-opts"] = wsOptions
	case "grpc":
		if serviceName := strings.TrimSpace(options.ServiceName); serviceName != "" {
			entry["grpc-opts"] = map[string]any{"grpc-service-name": serviceName}
		}
	case "http":
		httpOptions := map[string]any{"method": firstValue(strings.ToUpper(strings.TrimSpace(options.Method)), "GET"), "path": []string{path}}
		if hosts := splitComma(options.Host); len(hosts) > 0 {
			httpOptions["headers"] = map[string][]string{"Host": hosts}
		}
		entry["http-opts"] = httpOptions
	case "h2":
		h2Options := map[string]any{"path": path}
		if hosts := splitComma(options.Host); len(hosts) > 0 {
			h2Options["host"] = hosts
		}
		entry["h2-opts"] = h2Options
	case "xhttp":
		xhttpOptions := map[string]any{"path": path}
		if host := strings.TrimSpace(options.Host); host != "" {
			xhttpOptions["host"] = host
		}
		if mode := strings.TrimSpace(options.XHTTPMode); mode != "" {
			xhttpOptions["mode"] = mode
		}
		entry["xhttp-opts"] = xhttpOptions
	}
	return entry, Node{Tag: options.Name, Type: "VLESS"}, nil
}

func normalizeVLESSTransport(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "websocket":
		return "ws"
	case "ws", "http", "h2", "grpc", "xhttp":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "tcp"
	}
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
	case "ss", "shadowsocks":
		return "Shadowsocks"
	case "direct":
		return "Direct"
	default:
		return value
	}
}
