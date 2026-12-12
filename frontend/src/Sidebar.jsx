import React, { useMemo, useState } from 'react'
import { Check, ChevronRight, MessageSquare, Plus, RadioTower, Search, Settings2, Trash2, X } from 'lucide-react'

function groupSessions(sessions, query) {
  const needle = query.trim().toLocaleLowerCase()
  const today = new Date()
  today.setHours(0, 0, 0, 0)
  const yesterday = new Date(today)
  yesterday.setDate(yesterday.getDate() - 1)
  const groups = { 今天: [], 昨天: [], 更早: [] }

  for (const item of sessions) {
    if (needle && !item.title.toLocaleLowerCase().includes(needle) &&
        !item.messages?.some(message => message.content.toLocaleLowerCase().includes(needle))) continue
    const date = new Date(item.updatedAt)
    const group = date >= today ? '今天' : date >= yesterday ? '昨天' : '更早'
    groups[group].push(item)
  }
  return Object.entries(groups).filter(([, items]) => items.length > 0)
}

export default function Sidebar({ chat, open, onClose, onSettings, onCreate }) {
  const [query, setQuery] = useState('')
  const [deleteID, setDeleteID] = useState('')
  const [deleting, setDeleting] = useState(false)
  const sessions = chat.state?.sessions
  const groups = useMemo(() => groupSessions(sessions ?? [], query), [sessions, query])

  async function remove() {
    setDeleting(true)
    await chat.remove(deleteID)
    setDeleteID('')
    setDeleting(false)
  }

  function select(id) {
    setDeleteID('')
    chat.setActive(id)
    onClose()
  }

  return (
    <>
      {open && <button className="sidebar-scrim" onClick={onClose} aria-label="关闭对话列表" />}
      <aside className={`sidebar ${open ? 'sidebar-open' : ''}`} aria-label="对话列表">
        <div className="brand">
          <div className="brand-mark"><RadioTower size={23} strokeWidth={1.7} /></div>
          <div><strong>明日方舟</strong><span>攻略助手</span></div>
          <button className="icon-button menu-toggle" aria-label="收起对话列表" onClick={onClose}><X size={17} /></button>
        </div>
        <button className="new-chat" onClick={() => { setQuery(''); setDeleteID(''); onCreate() }}
          disabled={!chat.state || chat.creating || deleting}>
          <Plus size={18} />新建对话
        </button>
        {sessions?.length > 0 && (
          <div className="search-box">
            <Search size={15} />
            <input aria-label="搜索对话" placeholder="搜索对话" value={query} onChange={event => setQuery(event.target.value)} />
            {query && <button className="icon-button" aria-label="清除搜索" onClick={() => setQuery('')}><X size={14} /></button>}
          </div>
        )}
        <nav className="history" aria-label="历史对话">
          {groups.map(([label, items]) => (
            <section key={label}>
              <h2>{label}</h2>
              {items.map(item => (
                <div className={`history-item ${chat.active === item.id ? 'active' : ''}`} key={item.id}>
                  {deleteID === item.id ? (
                    <div className="delete-controls">
                      <span>删除此对话？</span>
                      <button className="icon-button danger" aria-label="确认删除" disabled={deleting} onClick={remove}><Check size={16} /></button>
                      <button className="icon-button" aria-label="取消删除" disabled={deleting} onClick={() => setDeleteID('')}><X size={16} /></button>
                    </div>
                  ) : (
                    <>
                      <button className="history-select" onClick={() => select(item.id)} disabled={chat.creating}
                        title={item.title} aria-current={chat.active === item.id ? 'page' : undefined}>
                        <MessageSquare size={15} /><span>{item.title}</span>
                      </button>
                      {chat.streams[item.id]?.running
                        ? <span className="pulse-dot" aria-label="正在生成" />
                        : <button className="icon-button delete-button" aria-label={`删除对话 ${item.title}`}
                            disabled={deleting} onClick={() => setDeleteID(item.id)}><Trash2 size={14} /></button>}
                    </>
                  )}
                </div>
              ))}
            </section>
          ))}
          {sessions && !groups.length && (
            <div className="history-empty">
              {query ? <Search size={18} /> : <MessageSquare size={18} />}
              {query ? '没有匹配的对话' : '暂无历史对话'}
            </div>
          )}
        </nav>
        <button className="settings-trigger" disabled={!chat.state} onClick={onSettings}>
          <Settings2 size={18} />服务设置<ChevronRight size={15} />
        </button>
      </aside>
    </>
  )
}
