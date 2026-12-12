import React, { useEffect, useRef, useState } from 'react'
import { BookOpen, Bot, Database, ScanLine, X } from 'lucide-react'
import { backend } from './bridge'
import KnowledgePanel from './KnowledgePanel'
import './settings.css'

const options = {
  chat: [
    ['auto', '自动识别'], ['openai', 'OpenAI / 兼容服务'], ['dashscope', '阿里云百炼'],
    ['deepseek', 'DeepSeek'], ['siliconflow', '硅基流动'], ['openrouter', 'OpenRouter'],
    ['groq', 'Groq'], ['anthropic', 'Anthropic'], ['gemini', 'Google Gemini'], ['ollama', 'Ollama'],
  ],
  embedding: [
    ['disabled', '关闭 · 使用关键词检索'], ['auto', '自动识别'], ['openai', 'OpenAI / 兼容服务'],
    ['dashscope', '阿里云百炼'], ['siliconflow', '硅基流动'], ['openrouter', 'OpenRouter'],
    ['gemini', 'Google Gemini'], ['ollama', 'Ollama'],
  ],
  vector: [
    ['local', '本地内存'], ['auto', '自动识别'], ['qdrant', 'Qdrant'],
    ['pinecone', 'Pinecone'], ['chroma', 'Chroma'],
  ],
}
const tabs = [
  ['chat', '对话模型', Bot], ['embedding', '嵌入模型', ScanLine],
  ['vector', '向量库', Database], ['knowledge', '知识库', BookOpen],
]
const descriptions = {
  chat: '填写模型名称和服务凭据。使用自定义网关时可手动选择兼容协议。',
  embedding: '启用后将结合语义与关键词检索。生成资料向量和查询向量会消耗嵌入服务额度。',
  vector: '本地检索无需额外服务。远程向量库需要先配置嵌入模型。',
}

export default function Settings({ config, initialTab, knowledge, onClose, onSaved }) {
  const [form, setForm] = useState(config)
  const [tab, setTab] = useState(initialTab)
  const [status, setStatus] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const dialog = useRef()
  const detection = useRef(0)
  const endpoint = form[tab]
  const disabled = ['disabled', 'local'].includes(endpoint?.provider)

  useEffect(() => { dialog.current.showModal() }, [])

  function resetFeedback() {
    detection.current++
    setStatus('')
    setError('')
  }

  function change(key, value) {
    resetFeedback()
    const next = { ...endpoint, [key]: value }
    if (key === 'provider') {
      next.url = ''
      next.model = ''
      next.apiKey = ''
    }
    if (key === 'url' && endpoint.apiKey === '••••••••') {
      next.apiKey = ''
      setStatus('地址已变更，请重新填写此服务的密钥。')
    }
    setForm({ ...form, [tab]: next })
  }

  async function detect() {
    resetFeedback()
    const request = detection.current
    try {
      const result = await backend.DetectProvider(tab, { ...endpoint, provider: 'auto', apiKey: '' })
      if (request !== detection.current) return
      const label = options[tab].find(([kind]) => kind === result.provider)?.[1] ?? result.provider
      setStatus(`识别结果 · ${label}${result.url ? '  ·  ' + result.url : ''}`)
    } catch (failure) {
      if (request === detection.current) setError(String(failure))
    }
  }

  async function save(event) {
    event.preventDefault()
    if (busy) return
    resetFeedback()
    setBusy(true)
    try {
      onSaved(await backend.SaveSettings(form))
    } catch (failure) {
      setError(String(failure))
    } finally {
      setBusy(false)
    }
  }

  return (
    <dialog ref={dialog} className="settings" aria-labelledby="settings-title"
      onCancel={event => { event.preventDefault(); if (!busy) onClose() }}>
      <div className="settings-heading">
        <h2 id="settings-title">服务设置</h2>
        <button type="button" className="icon-button" disabled={busy} aria-label="关闭设置" onClick={onClose}><X size={19} /></button>
      </div>
      <nav className="settings-tabs" aria-label="设置类别">
        {tabs.map(([key, label, Icon]) => (
          <button type="button" key={key} disabled={busy} aria-pressed={tab === key}
            onClick={() => { setTab(key); resetFeedback() }}><Icon size={16} />{label}</button>
        ))}
      </nav>
      {tab === 'knowledge' ? <KnowledgePanel knowledge={knowledge} /> : (
        <form onSubmit={save}>
          <fieldset className="setting-fields" disabled={busy}>
            <p>{descriptions[tab]}</p>
            <label>供应商
              <select value={endpoint.provider} onChange={event => change('provider', event.target.value)}>
                {options[tab].map(([key, label]) => <option key={key} value={key}>{label}</option>)}
              </select>
            </label>
            {!disabled && <>
              <div className="endpoint">
                <label htmlFor="api-url">API 地址</label>
                <div className="detect-row">
                  <input id="api-url" type="url" placeholder="留空使用供应商默认地址" value={endpoint.url} onChange={event => change('url', event.target.value)} />
                  <button className="secondary-button" type="button" onClick={detect} disabled={!endpoint.url.trim()}>识别地址</button>
                </div>
              </div>
              {tab !== 'vector' && (
                <label>模型名称
                  <input value={endpoint.model} onChange={event => change('model', event.target.value)}
                    placeholder={tab === 'chat' ? '例如 qwen3-max' : '例如 text-embedding-v4'} />
                </label>
              )}
              {tab === 'vector' && endpoint.provider === 'qdrant' && (
                <label>集合名前缀<input value={endpoint.model} onChange={event => change('model', event.target.value)} placeholder="arkrag" /></label>
              )}
              <label>API 密钥
                <input type="password" autoComplete="off" value={endpoint.apiKey} onChange={event => change('apiKey', event.target.value)} placeholder="本地服务可留空" />
              </label>
            </>}
            {status && <div className="setting-status" role="status">{status}</div>}
            {error && <div className="error" role="alert">{error}</div>}
          </fieldset>
          <div className="settings-footer">
            <button className="secondary-button" type="button" disabled={busy} onClick={onClose}>取消</button>
            <button className="primary-button" disabled={busy}>{busy ? '正在保存…' : '保存设置'}</button>
          </div>
        </form>
      )}
    </dialog>
  )
}
