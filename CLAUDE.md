# 明日方舟攻略助手

这是一个 Go / Wails 桌面应用。Wails 绑定是前端与后端的入口。聊天事件通过 `chat:stream` 发送，并携带会话和请求标识。

- 在 `internal/agent/` 编排回答流程，在 `internal/rag/` 处理分块、检索和融合。
- 在 `internal/provider/` 处理供应商协议。新增供应商时，用本地 HTTP 测试服务器检查请求和流格式。
- 用户状态写入 `internal/session/` 管理的文件。检索内容来自 `data/` 中由维护者更新的文本。
- 变更检索策略时，同时比较召回率、排序与送入模型的上下文长度。使用 `docs/evaluation.md` 的命令复现。
- 前端构建后运行 `go test -race ./...` 和 `go vet ./...`。流式相关修改应覆盖中断、取消和跨会话切换。

编排遵循 Anthropic 的增强 LLM 工作流建议。对话历史、检索和生成各自可测，每次回答只需一次生成调用。仓库入口和维护说明集中在此文件与 README。 [Building effective agents](https://www.anthropic.com/research/building-effective-agents) · [Claude Code best practices](https://www.anthropic.com/research/claude-code-best-practices)
