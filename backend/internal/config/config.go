package config

import (
	"os"

	"gopkg.in/yaml.v3"
)

// Config 是 baton-panel 的全局配置，单 YAML 文件持久化。
type Config struct {
	Platform PlatformConfig `yaml:"platform"`
	Server   ServerConfig   `yaml:"server"`
	Auth     AuthConfig     `yaml:"auth"`
	Terminal TerminalConfig `yaml:"terminal"`
	TLS      TLSConfig      `yaml:"tls"`
	Files    FilesConfig    `yaml:"files"`
	WiFi     WiFiConfig     `yaml:"wifi"`
	Proxy    ProxyConfig    `yaml:"proxy"`
}

// PlatformConfig describes the host operating system integration.
// The DD-WRT build uses command-based lifecycle control instead of systemd.
type PlatformConfig struct {
	Kind string `yaml:"kind"`
}

type ProxyConfig struct {
	Controller string `yaml:"controller"`
	Selector   string `yaml:"selector"`
	Direct     string `yaml:"direct"`
	Secret     string `yaml:"secret"`
	Service    string `yaml:"service"`
	Manager    string `yaml:"manager"`
	Command    string `yaml:"command"`
	ConfigPath string `yaml:"config_path"`
}

type WiFiConfig struct {
	Iface   string `yaml:"iface"`   // 客户端网段所在接口，默认 wlan0
	Manager string `yaml:"manager"` // networkmanager / hostapd
}

type FilesConfig struct {
	// Root 是文件管理允许访问的根目录，超出此目录的路径会被拒绝。
	Root string `yaml:"root"`
}

type ServerConfig struct {
	Addr string `yaml:"addr"`
}

// TLSConfig 控制 HTTPS 启用与证书路径。
// Enabled=true 时走 ListenAndServeTLS；证书不存在则启动时自动生成自签证书。
type TLSConfig struct {
	Enabled  bool   `yaml:"enabled"`
	CertFile string `yaml:"cert_file"`
	KeyFile  string `yaml:"key_file"`
	// Hosts 用于自签证书 SAN，逗号分隔；如 "192.168.99.1,192.168.68.1"
	Hosts string `yaml:"hosts"`
}

type AuthConfig struct {
	Username   string `yaml:"username"`
	Password   string `yaml:"password"` // bcrypt hash
	JWTSecret  string `yaml:"jwt_secret"`
	MustChange bool   `yaml:"must_change"` // 首次登录强制改密
}

type TerminalConfig struct {
	Shell string `yaml:"shell"` // 默认 /bin/bash
	Cols  uint16 `yaml:"cols"`
	Rows  uint16 `yaml:"rows"`
}

// Default 返回内置默认配置。首次启动无配置文件时使用。
func Default() *Config {
	return &Config{
		Platform: PlatformConfig{Kind: "baton"},
		Server:   ServerConfig{Addr: ":8080"},
		Auth: AuthConfig{
			Username:   "admin",
			Password:   "", // 启动时若空则用 admin 的 bcrypt hash 占位
			JWTSecret:  "baton-panel-default-secret-change-me",
			MustChange: true,
		},
		Terminal: TerminalConfig{
			Shell: "/bin/bash",
			Cols:  120,
			Rows:  32,
		},
		TLS: TLSConfig{
			Enabled:  true, // 默认开启 HTTPS，避免 Chrome 强制升级导致的 unreachable
			CertFile: "/etc/baton-panel/cert.pem",
			KeyFile:  "/etc/baton-panel/key.pem",
			Hosts:    "",
		},
		Files: FilesConfig{
			Root: "/root", // 默认只允许访问 /root
		},
		WiFi: WiFiConfig{
			Iface:   "wlan0",
			Manager: "networkmanager",
		},
		Proxy: ProxyConfig{
			Controller: "http://127.0.0.1:9090",
			Selector:   "proxy",
			Direct:     "direct",
			Service:    "mihomo",
			Manager:    "systemd",
			ConfigPath: "/etc/mihomo/config.yaml",
		},
	}
}

// Load 从路径读取配置；文件不存在则返回 Default。
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Default(), nil
		}
		return nil, err
	}
	c := *Default()
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// Save 把配置写回 YAML 文件。
func Save(path string, c *Config) error {
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
