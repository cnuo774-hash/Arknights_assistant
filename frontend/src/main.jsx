import React, { useEffect, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import {
  ArrowDown, ArrowRight, ArrowUp, BookOpen, Bot, Check, ChevronRight, CircleHelp, Database,
  ExternalLink, Layers3, Menu, MessageSquare, Plus, RadioTower, Settings2, Shield, Square,
  Swords, Target, Trash2, UserRound, X,
} from 'lucide-react'
import { backend, openReference, subscribe } from './bridge'
import Settings from './Settings'
import './style.css'

const examples = [
  { title: '干员养成', hint: '山推荐专精哪个技能？', icon: Swords },
  { title: '关卡攻略', hint: 'LS-6 是刷什么材料的？', icon: Target },
  { title: '集成战略', hint: '集成战略里怎么分配希望？', icon: Layers3 },
  { title: '机制查询', hint: '公开招募出高级资深干员怎么办？', icon: CircleHelp },
]

function useChat() {
  const [state, setState] = useState(null)
  const [active, setActive] = useState('')
  const [streams, setStreams] = useState({})
  const [notice, setNotice] = useState('')
  const requests = useRef(new Map())

  function updateSession(item) {
    if (!item) return
    setState(previous => ({
      ...previous,
      sessions: [item, ...previous.sessions.filter(session => session.id !== item.id)],
    }))
  }

  useEffect(() => {
    let mounted = true
    const stop = subscribe(event => {
      if (requests.current.get(event.sessionId) !== event.requestId) return
      if (event.type === 'started' || event.type === 'done') updateSession(event.session)
      if (event.type === 'done') requests.current.delete(event.sessionId)
      setStreams(previous => {
        const current = previous[event.sessionId] ?? {}
        let next = current
        if (event.type === 'sources') next = { ...current, sources: event.sources, mode: event.mode, warning: event.warning }
        if (event.type === 'delta') next = { ...current, content: (current.content || '') + event.text }
        if (event.type === 'done') next = {
          ...current, running: false, notice: event.text, mode: event.mode, warning: event.warning,
          unsaved: event.session ? '' : current.content,
        }
        return { ...previous, [event.sessionId]: next }
      })
    })
    backend.GetState().then(value => {
      if (!mounted) return
      setState(value)
      setActive(value.sessions?.[0]?.id ?? '')
    }).catch(failure => { if (mounted) setNotice(String(failure)) })
    return () => { mounted = false; stop() }
  }, [])

  async function create() {
    const item = await backend.CreateConversation()
    updateSession(item)
    setActive(item.id)
    return item.id
  }

  async function send(id, question) {
    const requestID = globalThis.crypto.randomUUID()
    requests.current.set(id, requestID)
    setStreams(previous => ({ ...previous, [id]: { running: true, content: '' } }))
    try {
      await backend.StartChat(id, requestID, question)
    } catch (failure) {
      if (requests.current.get(id) === requestID) {
        requests.current.delete(id)
        setStreams(previous => ({ ...previous, [id]: { running: false, notice: String(failure) } }))
      }
      throw failure
    }
  }

  async function remove(id) {
    await backend.DeleteConversation(id)
    const next = state.sessions.filter(item => item.id !== id)
    setState(previous => ({ ...previous, sessions: previous.sessions.filter(item => item.id !== id) }))
    setStreams(previous => {
      const copy = { ...previous }
      delete copy[id]
      return copy
    })
    setActive(current => current === id ? (next[0]?.id ?? '') : current)
  }

  return {
    state, setState, active, setActive, streams, notice, setNotice, create, remove, send,
  }
}

function App() {
  const chat = useChat()
  const { state, active } = chat
  const current = state?.sessions.find(item => item.id === active)
  const stream = chat.streams[active]
  const [drafts, setDrafts] = useState({})
  const [settings, setSettings] = useState(false)
  const [sidebar, setSidebar] = useState(false)
  const [deleteID, setDeleteID] = useState('')
  const [atBottom, setAtBottom] = useState(true)
  const [creating, setCreating] = useState(false)
  const createLock = useRef(false)
  const sendLock = useRef(false)
  const timeline = useRef()
  const field = useRef()
  const draft = drafts[active] ?? ''

  function updateDraft(value, id = active) {
    setDrafts(previous => ({ ...previous, [id]: value }))
  }

  useEffect(() => {
    setAtBottom(true)
    if (timeline.current) timeline.current.scrollTop = timeline.current.scrollHeight
  }, [active])

  useEffect(() => {
    if (atBottom && timeline.current) timeline.current.scrollTop = timeline.current.scrollHeight
  }, [current, stream, atBottom])

  async function create() {
    if (createLock.current) return
    createLock.current = true
    setCreating(true)
    try {
      await chat.create()
      setSidebar(false)
      field.current?.focus()
    } catch (error) {
      chat.setNotice(String(error))
    } finally {
      createLock.current = false
      setCreating(false)
    }
  }

  async function send(event) {
    event?.preventDefault()
    const question = draft.trim()
    if (!question || stream?.running || createLock.current || sendLock.current || !state) return
    if (!state.configured) {
      setSettings(true)
      return
    }
    sendLock.current = true
    let id = active
    try {
      id ||= await chat.create()
      updateDraft('', active)
      await chat.send(id, question)
    } catch (failure) {
      updateDraft(question, id)
      if (!id) chat.setNotice(String(failure))
    } finally {
      sendLock.current = false
    }
  }

  async function remove() {
    try {
      await chat.remove(deleteID)
      setDeleteID('')
    } catch (error) {
      chat.setNotice(String(error))
    }
  }

  return (
    <div className="app-shell">
      {sidebar && <button className="sidebar-scrim" onClick={() => setSidebar(false)} aria-label="关闭对话列表" />}
      <aside className={`sidebar ${sidebar ? 'sidebar-open' : ''}`}>
        <div className="brand">
          <div className="brand-mark"><RadioTower size={23} strokeWidth={1.7} /></div>
          <div><strong>明日方舟</strong><span>攻略助手</span></div>
        </div>
        <button className="new-chat" onClick={create} disabled={!state || creating}><Plus size={20} />新建对话<span> <ArrowRight size={15} /></span></button>
        <div className="history-label">历史对话</div>
        <div className="history">
          {state?.sessions.map(item => (
            <div className={`history-item ${active === item.id ? 'active' : ''}`} key={item.id}>
              <button className="history-select" onClick={() => { chat.setActive(item.id); setSidebar(false) }}
                title={item.title} aria-current={active === item.id ? 'page' : undefined}>
                <MessageSquare size={15} /><span>{item.title}</span>{chat.streams[item.id]?.running && <span className="pulse-dot" />}
              </button>
              {deleteID === item.id ? (
                <div className="delete-controls"><button className="icon-button danger" aria-label="确认删除" onClick={remove}><Check size={14} /></button>
                  <button className="icon-button" aria-label="取消删除" onClick={() => setDeleteID('')}><X size={14} /></button></div>
              ) : (
                <button className="icon-button delete-button" aria-label={`删除对话 ${item.title}`} disabled={chat.streams[item.id]?.running}
                  onClick={() => setDeleteID(item.id)}><Trash2 size={14} /></button>
              )}
            </div>
          ))}
          {state?.sessions.length === 0 && <div className="history-empty">暂无历史对话</div>}
        </div>
        <div className="sidebar-bottom">
          <button className="settings-trigger" disabled={!state} onClick={() => setSettings(true)}><Settings2 size={17} />服务设置<ChevronRight size={15} /></button>
          <div className="local-status"><Shield size={14} />对话保存在此设备</div>
        </div>
      </aside>
      <main className="workspace">
        <header className="topbar">
          <div className="breadcrumbs">
            <button className="icon-button menu-toggle" onClick={() => setSidebar(!sidebar)} aria-label="打开对话列表"><Menu size={20} /></button>
            <MessageSquare className="breadcrumb-icon" size={16} /><span>问答工作台</span>
            {current && <><ChevronRight size={14} /><strong>{current.title}</strong></>}
          </div>
          {state && <button className="connection" onClick={() => setSettings(true)}><i className={state.configured ? 'ready' : ''} />
            {state.configured ? '模型已配置' : '配置模型'}<ExternalLink size={12} /></button>}
        </header>
        <div className="timeline" ref={timeline} onScroll={event => {
          const node = event.currentTarget
          setAtBottom(node.scrollHeight - node.scrollTop - node.clientHeight < 85)
        }}>
          <div className="content">
            {chat.notice && <div className="error" role="alert">{chat.notice}<button className="icon-button" aria-label="关闭通知" onClick={() => chat.setNotice('')}><X size={16} /></button></div>}
            {!current?.messages?.length && !stream?.running ? (
              <Welcome onPrompt={prompt => { updateDraft(prompt); field.current?.focus() }} />
            ) : <>
              <div className="messages" aria-label="对话消息">
                {current?.messages?.map((item, index) => <Message key={index} {...item} />)}
                {(stream?.running || stream?.unsaved) && <Message role="assistant" content={stream.content ?? ''} sources={stream.sources} working={stream.running} />}
              </div>
              {stream?.warning && <p className="stream-warning" role="status">{stream.warning}</p>}
              {stream?.notice && <p className="stream-warning" role="status">{stream.notice}</p>}
            </>}
          </div>
        </div>
        {!atBottom && <button className="to-bottom secondary-button" onClick={() => setAtBottom(true)}><ArrowDown size={15} />回到最新回复</button>}
        <div className="composer-area">
          <div className="composer-limit">
            <form className="composer" onSubmit={send}>
              <textarea ref={field} aria-label="输入攻略问题" placeholder={stream?.running ? '回复生成中…' : '输入你的问题，例如：山值得专精哪个技能？'}
                rows={2} disabled={creating} maxLength={4000} value={draft} onChange={event => updateDraft(event.target.value)}
                onKeyDown={event => {
                  if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing && event.keyCode !== 229) {
                    event.preventDefault()
                    void send()
                  }
                }} />
              <div className="composer-controls">
                <span><BookOpen size={15} />内置知识库</span>
                {stream?.running ? <button className="send-button" aria-label="停止生成" type="button" onClick={() => backend.CancelChat(active).catch(failure => chat.setNotice(String(failure)))}><Square size={16} fill="currentColor" /></button>
                  : <button className="send-button" aria-label="发送问题" disabled={!draft.trim() || !state || creating}><ArrowUp size={22} /></button>}
              </div>
            </form>
            <div className="composer-caption"><span><Database size={13} />{state?.articles ?? '—'} 个内置条目</span><span><kbd>Enter</kbd> 发送 <b>·</b> <kbd>Shift + Enter</kbd> 换行</span></div>
          </div>
        </div>
      </main>
      {settings && <Settings config={state.config} onClose={() => setSettings(false)} onSaved={config => {
        chat.setState(previous => ({ ...previous, config, configured: true }))
        setSettings(false)
      }} />}
    </div>
  )
}

