# 明日方舟攻略助手

这是一个 Go / Wails 桌面应用。Wails 绑定是前端与后端的入口。聊天事件通过 `chat:stream` 发送，并携带会话和请求标识。

- 在 `internal/agent/` 编排回答流程，在 `internal/rag/` 处理分块、检索和融合。
- 在 `internal/provider/` 处理供应商协议。新增供应商时，用本地 HTTP 测试服务器检查请求和流格式。
- 在 `internal/session/` 管理本地会话，持久化使用 `internal/storage/` 的原子写入。不要将用户的密钥、记录或缓存加入版本库。
- `internal/knowledge/` 负责生成与校验干员快照，更新内置资料用 `go run ./cmd/update-kb`。手写攻略单独维护。旧版向量迁移清单 `internal/rag/v2-inputs.json.gz` 固定对应 `047ee66`，更新知识库时不要改动。
- 在根目录的 `chat.go`、`knowledge.go` 和 `settings.go` 维护 Wails 绑定。前端的会话和知识库事件分别由 `useChat` 与 `useKnowledge` 处理。
- 前端插画使用可追溯的《明日方舟》官方素材或作者允许使用的二创，注明出处和署名。不要使用 AI 生成的图片。
- 变更检索策略时，同时比较召回率、排序与送入模型的上下文长度。使用 `docs/evaluation.md` 的命令复现。
- 前端构建后运行 `go test -race ./...` 和 `go vet ./...`。流式相关修改应覆盖中断、取消和跨会话切换。

编排遵循 Anthropic 的增强 LLM 工作流建议。对话历史、检索和生成各自可测，每次回答只需一次生成调用。仓库入口和维护说明集中在此文件与 README。 [Building effective agents](https://www.anthropic.com/research/building-effective-agents) · [Claude Code best practices](https://www.anthropic.com/research/claude-code-best-practices)
