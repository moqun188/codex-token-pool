package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/codex-token-pool/config"
	"github.com/codex-token-pool/gateway"
	"github.com/codex-token-pool/health"
	"github.com/codex-token-pool/pool"
)

func main() {
	cfgPath := flag.String("config", "config.json", "配置文件路径")
	tokenDir := flag.String("tokens", "codex_tokens", "token JSON 目录")
	port := flag.Int("port", 9800, "API 网关监听端口")
	proxy := flag.String("proxy", "", "上游代理地址 (如 http://127.0.0.1:7897)")
	healthInterval := flag.Int("health-interval", 300, "健康检查间隔(秒)")
	flag.Parse()

	cfg := &config.Config{
		TokenDir:       *tokenDir,
		Port:           *port,
		Proxy:          *proxy,
		HealthInterval: *healthInterval,
	}

	// 尝试从配置文件加载
	if err := config.LoadFromFile(*cfgPath, cfg); err != nil {
		log.Printf("ℹ️  未找到配置文件，使用默认配置: %v", err)
	}

	log.Printf("🚀 Codex Token Pool 启动中...")
	log.Printf("📂 Token 目录: %s", cfg.TokenDir)
	log.Printf("🔌 监听端口: %d", cfg.Port)

	// 初始化 token 池
	mgr, err := pool.NewManager(cfg.TokenDir)
	if err != nil {
		log.Fatalf("❌ 加载 token 失败: %v", err)
	}
	log.Printf("✅ 已加载 %d 个 token", mgr.Count())

	// 启动健康检查
	checker := health.NewChecker(mgr, cfg)
	go checker.Start()

	// 启动 API 网关
	srv := gateway.NewServer(mgr, cfg)

	// 优雅退出
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-quit
		log.Println("🛑 正在关闭...")
		srv.Stop()
		checker.Stop()
		mgr.SaveState()
		os.Exit(0)
	}()

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("  Codex Token Pool - 本地号池网关")
	fmt.Printf("  API: http://localhost:%d/v1\n", cfg.Port)
	fmt.Println("  管理: http://localhost:%d/api/status\n", cfg.Port)
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	if err := srv.Start(); err != nil {
		log.Fatalf("❌ 服务启动失败: %v", err)
	}
}
