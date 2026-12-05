# 知识库与评测

## 语料审计

旧 TXT 有 443 个干员标题。全部使用同一个六星标签，并重复混入导航文字和通用描述。新版保留经过结构化核对的常用事实，清除了旧索引和重复抓取段落。12F 更正为二星扩散术师，阿兰娜更正为五星辅助工匠。 [12F](https://prts.wiki/w/12F) · [阿兰娜](https://prts.wiki/w/阿兰娜)

目前共 458 个条目，包括 441 个干员基础档案和 17 篇攻略条目。干员基础档案取自固定版本国服数据镜像中的职业、稀有度和技能名称等字段。攻略由维护者按对应 PRTS 页面核对和撰写。基础档案覆盖面更广，打法和版本细节主要集中在这 17 篇攻略。 [固定版本的数据目录](https://github.com/Kengxxiao/ArknightsGameData/tree/a4a8be6de10f69f96490c0d3e7282759b8b0941c/zh_CN/gamedata/excel) · [攻略条目](../data/field_guide.txt)

维护时，分别取得上述版本的 `character_table.json` 和 `skill_table.json`。以下命令重新生成干员基础档案。攻略文本单独维护。

```bash
python3 scripts/build_operator_kb.py /path/to/character_table.json /path/to/skill_table.json
```

`data/*.txt` 使用 UTF‑8，每个条目包含标题、HTTPS 来源、关键词和正文。新条目应核对服区与版本，注明机制适用条件。查阅本地构建中的改动时需重新编译，因为文本随二进制嵌入。

```text
# 公开招募：标签与时长
来源 https://prts.wiki/w/公开招募
关键词 公开招募 公招 高级资深干员 九小时
正文为可核查的机制或明确标为建议的操作。
```

## RAG 策略

以词条为边界，尽量按句切分，正文每块最多 460 字符。长条目可重叠一个短句。标题和别名进入 BM25 索引，标题和正文用于嵌入。混合检索用加权倒数排名融合（RRF），让准确的词法首条优先，同时补入语义候选。最多向模型提供五块，同一来源最多两块。向量服务不可用时会自动退回本地向量或 BM25。 [Contextual Retrieval](https://www.anthropic.com/research/contextual-retrieval)

在相同的新语料上评估 24 个问题，覆盖干员名、技能、关卡缩写和口语问法。Hit@5 表示前五个片段中有包含目标事实的段落，MRR@5 衡量首个命中的排序。窗口基线使用 1,000 字符和 100 字符重叠，并用相同的排序代码。语义测试使用 macOS 自带的简体中文句向量模型。

| 分块和检索 | Hit@5 | MRR@5 | 平均送入上下文字符 |
| --- | ---: | ---: | ---: |
| 固定窗口 + BM25 | 24/24 | 0.958 | 3,738 |
| 条目切块 + BM25 | 24/24 | 1.000 | 429 |
| 固定窗口 + 纯向量 | 18/24 | 0.549 | 4,577 |
| 条目切块 + 纯向量 | 1/24 | 0.008 | 280 |
| 固定窗口 + 混合 | 24/24 | 0.979 | 4,779 |
| 条目切块 + 混合 | 24/24 | 1.000 | 485 |

短块的纯向量结果在这组数据上明显退化，因此默认使用 BM25，并在配置嵌入模型时保留 BM25 主导的混合检索。该表是用于调参的小样本离线评估，指标反映片段召回和排序。完整回答质量和实际云端嵌入模型的表现还需要另行评测。

## Agent 策略

原 Python 链每次问答先由模型改写问题，再生成答案。新 Go 工作流在本地判断短追问是否需要带入上一条明确主题，完成一次检索后提交一次流式生成请求。对话历史有长度上限，中断的回答不再作为模型历史输入。

在 12 条多轮样例中，只用当前问题和总是拼接前一问均为 7/12 首条主题命中，按需拼接为 12/12。另用本地桩确认同一回合只调用一次生成，来源编号随片段组装，回复增量按顺序发出。这里比较的是检索路由，旧版 DashScope 问题改写的输出未参与对照。 [Building effective agents](https://www.anthropic.com/research/building-effective-agents)

## 复现

```bash
go test -v ./internal/agent ./internal/rag ./internal/provider

# 可选的 macOS 语义评估
swiftc scripts/eval_apple_embeddings.swift -O -o /tmp/arkassistant-apple-embed
ARK_EVAL_EMBED_BIN=/tmp/arkassistant-apple-embed go test -v ./internal/rag
```

供应商协议测试使用本地 HTTP 服务，覆盖 OpenAI 兼容、Anthropic、Gemini、Ollama 的生成或嵌入格式，以及 Qdrant、Pinecone 和 Chroma 的向量请求。云端付费 API 需要用自己的账号和模型配置验证。
