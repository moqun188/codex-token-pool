package pool

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Manager 管理 token 池
type Manager struct {
	tokens    []*Token
	mu        sync.RWMutex
	counter   atomic.Int64
	tokenDir  string
	stateFile string
}

type stateData struct {
	Tokens []tokenState `json:"tokens"`
}

type tokenState struct {
	Email     string  `json:"email"`
	Healthy   bool    `json:"healthy"`
	FailCount int     `json:"fail_count"`
	QuotaUsed float64 `json:"quota_used"`
	Disabled  bool    `json:"disabled"`
}

func NewManager(tokenDir string) (*Manager, error) {
	m := &Manager{
		tokenDir:  tokenDir,
		stateFile: filepath.Join(tokenDir, ".pool_state.json"),
	}
	if err := m.loadTokens(); err != nil {
		return nil, err
	}
	m.loadState()
	return m, nil
}

func (m *Manager) loadTokens() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// 扫描 codex_tokens 目录下所有 JSON 文件
	pattern := filepath.Join(m.tokenDir, "**", "*.json")
	files, err := filepath.Glob(pattern)
	if err != nil {
		// 尝试直接扫描子目录
		files = m.scanJSONFiles(m.tokenDir)
	}

	if len(files) == 0 {
		// 也扫描当前目录下的 JSON
		files = m.scanJSONFiles(m.tokenDir)
	}

	seen := make(map[string]bool)
	for _, f := range files {
		t, err := loadTokenFile(f)
		if err != nil {
			log.Printf("⚠️  跳过 %s: %v", f, err)
			continue
		}
		if seen[t.Email] {
			continue
		}
		seen[t.Email] = true
		t.FilePath = f
		t.Healthy = true // 默认健康，等待检查
		m.tokens = append(m.tokens, t)
	}

	if len(m.tokens) == 0 {
		return fmt.Errorf("未找到任何有效 token 文件 (目录: %s)", m.tokenDir)
	}
	return nil
}

func (m *Manager) scanJSONFiles(dir string) []string {
	var files []string
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() && filepath.Ext(path) == ".json" && filepath.Base(path) != ".pool_state.json" {
			files = append(files, path)
		}
		return nil
	})
	return files
}

func loadTokenFile(path string) (*Token, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var t Token
	// 尝试直接解析
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, err
	}

	// 兼容不同格式: 有些文件可能是嵌套结构
	if t.RefreshToken == "" && t.AccessToken == "" {
		// 尝试 map 格式
		var raw map[string]interface{}
		json.Unmarshal(data, &raw)
		if rt, ok := raw["refresh_token"].(string); ok {
			t.RefreshToken = rt
		}
		if at, ok := raw["access_token"].(string); ok {
			t.AccessToken = at
		}
		if id, ok := raw["id_token"].(string); ok {
			t.IDToken = id
		}
		if email, ok := raw["email"].(string); ok {
			t.Email = email
		}
	}

	if t.RefreshToken == "" && t.AccessToken == "" {
		return nil, fmt.Errorf("无有效 token")
	}
	return &t, nil
}

// GetNext 轮询获取下一个可用 token
func (m *Manager) GetNext() (*Token, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(m.tokens) == 0 {
		return nil, fmt.Errorf("token 池为空")
	}

	n := len(m.tokens)
	start := int(m.counter.Add(1) - 1)

	for i := 0; i < n; i++ {
		idx := (start + i) % n
		if m.tokens[idx].IsAvailable() {
			return m.tokens[idx], nil
		}
	}

	return nil, fmt.Errorf("所有 token 不可用 (共 %d 个)", n)
}

// GetByIndex 获取指定索引的 token
func (m *Manager) GetByIndex(idx int) (*Token, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if idx < 0 || idx >= len(m.tokens) {
		return nil, fmt.Errorf("索引越界")
	}
	return m.tokens[idx], nil
}

// Count 返回 token 总数
func (m *Manager) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.tokens)
}

// HealthyCount 返回健康 token 数
func (m *Manager) HealthyCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	count := 0
	for _, t := range m.tokens {
		if t.IsAvailable() {
			count++
		}
	}
	return count
}

// AllTokens 返回所有 token (只读)
func (m *Manager) AllTokens() []*Token {
	m.mu.RLock()
	defer m.mu.RUnlock()
	dst := make([]*Token, len(m.tokens))
	copy(dst, m.tokens)
	return dst
}

// Reload 重新加载 token 文件
func (m *Manager) Reload() error {
	return m.loadTokens()
}

// SaveState 保存运行时状态
func (m *Manager) SaveState() {
	m.mu.RLock()
	defer m.mu.RUnlock()

	state := stateData{}
	for _, t := range m.tokens {
		state.Tokens = append(state.Tokens, tokenState{
			Email:     t.Email,
			Healthy:   t.Healthy,
			FailCount: t.FailCount,
			QuotaUsed: t.QuotaUsed,
			Disabled:  t.Disabled,
		})
	}

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return
	}
	os.WriteFile(m.stateFile, data, 0644)
	log.Printf("💾 状态已保存 (%d tokens)", len(state.Tokens))
}

func (m *Manager) loadState() {
	data, err := os.ReadFile(m.stateFile)
	if err != nil {
		return
	}

	var state stateData
	if err := json.Unmarshal(data, &state); err != nil {
		return
	}

	stateMap := make(map[string]tokenState)
	for _, s := range state.Tokens {
		stateMap[s.Email] = s
	}

	for _, t := range m.tokens {
		if s, ok := stateMap[t.Email]; ok {
			t.Healthy = s.Healthy
			t.FailCount = s.FailCount
			t.QuotaUsed = s.QuotaUsed
			t.Disabled = s.Disabled
		}
	}
	log.Printf("📋 已恢复运行时状态")
}

// Status 返回池状态摘要
func (m *Manager) Status() map[string]interface{} {
	m.mu.RLock()
	defer m.mu.RUnlock()

	total := len(m.tokens)
	healthy := 0
	disabled := 0
	var avgQuota float64

	for _, t := range m.tokens {
		if t.IsAvailable() {
			healthy++
		}
		if t.Disabled {
			disabled++
		}
		avgQuota += t.QuotaUsed
	}
	if total > 0 {
		avgQuota /= float64(total)
	}

	return map[string]interface{}{
		"total":       total,
		"healthy":     healthy,
		"disabled":    disabled,
		"unhealthy":   total - healthy - disabled,
		"avg_quota":   fmt.Sprintf("%.1f%%", avgQuota),
		"updated_at":  time.Now().Format(time.RFC3339),
	}
}
