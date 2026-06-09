package pool

import (
	"sync"
	"time"
)

// Token 代表一个 Codex 账号的 token 信息
type Token struct {
	Email         string    `json:"email"`
	RefreshToken  string    `json:"refresh_token"`
	AccessToken   string    `json:"access_token"`
	IDToken       string    `json:"id_token"`
	SavedAt       time.Time `json:"saved_at"`
	TokenSource   string    `json:"token_source"`
	FilePath      string    `json:"-"` // 来源文件路径

	// 运行时状态 (不序列化)
	mu            sync.RWMutex
	Healthy       bool      `json:"healthy"`
	LastCheck     time.Time `json:"last_check"`
	FailCount     int       `json:"fail_count"`
	QuotaUsed     float64   `json:"quota_used"`     // 0-100 百分比
	QuotaResetAt  time.Time `json:"quota_reset_at"`
	Disabled      bool      `json:"disabled"`
}

func (t *Token) IsAvailable() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.Healthy && !t.Disabled && t.AccessToken != ""
}

func (t *Token) MarkFail() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.FailCount++
	t.Healthy = false
	t.LastCheck = time.Now()
}

func (t *Token) MarkSuccess() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.FailCount = 0
	t.Healthy = true
	t.LastCheck = time.Now()
}

func (t *Token) SetQuota(used float64, resetAt time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.QuotaUsed = used
	t.QuotaResetAt = resetAt
}
