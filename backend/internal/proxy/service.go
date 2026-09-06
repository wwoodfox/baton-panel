package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	defaultController = "http://127.0.0.1:9090"
	defaultSelector   = "proxy"
	defaultDirect     = "direct"
)

// Node is an outbound offered by the Clash-compatible selector.
type Node struct {
	Tag              string `json:"tag"`
	Name             string `json:"name"`
	Type             string `json:"type"`
	Selected         bool   `json:"selected"`
	SubscriptionID   string `json:"subscription_id,omitempty"`
	SubscriptionName string `json:"subscription_name,omitempty"`
}

// Status is the proxy selector state exposed to the panel.
type Status struct {
	Selector string `json:"selector"`
	Selected string `json:"selected"`
	Enabled  bool   `json:"enabled"`
	Nodes    []Node `json:"nodes"`
}

// Controller is the subset of proxy control needed by the API handler.
type Controller interface {
	Status(context.Context) (Status, error)
	Select(context.Context, string) (Status, error)
	SetEnabled(context.Context, bool) (Status, error)
}

// SystemService manages the proxy daemon lifecycle.
type SystemService interface {
	Active(context.Context, string) (bool, error)
	SetEnabled(context.Context, string, bool) error
}

type systemdService struct{}

func (systemdService) Active(ctx context.Context, name string) (bool, error) {
	err := exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", name).Run()
	if err == nil {
		return true, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 3 {
		return false, nil
	}
	return false, fmt.Errorf("查询代理服务 %q 状态失败: %w", name, err)
}

func (systemdService) SetEnabled(ctx context.Context, name string, enabled bool) error {
	args := []string{"disable", "--now", name}
	if enabled {
		args = []string{"enable", "--now", name}
	}
	output, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("设置代理服务 %q 失败: %s", name, strings.TrimSpace(string(output)))
	}
	return nil
}

// Service controls a Clash-compatible selector through its loopback API.
type Service struct {
	controller string
	selector   string
	direct     string
	secret     string
	client     *http.Client
	service    string
	system     SystemService
	mu         sync.Mutex
	lastNode   string
}

type Option func(*Service)

func WithHTTPClient(client *http.Client) Option {
	return func(s *Service) {
		if client != nil {
			s.client = client
		}
	}
}

// WithSystemService makes the proxy switch control the daemon itself.
// When it is off, the process and its transparent-routing rules are absent.
func WithSystemService(name string) Option {
	return WithServiceManager(name, systemdService{})
}

func WithServiceManager(name string, manager SystemService) Option {
	return func(s *Service) {
		s.service = strings.TrimSpace(name)
		s.system = manager
	}
}

