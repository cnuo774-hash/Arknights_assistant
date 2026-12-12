import React, { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import {
  ArrowUp, ArrowUpRight, BookOpen, Bot, ChevronDown, CircleHelp, Layers3, Menu, RefreshCw,
  Square, Swords, Target, X,
} from 'lucide-react'
import { openReference } from './bridge'
import Conversation from './Conversation'
import Sidebar from './Sidebar'
import Settings from './Settings'
import { useChat } from './useChat'
import { useKnowledge } from './useKnowledge'
import './style.css'

const examples = [
  { title: '干员养成', hint: '山推荐专精哪个技能？', icon: Swords },
  { title: '关卡攻略', hint: 'LS-6 是刷什么材料的？', icon: Target },
  { title: '集成战略', hint: '集成战略里怎么分配希望？', icon: Layers3 },
  { title: '机制查询', hint: '公开招募出高级资深干员怎么办？', icon: CircleHelp },
]

function App() {
  const chat = useChat()
  const knowledge = useKnowledge()
  const { state, active } = chat
  const current = state?.sessions.find(item => item.id === active)
  const stream = chat.streams[active]
  const [settings, setSettings] = useState('')
  const [sidebar, setSidebar] = useState(false)
  const field = useRef()
  const welcome = !current?.messages?.length && !stream?.running
  const model = state?.config.chat.model

  useEffect(() => {
    if (!sidebar) return
    function close(event) {
      if (event.key === 'Escape') setSidebar(false)
    }
    window.addEventListener('keydown', close)
    return () => window.removeEventListener('keydown', close)
  }, [sidebar])

  useLayoutEffect(() => {
    const input = field.current
    input.style.height = 'auto'
    input.style.height = input.scrollHeight + 'px'
  }, [chat.draft, welcome])

  function openSettings(tab) {
    setSidebar(false)
    setSettings(tab)
  }

  function send(event) {
    event.preventDefault()
    if (!state || !chat.draft.trim() || stream?.running || chat.creating) return
    if (!state.configured) openSettings('chat')
    else void chat.send()
  }

  return (
    <div className="app-shell">
      <Sidebar chat={chat} open={sidebar} onClose={() => setSidebar(false)}
        onSettings={() => openSettings('chat')}
        onCreate={async () => {
          setSidebar(false)
          await chat.create()
          field.current?.focus()
        }} />
      <main className="workspace">
        <header className="topbar">
          <div className="breadcrumbs">
            <button className="icon-button menu-toggle" onClick={() => setSidebar(true)} aria-label="打开对话列表"><Menu size={20} /></button>
            <strong>{current?.title || '新对话'}</strong>
          </div>
          {state && (
            <button className={`connection ${state.configured ? 'configured' : ''}`}
              aria-label={state.configured ? '模型已配置' : '配置模型'} title={model || '配置模型'} onClick={() => openSettings('chat')}>
              <Bot size={16} /><span>{state.configured ? model : '配置模型'}</span><ChevronDown size={14} />
            </button>
          )}
        </header>
        <div className={welcome ? 'start-page' : 'chat-page'}>
          {welcome ? (
            <section className="hero layout-width">
              <h1><span>博士，</span><br />今天想查什么？</h1>
              <a className="art-credit" href="https://web.hycdn.cn/arknights/official/pic/20210401/16b3be48c6a81b88d7ba85f9129d4244.png"
                title="明日方舟官方画廊 · 苏醒" aria-label="查看明日方舟官方原画《苏醒》" onClick={openReference}>
                © ARKNIGHTS <ArrowUpRight size={12} />
              </a>
            </section>
          ) : <Conversation key={active} item={current} stream={stream} />}
          <section className="composer-area layout-width">
            {chat.notice && (
              <div className="error" role="alert">
                {chat.notice}
                {state && <button className="icon-button" aria-label="关闭通知" onClick={() => chat.setNotice('')}><X size={16} /></button>}
              </div>
            )}
            {stream?.notice && <p className="warning" role="status">{stream.notice}</p>}
            <form className="composer" onSubmit={send}>
              <textarea ref={field} aria-label="输入攻略问题" placeholder={stream?.running ? '可以先写下一个问题…' : '询问干员、关卡或游戏机制…'}
                rows={1} disabled={!state || chat.creating} maxLength={4000} value={chat.draft}
                onChange={event => chat.updateDraft(event.target.value)}
                onKeyDown={event => {
                  if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing && event.keyCode !== 229) send(event)
                }} />
              <div className="composer-controls">
                <button className="knowledge-link" type="button" disabled={!state} onClick={() => openSettings('knowledge')}>
                  {knowledge.status?.checking ? <RefreshCw className="spin" size={15} /> : <BookOpen size={15} />}
                  知识库<span>{knowledge.status?.articles ?? state?.articles ?? '—'} 条</span>
                </button>
                <span className="key-hint">{chat.draft.length > 3600 ? `${chat.draft.length} / 4000` : 'Shift + Enter 换行'}</span>
                {stream?.running
                  ? <button className="send-button stop" aria-label="停止生成" title="停止生成" type="button" onClick={chat.cancel}><Square size={15} fill="currentColor" /></button>
                  : <button className="send-button" aria-label="发送问题" title="发送问题 (Enter)" disabled={!chat.draft.trim() || !state || chat.creating}><ArrowUp size={22} /></button>}
              </div>
            </form>
          </section>
          {welcome && (
            <section className="topics layout-width">
              <h2>常见问题</h2>
              <div className="topic-grid">
                {examples.map(({ title, hint, icon: Icon }) => (
                  <button className="topic" key={title} disabled={!state || chat.creating} onClick={() => {
                    chat.updateDraft(hint)
                    field.current?.focus()
                  }}>
                    <span className="topic-label"><Icon size={16} strokeWidth={1.8} />{title}</span>
                    <span className="topic-question">{hint}<ArrowUpRight size={15} /></span>
                  </button>
                ))}
              </div>
            </section>
          )}
        </div>
      </main>
      {settings && (
        <Settings config={state.config} initialTab={settings} knowledge={knowledge} onClose={() => setSettings('')}
          onSaved={config => { chat.saveConfig(config); setSettings('') }} />
      )}
    </div>
  )
}

createRoot(document.getElementById('root')).render(<App />)
