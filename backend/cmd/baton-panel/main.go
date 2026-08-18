package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/api"
	"baton-panel/internal/auth"
	"baton-panel/internal/config"
	"baton-panel/internal/files"
	"baton-panel/internal/interfaces"
	"baton-panel/internal/location"
	"baton-panel/internal/modem"
	"baton-panel/internal/proxy"
	"baton-panel/internal/service/system"
	"baton-panel/internal/tlsutil"
	"baton-panel/internal/wifi"
	"baton-panel/internal/wificalling"
	"baton-panel/internal/ws"
	"baton-panel/web"
)

const dashboardPushInterval = 5 * time.Second

func main() {
	cfgPath := flag.String("config", "config.yaml", "配置文件路径")
	flag.Parse()

	// 配置文件不存在时，自动在给定路径创建一份默认配置
	if _, err := os.Stat(*cfgPath); os.IsNotExist(err) {
		log.Printf("配置文件 %s 不存在，自动生成默认配置", *cfgPath)
		def := config.Default()
		def.Auth.JWTSecret = randSecret(32)
		// 确保父目录存在
		if dir := filepath.Dir(*cfgPath); dir != "" {
			os.MkdirAll(dir, 0o755)
		}
		if err := config.Save(*cfgPath, def); err != nil {
			log.Fatalf("写入默认配置失败: %v", err)
		}
		log.Printf("已生成 %s，请按需修改后重启", *cfgPath)
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// JWT secret 为空时重新生成（避免默认值上生产）
	if cfg.Auth.JWTSecret == "" || cfg.Auth.JWTSecret == "baton-panel-default-secret-change-me" {
		cfg.Auth.JWTSecret = randSecret(32)
		_ = config.Save(*cfgPath, cfg)
		log.Printf("已为 %s 生成随机 JWT secret", *cfgPath)
	}

	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}

	authSvc := auth.New(cfg)
	collector := system.NewCollector()
	hub := ws.NewHub(collector)
	statsH := api.NewStatsHandler(collector)
	filesSvc := files.New(cfg.Files.Root)
	filesH := api.NewFilesHandler(filesSvc)
	wifiSvc := wifi.New(cfg.WiFi.Iface)
	wifiH := api.NewWifiHandler(wifiSvc)
	wifiCallingSvc, err := wificalling.New(wificalling.DefaultConfig(cfg.WiFi.Iface))
	if err != nil {
		log.Printf("初始化 Wi-Fi Calling 监控失败: %v", err)
	}
	var wifiCallingH *api.WiFiCallingHandler
	if wifiCallingSvc != nil {
		wifiCallingH = api.NewWiFiCallingHandler(wifiCallingSvc)
		go wifiCallingSvc.Run(context.Background())
	}
	modemSvc := modem.New()
	modemH := api.NewModemHandler(modemSvc)
	interfacesSvc := interfaces.NewService()
	interfacesH := api.NewInterfacesHandler(interfacesSvc)
	proxySvc := proxy.New(cfg.Proxy.Controller, cfg.Proxy.Selector, cfg.Proxy.Direct, cfg.Proxy.Secret, proxy.WithSystemService(cfg.Proxy.Service))
	proxyCatalog := proxy.NewMihomoCatalog(cfg.Proxy.ConfigPath, cfg.Proxy.Selector, cfg.Proxy.Service)
	proxyH := api.NewProxyHandler(proxySvc, proxyCatalog)
	locationSvc, err := location.New(location.DefaultConfig(cfg.WiFi.Iface))
	if err != nil {
		log.Fatalf("初始化定位模块失败: %v", err)
	}
	if err := locationSvc.Restore(); err != nil {
		log.Printf("定位模块恢复失败: %v", err)
	} else if locationSvc.Status().Enabled {
		log.Printf("  Apple 网络定位: 已恢复")
	}
	locationH := api.NewLocationHandler(locationSvc)

	go hub.Run(dashboardPushInterval)

	// 后台探测 modem path 并启动短信/来电监听（不阻塞启动）
	go func() {
		// 等待 ModemManager 就绪（重启后 modem 可能要几秒才上线）
		var modemPath string
		for i := 0; i < 30; i++ {
			if p, err := modemSvc.ModemPath(); err == nil {
				modemPath = p
				break
			}
			time.Sleep(2 * time.Second)
		}
		if modemPath == "" {
			log.Printf("  短信监听: 未发现 modem，短信功能不可用")
			return
		}
		log.Printf("  短信监听: modem path=%s", modemPath)

		// 短信缓存持久化路径
		cacheFile := filepath.Join(filepath.Dir(*cfgPath), "sms_cache.json")
		listener := modem.NewSMSListener(cacheFile, modemPath)
		modemSvc.SetListener(listener)

		ctx, cancel := context.WithCancel(context.Background())
		_ = cancel
		callCacheFile := filepath.Join(filepath.Dir(*cfgPath), "call_cache.json")
		callMonitor := modem.NewCallMonitor(callCacheFile)
		modemSvc.SetCallMonitor(callMonitor)
		go callMonitor.Start(ctx, modemSvc)
		listener.Start(ctx)
	}()

	r := gin.New()
	r.Use(gin.Recovery())

	// 上传需要更大的内存缓冲（默认 32MB）
	r.MaxMultipartMemory = 32 << 20

	handler := api.NewHandler(cfg, authSvc, web.FS())
	handler.Register(r, statsH, hub, cfg.Terminal.Shell, filesH, wifiH, modemH, interfacesH, proxyH, locationH, wifiCallingH)

	addr := cfg.Server.Addr
	if env := os.Getenv("BATON_ADDR"); env != "" {
		addr = env
	}

	log.Printf("baton-panel 启动中...")
	log.Printf("  监听地址: %s", addr)
	log.Printf("  配置文件: %s", *cfgPath)
	log.Printf("  默认账号: %s (首次登录强制改密=%v)", cfg.Auth.Username, cfg.Auth.MustChange)

	srv := &http.Server{Addr: addr, Handler: r}

	if cfg.TLS.Enabled {
		// 证书不存在则自动生成自签证书
		if err := tlsutil.EnsureSelfSigned(cfg.TLS.CertFile, cfg.TLS.KeyFile, cfg.TLS.Hosts); err != nil {
			log.Fatalf("准备 TLS 证书失败: %v", err)
		}
		log.Printf("  HTTPS: 已启用 (cert=%s key=%s)", cfg.TLS.CertFile, cfg.TLS.KeyFile)
		if cfg.TLS.Hosts != "" {
			log.Printf("  证书 SAN: %s", cfg.TLS.Hosts)
		}
		log.Printf("访问 https://<设备IP>%s", addr)
		if err := srv.ListenAndServeTLS(cfg.TLS.CertFile, cfg.TLS.KeyFile); err != nil {
			log.Fatalf("HTTPS 启动失败: %v (确认端口 %s 未被占用)", err, addr)
		}
	} else {
		log.Printf("  HTTP: 未启用 TLS")
		log.Printf("访问 http://<设备IP>%s", addr)
		if err := srv.ListenAndServe(); err != nil {
			log.Fatalf("HTTP 启动失败: %v (确认端口 %s 未被占用)", err, addr)
		}
	}
}

// randSecret 生成 n 字节的十六进制随机串
func randSecret(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// 极端情况退回到时间戳
		return hex.EncodeToString([]byte(time.Now().String()))
	}
	return hex.EncodeToString(b)
}