func New(controller, selector, direct, secret string, opts ...Option) *Service {
	if strings.TrimSpace(controller) == "" {
		controller = defaultController
	}
	if strings.TrimSpace(selector) == "" {
		selector = defaultSelector
	}
	if strings.TrimSpace(direct) == "" {
		direct = defaultDirect
	}
	s := &Service{
		controller: strings.TrimRight(controller, "/"),
		selector:   selector,
		direct:     direct,
		secret:     secret,
		client:     &http.Client{Timeout: 5 * time.Second},
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

type proxiesResponse struct {
	Proxies map[string]controllerProxy `json:"proxies"`
}

type controllerProxy struct {
	Type string   `json:"type"`
	All  []string `json:"all"`
	Now  string   `json:"now"`
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	if s.system != nil && s.service != "" {
		active, err := s.system.Active(ctx, s.service)
		if err != nil {
			return Status{}, err
		}
		if !active {
			return Status{Selector: s.selector, Nodes: []Node{}}, nil
		}
	}

	var response proxiesResponse
	if err := s.doJSON(ctx, http.MethodGet, "/proxies", nil, &response); err != nil {
		return Status{}, err
	}

	selector, ok := response.Proxies[s.selector]
	if !ok {
		return Status{}, fmt.Errorf("未找到代理选择器 %q", s.selector)
	}
	if len(selector.All) == 0 {
		return Status{}, fmt.Errorf("代理选择器 %q 没有可用节点", s.selector)
	}

	status := Status{
		Selector: s.selector,
		Selected: selector.Now,
		Enabled:  (s.system != nil && s.service != "") || selector.Now != s.direct,
		Nodes:    make([]Node, 0, len(selector.All)),
	}
	for _, tag := range selector.All {
		node := response.Proxies[tag]
		status.Nodes = append(status.Nodes, Node{
			Tag:      tag,
			Type:     node.Type,
			Selected: tag == selector.Now,
		})
	}
	if status.Enabled {
		s.rememberNode(status.Selected)
	}
	return status, nil
}

func (s *Service) Select(ctx context.Context, tag string) (Status, error) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return Status{}, fmt.Errorf("代理节点不能为空")
	}

	if s.system != nil && s.service != "" {
		active, err := s.system.Active(ctx, s.service)
		if err != nil {
			return Status{}, err
		}
		if !active {
			if err := s.system.SetEnabled(ctx, s.service, true); err != nil {
				return Status{}, err
			}
		}
	}

	status, err := s.Status(ctx)
	if err != nil {
		return Status{}, err
	}
	if !containsNode(status.Nodes, tag) {
		return Status{}, fmt.Errorf("代理节点 %q 不属于选择器", tag)
	}

	return s.selectTag(ctx, tag)
}

// SetEnabled starts or stops the managed transparent-proxy daemon. When no daemon is
// configured it keeps the legacy selector/direct behavior for older deployments.
func (s *Service) SetEnabled(ctx context.Context, enabled bool) (Status, error) {
	if s.system != nil && s.service != "" {
		if err := s.system.SetEnabled(ctx, s.service, enabled); err != nil {
			return Status{}, err
		}
		return s.Status(ctx)
	}

	status, err := s.Status(ctx)
	if err != nil {
		return Status{}, err
	}
	if status.Enabled == enabled {
		return status, nil
	}

	if !enabled {
		if !containsNode(status.Nodes, s.direct) {
			return Status{}, fmt.Errorf("直连节点 %q 不属于选择器", s.direct)
		}
		return s.selectTag(ctx, s.direct)
	}

	tag := s.lastProxyNode(status.Nodes)
	if tag == "" {
		return Status{}, fmt.Errorf("代理选择器 %q 没有可启用节点", s.selector)
	}
	return s.selectTag(ctx, tag)
}

func (s *Service) selectTag(ctx context.Context, tag string) (Status, error) {
	if err := s.doJSON(ctx, http.MethodPut, "/proxies/"+s.selector, map[string]string{"name": tag}, nil); err != nil {
		return Status{}, err
	}
	return s.Status(ctx)
}

func (s *Service) rememberNode(tag string) {
	if tag == s.direct {
		return
	}
	s.mu.Lock()
	s.lastNode = tag
	s.mu.Unlock()
}

func (s *Service) lastProxyNode(nodes []Node) string {
	s.mu.Lock()
	tag := s.lastNode
	s.mu.Unlock()
	if tag != "" && tag != s.direct && containsNode(nodes, tag) {
		return tag
	}
	for _, node := range nodes {
		if node.Tag != s.direct {
			return node.Tag
		}
	}
	return ""
}

func containsNode(nodes []Node, tag string) bool {
	for _, node := range nodes {
		if node.Tag == tag {
			return true
		}
	}
	return false
}

func (s *Service) doJSON(ctx context.Context, method, path string, payload any, target any) error {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, s.controller+path, body)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.secret != "" {
		req.Header.Set("Authorization", "Bearer "+s.secret)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("代理控制接口不可用: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return fmt.Errorf("代理控制接口返回 %s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	if target == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
		return fmt.Errorf("解析代理控制响应: %w", err)
	}
	return nil
}
