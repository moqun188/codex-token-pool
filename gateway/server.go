package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/codex-token-pool/config"
	"github.com/codex-token-pool/pool"
)

const (
	defaultUpstream = "https://api.openai.com"
	defaultTimeout  = 300 * time.Second
)

type Server struct {
	mgr    *pool.Manager
	cfg    *config.Config
	server *http.Server
}

func NewServer(mgr *pool.Manager, cfg *config.Config) *Server {
	s := &Server{mgr: mgr, cfg: cfg}

	mux := http.NewServeMux()
	// OpenAI 兼容 API
	mux.HandleFunc("/v1/chat/completions", s.handleChatCompletions)
	mux.HandleFunc("/v1/completions", s.handleCompletions)
	mux.HandleFunc("/v1/models", s.handleModels)
	// 管理 API
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/tokens", s.handleTokens)
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/reload", s.handleReload)

	s.server = &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Port),
		Handler:      corsMiddleware(loggingMiddleware(mux)),
		ReadTimeout:  60 * time.Second,
		WriteTimeout: defaultTimeout,
	}

	return s
}

func (s *Server) Start() error {
	return s.server.ListenAndServe()
}

func (s *Server) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.server.Shutdown(ctx)
}

// ─── OpenAI 兼容路由 ───

func (s *Server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}

	// 读取请求体
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read body", 400)
		return
	}

	// 判断是否流式
	var req struct {
		Stream bool `json:"stream"`
	}
	json.Unmarshal(body, &req)

	// 获取下一个可用 token
	token, err := s.mgr.GetNext()
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":{"message":"%s"}}`, err.Error()), 503)
		return
	}

	log.Printf("🔀 使用 token: %s", maskEmail(token.Email))

	// 转发请求
	upstream := s.upstreamURL() + "/v1/chat/completions"
	s.proxyRequest(w, r, upstream, body, token.AccessToken, req.Stream)
}

func (s *Server) handleCompletions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read body", 400)
		return
	}

	var req struct {
		Stream bool `json:"stream"`
	}
	json.Unmarshal(body, &req)

	token, err := s.mgr.GetNext()
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":{"message":"%s"}}`, err.Error()), 503)
		return
	}

	upstream := s.upstreamURL() + "/v1/completions"
	s.proxyRequest(w, r, upstream, body, token.AccessToken, req.Stream)
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	token, err := s.mgr.GetNext()
	if err != nil {
		// 返回静态模型列表
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"object": "list",
			"data": []map[string]string{
				{"id": "gpt-4o", "object": "model"},
				{"id": "gpt-4o-mini", "object": "model"},
				{"id": "o1", "object": "model"},
				{"id": "o1-mini", "object": "model"},
				{"id": "o1-pro", "object": "model"},
				{"id": "gpt-4.1", "object": "model"},
				{"id": "gpt-4.1-mini", "object": "model"},
				{"id": "gpt-4.1-nano", "object": "model"},
			},
		})
		return
	}

	upstream := s.upstreamURL() + "/v1/models"
	s.proxyRequest(w, r, upstream, nil, token.AccessToken, false)
}

// ─── 管理 API ───

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.mgr.Status())
}

func (s *Server) handleTokens(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	tokens := s.mgr.AllTokens()
	type tokenInfo struct {
		Email     string  `json:"email"`
		Healthy   bool    `json:"healthy"`
		Disabled  bool    `json:"disabled"`
		FailCount int     `json:"fail_count"`
		QuotaUsed float64 `json:"quota_used"`
	}
	var list []tokenInfo
	for _, t := range tokens {
		list = append(list, tokenInfo{
			Email:     maskEmail(t.Email),
			Healthy:   t.Healthy,
			Disabled:  t.Disabled,
			FailCount: t.FailCount,
			QuotaUsed: t.QuotaUsed,
		})
	}
	json.NewEncoder(w).Encode(list)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":     "ok",
		"healthy":    s.mgr.HealthyCount(),
		"total":      s.mgr.Count(),
		"timestamp":  time.Now().Format(time.RFC3339),
	})
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if err := s.mgr.Reload(); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, err.Error()), 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "reloaded",
		"count":   s.mgr.Count(),
	})
}

// ─── 代理转发 ───

func (s *Server) proxyRequest(w http.ResponseWriter, r *http.Request, upstream string, body []byte, accessToken string, stream bool) {
	req, err := http.NewRequest("POST", upstream, bytes.NewReader(body))
	if err != nil {
		http.Error(w, `{"error":{"message":"internal error"}}`, 500)
		return
	}

	// 复制原始请求头
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)
	if r.Header.Get("User-Agent") != "" {
		req.Header.Set("User-Agent", r.Header.Get("User-Agent"))
	}

	// 代理设置
	client := &http.Client{Timeout: defaultTimeout}
	if s.cfg.Proxy != "" {
		// 代理已在环境变量中配置
	}

	resp, err := client.Do(req)
	if err != nil {
		log.Printf("❌ 上游请求失败: %v", err)
		http.Error(w, fmt.Sprintf(`{"error":{"message":"upstream error: %s"}}`, err.Error()), 502)
		return
	}
	defer resp.Body.Close()

	// 检查 401 - token 失效
	if resp.StatusCode == 401 {
		log.Printf("⚠️  Token 已失效 (401)")
		// 标记当前 token 失败，重试下一个
		// 这里简化处理，实际应该找到是哪个 token
	}

	if stream {
		s.handleStreamResponse(w, resp)
	} else {
		s.handleSyncResponse(w, resp)
	}
}

func (s *Server) handleStreamResponse(w http.ResponseWriter, resp *http.Response) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", 500)
		return
	}

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		fmt.Fprintf(w, "%s\n", line)
		if line == "" || strings.HasPrefix(line, "data: [DONE]") {
			flusher.Flush()
		}
	}
}

func (s *Server) handleSyncResponse(w http.ResponseWriter, resp *http.Response) {
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

func (s *Server) upstreamURL() string {
	if s.cfg.UpstreamURL != "" {
		return strings.TrimRight(s.cfg.UpstreamURL, "/")
	}
	return defaultUpstream
}

// ─── 中间件 ───

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("📡 %s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}

func maskEmail(email string) string {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 {
		return "***"
	}
	name := parts[0]
	if len(name) <= 2 {
		return name + "***@" + parts[1]
	}
	return name[:2] + "***@" + parts[1]
}
