package health

import (
	"log"
	"time"

	"github.com/codex-token-pool/config"
	"github.com/codex-token-pool/pool"
)

type Checker struct {
	mgr     *pool.Manager
	cfg     *config.Config
	stopCh  chan struct{}
	running bool
}

func NewChecker(mgr *pool.Manager, cfg *config.Config) *Checker {
	return &Checker{
		mgr:    mgr,
		cfg:    cfg,
		stopCh: make(chan struct{}),
	}
}

func (c *Checker) Start() {
	interval := time.Duration(c.cfg.HealthInterval) * time.Second
	if interval < 60 {
		interval = 60 * time.Second
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	c.running = true
	log.Printf("🏥 健康检查已启动 (间隔: %v)", interval)

	// 启动后立即做一次检查
	c.checkAll()

	for {
		select {
		case <-ticker.C:
			c.checkAll()
		case <-c.stopCh:
			c.running = false
			return
		}
	}
}

func (c *Checker) Stop() {
	close(c.stopCh)
}

func (c *Checker) checkAll() {
	tokens := c.mgr.AllTokens()
	total := len(tokens)
	healthy := 0

	for _, t := range tokens {
		if t.Disabled {
			continue
		}

		// 简单检查: 如果有 access_token 就认为可用
		// 更完整的检查需要实际调用 OpenAI API 验证
		if t.AccessToken != "" {
			t.MarkSuccess()
			healthy++
		} else if t.RefreshToken != "" {
			// 有 refresh_token 但没有 access_token，标记为需要刷新
			t.MarkFail()
		} else {
			t.MarkFail()
		}
	}

	log.Printf("🏥 健康检查完成: %d/%d 健康", healthy, total)

	// 定期保存状态
	c.mgr.SaveState()
}
