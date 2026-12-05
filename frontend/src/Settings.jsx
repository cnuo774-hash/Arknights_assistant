import React, { useEffect, useRef, useState } from 'react'
import { Bot, Database, ScanLine, X } from 'lucide-react'
import { backend } from './bridge'

const options = {
  chat: [['auto','自动识别'],['openai','OpenAI / 兼容服务'],['dashscope','阿里云百炼'],['deepseek','DeepSeek'],['siliconflow','硅基流动'],['openrouter','OpenRouter'],['groq','Groq'],['anthropic','Anthropic'],['gemini','Google Gemini'],['ollama','Ollama']],
  embedding: [['disabled','关闭 · 使用关键词检索'],['auto','自动识别'],['openai','OpenAI / 兼容服务'],['dashscope','阿里云百炼'],['siliconflow','硅基流动'],['openrouter','OpenRouter'],['gemini','Google Gemini'],['ollama','Ollama']],
  vector: [['local','本地内存'],['auto','自动识别'],['qdrant','Qdrant'],['pinecone','Pinecone'],['chroma','Chroma']],
}
const tabs = [['chat', '对话模型', Bot], ['embedding', '嵌入模型', ScanLine], ['vector', '向量库', Database]]
const descriptions = {
  chat: '对话模型负责生成流式回复。使用自定义网关时可手动选择其兼容协议。',
  embedding: '配置嵌入模型后，工作台会把语义召回与关键词检索一起使用。',
  vector: '本地向量索引随应用运行。远程向量库使用为内置知识库单独创建的集合或命名空间。',
}

export default function Settings({ config, onClose, onSaved }) {
  const [form, setForm] = useState(config)
  const [tab, setTab] = useState('chat')
  const [status, setStatus] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const dialog = useRef()
  const endpoint = form[tab]
  const disabled = ['disabled', 'local'].includes(endpoint.provider)

  useEffect(() => { dialog.current.showModal() }, [])

  function change(key, value) {
    setStatus('')
    setError('')
    setForm(previous => ({
      ...previous,
      [tab]: {
        ...previous[tab],
        ...(['url', 'provider'].includes(key) && previous[tab].apiKey === '••••••••'
          ? { apiKey: '' } : {}),
        ...(key === 'provider' ? { url: '', model: '' } : {}),
        [key]: value,
      },
    }))
  }

  async function detect() {
    setStatus('')
    setError('')
    try {
      const result = await backend.DetectProvider(tab, { ...endpoint, provider: 'auto' })
      const label = options[tab].find(([kind]) => kind === result.provider)?.[1] ?? result.provider
      setStatus(`识别结果 · ${label}${result.url ? '  ·  ' + result.url : ''}`)
    } catch (failure) {
      setError(String(failure))
    }
  }

  async function save(event) {
    event.preventDefault()
    setError('')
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
    <dialog ref={dialog} className="settings" onCancel={event => { event.preventDefault(); onClose() }}>
      <form onSubmit={save}>
        <div className="settings-heading">
          <div><h2>服务设置</h2><p>管理模型与检索服务的连接。</p></div>
          <button type="button" className="icon-button" aria-label="关闭设置" onClick={onClose}><X size={19} /></button>
        </div>
        <nav className="settings-tabs" aria-label="设置类别">
          {tabs.map(([key, label, Icon]) => (
            <button type="button" className={tab === key ? 'selected' : ''} key={key} aria-pressed={tab === key}
              onClick={() => { setTab(key); setStatus(''); setError('') }}><Icon size={16} />{label}</button>
          ))}
        </nav>
        <div className="setting-fields">
          <p>{descriptions[tab]}</p>
          <label>供应商<select value={endpoint.provider} onChange={event => change('provider', event.target.value)}>
            {options[tab].map(([key, label]) => <option key={key} value={key}>{label}</option>)}
          </select></label>
          {!disabled && <>
            <label>API 地址<div className="detect-row">
              <input type="url" placeholder="留空使用供应商默认地址" value={endpoint.url} onChange={event => change('url', event.target.value)} />
              <button className="secondary-button" type="button" onClick={detect} disabled={!endpoint.url.trim()}>识别地址</button>
            </div></label>
            {tab !== 'vector' && <label>模型名称<input value={endpoint.model} onChange={event => change('model', event.target.value)} placeholder={tab === 'chat' ? '例如 qwen3-max' : '例如 text-embedding-v4'} /></label>}
            {tab === 'vector' && endpoint.provider === 'qdrant' && <label>集合名前缀<input value={endpoint.model} onChange={event => change('model', event.target.value)} placeholder="arkrag" /></label>}
            <label>API 密钥<input type="password" autoComplete="off" value={endpoint.apiKey} onChange={event => change('apiKey', event.target.value)} placeholder="本地服务可留空" /></label>
          </>}
          {status && <div className="setting-status" role="status">{status}</div>}
          {error && <div className="error" role="alert">{error}</div>}
        </div>
        <div className="settings-footer">
          <button className="secondary-button" type="button" onClick={onClose}>取消</button>
          <button className="primary-button" disabled={busy}>{busy ? '正在保存…' : '保存设置'}</button>
        </div>
      </form>
    </dialog>
  )
}
