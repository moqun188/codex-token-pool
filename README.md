# Codex Token Pool

本地 Codex 号池网关 —— 用 Go 语言实现的轻量级 token 轮询服务。

## 功能特性

参考 [Codex-Manager](https://github.com/qxcnm/Codex-Manager) 和 [OpenCowork](https://github.com/AIDotNet/OpenCowork) 的设计理念：

### 来自 Codex-Manager
- ✅ Token 池管理：从 `codex_tokens/` 目录自动加载 JSON
- ✅ 轮询调度：Round-robin 自动切换可用 token
- ✅ 健康检查：定期验证 token 有效性
- ✅ OpenAI 兼容 API：`/v1/chat/completions` 等端点
- ✅ 状态持久化：运行时状态保存到 `.pool_state.json`

### 来自 OpenCowork
- ✅ 管理 API：`/api/status`, `/api/tokens`, `/api/health`
- ✅ 优雅关闭：信号处理 + 状态保存
- ✅ CORS 支持：允许跨域访问
- ✅ 请求日志：完整请求链路追踪

## 快速开始

```bash
# 1. 构建
go build -o codex-pool .

# 2. 准备 token 目录
mkdir codex_tokens
# 将 aiteam 生成的 token JSON 复制到 codex_tokens/

# 3. 启动
./codex-pool --tokens ./codex_tokens --port 9800

# 4. 配置 Codex CLI 使用本地网关
export OPENAI_BASE_URL=http://localhost:9800/v1
export OPENAI_API_KEY=sk-any-key
```

## 命令行参数

```
--config    配置文件路径 (默认: config.yaml)
--tokens    token JSON 目录 (默认: codex_tokens)
--port      监听端口 (默认: 9800)
--proxy     上游代理地址
--health-interval 健康检查间隔秒数 (默认: 300)
```

## API 端点

### OpenAI 兼容
| 端点 | 方法 | 说明 |
|------|------|------|
| `/v1/chat/completions` | POST | 聊天补全 (自动轮询 token) |
| `/v1/completions` | POST | 文本补全 |
| `/v1/models` | GET | 模型列表 |

### 管理接口
| 端点 | 方法 | 说明 |
|------|------|------|
| `/api/status` | GET | 池状态摘要 |
| `/api/tokens` | GET | token 列表 (脱敏) |
| `/api/health` | GET | 健康状态 |
| `/api/reload` | POST | 重新加载 token |

## Token JSON 格式

兼容 aiteam 输出格式：

```json
{
  "email": "user@team.example.com",
  "refresh_token": "rt_xxx...",
  "access_token": "at_xxx...",
  "id_token": "id_xxx...",
  "saved_at": "2026-06-09T12:00:00Z",
  "token_source": "codex_oauth"
}
```

## 架构

```
┌─────────────────────────────────────────┐
│           codex-token-pool              │
│                                         │
│  ┌───────────┐    ┌─────────────────┐  │
│  │ Token 池   │    │   HTTP 网关      │  │
│  │ (轮询调度) │◄───│  OpenAI 兼容     │  │
│  └─────┬─────┘    └────────┬────────┘  │
│        │                    │            │
│  ┌─────▼─────┐    ┌────────▼────────┐  │
│  │ 健康检查   │    │   管理 API       │  │
│  │ 定时任务   │    │  状态/重载       │  │
│  └───────────┘    └─────────────────┘  │
│                                         │
│  ┌───────────────────────────────────┐  │
│  │     codex_tokens/*.json           │  │
│  │     .pool_state.json (持久化)     │  │
│  └───────────────────────────────────┘  │
└─────────────────────────────────────────┘
         ▲
         │ HTTP
         ▼
   Codex CLI / 客户端
```

## 开发进度

- [x] v0.1.0: 基础 token 池 + 轮询 + API 网关
- [ ] v0.2.0: Token 自动刷新 (OAuth refresh)
- [ ] v0.3.0: Web 管理界面
- [ ] v0.4.0: 配额监控 + 告警
- [ ] v0.5.0: 多平台支持 (Claude, Gemini)

## License

MIT
