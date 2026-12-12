import React, { memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import remarkCjkFriendly from 'remark-cjk-friendly/parseOnly'
import { ArrowDown, Check, Copy, ExternalLink, RadioTower } from 'lucide-react'
import { openReference } from './bridge'

function Reference({ href, title, children }) {
  if (!href?.startsWith('https://')) return <span>{children}</span>
  return <a href={href} title={title} onClick={openReference}>{children}</a>
}

const markdownComponents = { a: Reference }
// Only convert valid source numbers in prose, leaving code and links intact.
function citations(sources) {
  function expand(node) {
    if (node.type === 'link' || node.type === 'linkReference') return node
    if (node.type !== 'text') {
      if (node.children) node.children = node.children.flatMap(expand)
      return node
    }
    const parts = []
    let start = 0
    for (const match of node.value.matchAll(/\[([1-9]\d*)\]/g)) {
      const source = sources[Number(match[1]) - 1]
      if (!source?.url?.startsWith('https://')) continue
      if (match.index > start) parts.push({ type: 'text', value: node.value.slice(start, match.index) })
      parts.push({ type: 'link', url: source.url, title: source.title, children: [{ type: 'text', value: match[0] }] })
      start = match.index + match[0].length
    }
    if (!start) return node
    if (start < node.value.length) parts.push({ type: 'text', value: node.value.slice(start) })
    return parts
  }
  return expand
}
const blockedElements = ['img']

function CopyAnswer({ text }) {
  const [label, setLabel] = useState('')
  useEffect(() => {
    if (!label) return
    const timer = setTimeout(() => setLabel(''), 2000)
    return () => clearTimeout(timer)
  }, [label])

  async function copy() {
    try {
      const success = window.runtime?.ClipboardSetText
        ? await window.runtime.ClipboardSetText(text)
        : await navigator.clipboard.writeText(text)
      setLabel(success === false ? '复制失败' : '已复制')
    } catch {
      setLabel('复制失败')
    }
  }

  return (
    <button className="copy-answer" type="button" onClick={copy} aria-label="复制回复">
      {label === '已复制' ? <Check size={13} /> : <Copy size={13} />}
      <span aria-live="polite">{label || '复制'}</span>
    </button>
  )
}

const Message = memo(function Message({ role, content, sources, status, inputTokens, working, mode }) {
  const plugins = useMemo(() => {
    const parsers = [remarkGfm, remarkCjkFriendly]
    if (sources?.length) parsers.push([citations, sources])
    return parsers
  }, [sources])
  if (role === 'user') return <article aria-label="我的问题" className="user-message">{content}</article>
  return (
    <article className="assistant-message">
      <div className="message-name"><RadioTower size={16} />攻略助手{working && <span className="pulse-dot" />}</div>
      <div className="markdown">
        {content && (
          <Markdown remarkPlugins={plugins} components={markdownComponents} disallowedElements={blockedElements} skipHtml>
            {content}
          </Markdown>
        )}
        {!content && working && <span className="working-text" role="status">{mode ? '正在生成回复…' : '正在查阅资料…'}</span>}
      </div>
      {status && <div className="reply-status">{status === 'cancelled' ? '已停止生成' : '回复未完成'}</div>}
      {sources?.length > 0 && (
        <div className="sources" aria-label="参考资料">
          {sources.map((source, index) => (
            <a href={source.url} onClick={openReference} key={source.url} title={source.title}>
              <span>{index + 1}</span>{source.title}<ExternalLink size={12} />
            </a>
          ))}
        </div>
      )}
      <div className="reply-meta">
        {inputTokens > 0 && (
          <span title="按 o200k_base 估算，含系统提示、历史、资料和当前问题。实际用量以供应商为准。">
            约 {inputTokens.toLocaleString('zh-CN')} 输入 token
          </span>
        )}
        {!working && content && <CopyAnswer text={content} />}
      </div>
    </article>
  )
})

export default function Conversation({ item, stream }) {
  const [pinned, setPinned] = useState(true)
  const timeline = useRef()
  useLayoutEffect(() => {
    if (pinned) timeline.current.scrollTop = timeline.current.scrollHeight
  }, [item, stream, pinned])

  return (
    <section className="conversation" aria-label="对话消息">
      <div className="timeline" ref={timeline} onScroll={event => {
        const node = event.currentTarget
        setPinned(node.scrollHeight - node.scrollTop - node.clientHeight < 65)
      }}>
        <div className="messages layout-width">
          {item?.messages?.map((message, index) => <Message key={index} {...message} />)}
          {(stream?.running || stream?.content) && (
            <Message role="assistant" content={stream.content} sources={stream.sources}
              inputTokens={stream.inputTokens} mode={stream.mode} working={stream.running} />
          )}
          {stream?.warning && <p className="warning" role="status">{stream.warning}</p>}
        </div>
      </div>
      {!pinned && <button className="to-bottom secondary-button" onClick={() => setPinned(true)}><ArrowDown size={15} />回到最新回复</button>}
    </section>
  )
}