function Welcome({ onPrompt }) {
  return (
    <div className="welcome">
      <section className="hero">
        <div className="hero-copy">
          <span className="hero-label"><RadioTower size={16} />明日方舟攻略助手</span>
          <h1>今天想查什么，<br />博士？</h1>
          <p>从干员养成到关卡机制，随时查阅游戏资料。</p>
        </div>
      </section>
      <section className="topics">
        <h2>从这些问题开始</h2>
        <div className="topic-grid">
          {examples.map(({ title, hint, icon: Icon }) => (
            <button className="topic" key={title} onClick={() => onPrompt(hint)}>
              <span className="topic-icon"><Icon size={18} strokeWidth={1.8} /></span>
              <span className="topic-copy"><strong>{title}</strong><span>{hint}</span></span>
              <ArrowRight className="topic-arrow" size={17} />
            </button>
          ))}
        </div>
      </section>
    </div>
  )
}

const markdownComponents = {
  a: ({ node: _node, ...props }) => <a {...props} onClick={openReference} />,
}

function Message({ role, content, sources, status, working }) {
  const user = role === 'user'
  return (
    <article className={`message ${user ? 'user' : 'assistant'}`}>
      <div className="message-avatar">{user ? <UserRound size={17} /> : <Bot size={18} />}</div>
      <div className="message-content">
        <div className="message-name">{user ? '我' : '攻略助手'}{working && <span className="pulse-dot" />}</div>
        {user ? <div className="user-text">{content}</div> : (
          <div className="markdown">
            {content ? <Markdown remarkPlugins={[remarkGfm]} components={markdownComponents} disallowedElements={['img']} skipHtml>{content}</Markdown>
              : <span className="working-text">正在查阅资料…</span>}
          </div>
        )}
        {status && <div className="reply-status">{status === 'cancelled' ? '已停止生成' : '回复未完成'}</div>}
        {sources?.length > 0 && <div className="sources">
          <div className="source-label"><BookOpen size={14} />参考资料</div>
          {sources.map((source, index) => <a href={source.url} onClick={openReference} key={source.url}><span>{index + 1}</span>{source.title}<ExternalLink size={12} /></a>)}
        </div>}
      </div>
    </article>
  )
}

createRoot(document.getElementById('root')).render(<App />)
