# 明日方舟攻略助手

一个基于 Go 和 Wails 的《明日方舟》桌面问答助手。支持流式回复、来源引用和独立保存的多个对话。应用内置干员档案和攻略，可以仅用本地关键词检索，也可以配置语义检索。

![新建对话、知识库入口和常见问题](docs/workspace.png)

首页插画为[《明日方舟》国服官网](https://ak.hypergryph.com/)画廊的[《苏醒》](https://web.hycdn.cn/arknights/official/pic/20210401/16b3be48c6a81b88d7ba85f9129d4244.png)（© ARKNIGHTS）。原图随应用打包，可离线显示。图片版权归原权利人所有。本项目为非官方攻略工具。

## 启动

安装 Go 1.26、Node.js 22.12+ 与相应平台的 [Wails 系统依赖](https://v2.wails.io/docs/gettingstarted/installation/)，然后在仓库根目录执行以下命令。

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1
npm --prefix frontend ci
npm --prefix frontend run build
wails doctor
wails dev
```

使用 `wails build` 生成桌面程序，输出位于 `build/bin`。使用 WebKitGTK 4.1 的 Linux 发行版需要给 Wails 命令添加 `-tags webkit2_41`。

首次使用时，在「服务设置」填写对话模型。嵌入模型和远程向量库均可选。开发环境下也可通过 `DASHSCOPE_API_KEY` 环境变量或项目目录中的旧版 `.env` 初始化百炼的 `qwen3-max`。保存过的桌面设置优先。

## 对话与知识库

- 用「新建对话」分开不同主题。各会话保留独立草稿，可在生成中切换或停止回复。侧栏按时间分组，支持搜索标题与正文。
- 回复的编号链接指向资料页，可复制整段回答。输入 token 是在本地按 `o200k_base` 对系统指令、资料、历史和当前问题的合计估算，不含协议封装、推理与输出。
- 点击输入框下的「知识库」查看国服资料版本、最近检查及错误信息，可立即检查或关闭自动更新。默认在应用运行期间每 24 小时检查一次，失败后间隔两小时重试。关闭后仍可手动检查。
- 检查请求只访问公开的 [国服数据镜像](https://github.com/Kengxxiao/ArknightsGameData)，不附带聊天记录或模型密钥。上游版本未改变时只查提交信息。需要更新时校验并提取干员数据，离线或校验失败会继续使用已有资料。手写攻略随应用发布，没有用户上传入口。

## 服务设置

| 用途 | 支持 | 配置 |
| --- | --- | --- |
| 对话 | OpenAI 兼容、百炼、DeepSeek、硅基流动、OpenRouter、Groq、Anthropic、Gemini、Ollama | 填模型名和服务所需的密钥。可输入基础地址或完整接口地址 |
| 嵌入 | OpenAI 兼容、百炼、硅基流动、OpenRouter、Gemini、Ollama | 使用支持文本嵌入的模型。首次问答会为内置知识库建立向量缓存 |
| 向量库 | 本地内存、Qdrant、Pinecone、Chroma | 本地内存无需额外服务。远程服务需要先启用嵌入 |

「识别地址」使用域名、路径和常见本地端口区分协议。反向代理和无法从地址判断的服务可以手动选协议。识别过程无需向供应商发送密钥。带密钥的远程地址使用 HTTPS。

- **Qdrant** 使用 REST 地址，如 `http://localhost:6333`。助手自动创建按知识库和嵌入模型区分的集合。
- **Pinecone** 使用预建索引的 data-plane host，索引的维度需与嵌入模型一致，推荐余弦相似度。助手在相应索引内创建独立命名空间。
- **Chroma** 本地服务默认 `http://localhost:8000`，使用 REST v2。自定义数据库填写包含 `/api/v2/tenants/<tenant>/databases/<database>` 的基础地址。Cloud 需要填写实际租户、数据库与 API 密钥。

对话保存在系统的用户配置目录下。使用远程模型时，当前问题、当前会话的近期消息和检索到的资料会发送给所配置的模型。使用远程嵌入时，内置资料和检索查询会发送给所配置的嵌入服务。手动填写的密钥保存在该应用的本地配置文件中，使用当前账号的文件权限保护。

## 从旧版迁移

退出桌面应用后，可使用 Python 3 的标准库脚本读取旧版 `memory_db/episodic.db`，将对话追加到桌面版本的 `conversations.json`。旧库只读，重复执行会跳过已导入的会话。

```bash
# macOS 示例
python3 scripts/migrate_legacy_history.py /path/to/memory_db/episodic.db \
  "$HOME/Library/Application Support/ArknightsAssistant/conversations.json"
```

Windows 的用户配置目录通常是 `%AppData%`，Linux 通常是 `$XDG_CONFIG_HOME` 或 `~/.config`。也可用 `ARK_ASSISTANT_DATA_DIR` 指定应用目录的父目录。

导入历史在本地完成，无需生成或嵌入调用。历史全文保留在磁盘上，后续问答只按预算选择近期完整轮次。

从上一个桌面版本升级时，请保留原应用目录中的 `cache/`。同一服务地址、供应商、模型和维度下，首次语义查询会按旧索引的输入顺序识别缓存，再逐条复用匹配的资料向量。查询本身仍需嵌入。新资料或更换模型可能产生嵌入费用。仅用关键词检索时没有嵌入费用。

维护者可执行 `go run ./cmd/update-kb` 更新随应用发布的干员快照。来源、固定版本构建和评测方法见 [知识库与评测](docs/evaluation.md)。

## 项目结构

| 路径 | 职责 |
| --- | --- |
| `main.go` / `app.go` | Wails 入口和应用生命周期 |
| `chat.go` / `settings.go` / `knowledge.go` | 对话任务、服务设置、更新调度与事件 |
| `frontend/` | React 聊天工作台和服务设置 |
| `internal/provider/` | API 识别、认证、模型流和向量库适配 |
| `internal/knowledge/` / `cmd/update-kb/` | 固定数据源、校验、快照生成和命令行入口 |
| `internal/rag/` | 语料、分块、BM25、向量索引与排序 |
| `internal/agent/` | 按需结合前文、组装来源和流式生成 |
| `internal/session/` / `internal/storage/` | 会话、引用和共享的原子文件写入 |
| `data/` | 随应用打包的文本语料 |

```bash
npm --prefix frontend run build
go test -race ./...
go vet ./...
```
