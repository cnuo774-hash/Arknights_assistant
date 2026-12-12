import React, { useEffect } from 'react'
import { BookOpen, ExternalLink, RefreshCw } from 'lucide-react'
import { openReference } from './bridge'

function timeLabel(value, fallback) {
  if (!value || value.startsWith('0001-')) return fallback
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return fallback
  return date.toLocaleString('zh-CN', { dateStyle: 'medium', timeStyle: 'short' })
}

export default function KnowledgePanel({ knowledge }) {
  const { status, readStatus, check, toggle, busy, error } = knowledge
  useEffect(() => { void readStatus() }, [readStatus])

  const checking = status?.checking
  const revision = /^[0-9a-f]{40}$/.test(status?.revision) ? status.revision : null
  return (
    <div className="knowledge-panel">
      {status && (
        <>
          <div className="knowledge-summary">
            <div><BookOpen size={18} />内置知识库</div>
            <strong>{status.articles.toLocaleString('zh-CN')} 条</strong>
          </div>
          <dl>
            <dt>当前版本</dt>
            <dd>{revision
              ? <a href={`https://github.com/Kengxxiao/ArknightsGameData/commit/${revision}`} title="查看国服数据源" onClick={openReference}>
                  {revision.slice(0, 12)} <ExternalLink size={12} />
                </a> : '随应用安装'}</dd>
            <dt>最近更新</dt><dd>{timeLabel(status.updatedAt, '随应用安装')}</dd>
            <dt>最近检查</dt><dd aria-live="polite">{checking ? '检查中…' : timeLabel(status.checkedAt, '尚未检查')}</dd>
          </dl>
          <div className="auto-update">
            <div><strong>自动更新</strong><p>运行期间每天检查一次国服干员资料。手写攻略随应用更新。</p></div>
            <button type="button" aria-label="自动更新" role="switch" aria-checked={status.auto} disabled={busy} onClick={toggle} />
          </div>
        </>
      )}
      {!status && !error && <p role="status">正在获取知识库状态…</p>}
      {(error || status?.error) && <div className="error" role="alert">{error || status.error}</div>}
      <div className="refresh-actions">
        {!checking && status?.checkedAt && !error && !status.error &&
          <span role="status">{status.updatedAt === status.checkedAt ? '资料已更新' : '已是最新版本'}</span>}
        {error && <button type="button" className="secondary-button" disabled={busy} onClick={readStatus}>刷新状态</button>}
        <button type="button" className="primary-button" disabled={busy || checking || !status} onClick={check}>
          <RefreshCw size={15} className={checking ? 'spin' : ''} />{checking ? '正在检查…' : '立即检查'}
        </button>
      </div>
    </div>
  )
}
