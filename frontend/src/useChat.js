import { useEffect, useRef, useState } from 'react'
import { backend, subscribe } from './bridge'

export function useChat() {
  const [state, setState] = useState(null)
  const [active, setActive] = useState('')
  const [streams, setStreams] = useState({})
  const [notice, setNotice] = useState('')
  const [creating, setCreating] = useState(false)
  const [drafts, setDrafts] = useState({})
  const requests = useRef(new Map())
  const creatingSession = useRef(false)

  function updateSession(item) {
    setState(previous => ({
      ...previous,
      sessions: [item, ...previous.sessions.filter(session => session.id !== item.id)],
    }))
  }

  function updateStream(id, changes) {
    setStreams(previous => ({ ...previous, [id]: { ...previous[id], ...changes } }))
  }

  useEffect(() => {
    let mounted = true
    const jobs = requests.current
    const stop = subscribe('chat:stream', event => {
      const id = event.sessionId
      const job = jobs.get(id)
      if (!job || job.requestID !== event.requestId) return

      if (event.session) updateSession(event.session)
      switch (event.type) {
        case 'sources':
          updateStream(id, {
            sources: event.sources, mode: event.mode, warning: event.warning, inputTokens: event.inputTokens,
          })
          break
        case 'delta':
          // Render at most once per frame even when a provider emits many tiny deltas.
          job.content += event.text
          if (!job.frame) {
            job.frame = requestAnimationFrame(() => {
              job.frame = null
              updateStream(id, { content: job.content })
            })
          }
          break
        case 'done':
          cancelAnimationFrame(job.frame)
          jobs.delete(id)
          updateStream(id, {
            running: false,
            content: event.session ? '' : job.content,
            notice: event.text,
            warning: event.warning,
            inputTokens: event.inputTokens,
          })
          break
      }
    })
    backend.GetState().then(value => {
      if (!mounted) return
      const sessions = value.sessions ?? []
      setState({ ...value, sessions })
      setActive(sessions[0]?.id ?? '')
    }).catch(failure => { if (mounted) setNotice(String(failure)) })
    return () => {
      mounted = false
      stop()
      for (const job of jobs.values()) cancelAnimationFrame(job.frame)
      jobs.clear()
    }
  }, [])

  async function create() {
    if (creatingSession.current) return
    creatingSession.current = true
    setCreating(true)
    try {
      const item = await backend.CreateConversation()
      updateSession(item)
      setActive(item.id)
      return item.id
    } catch (error) {
      setNotice(String(error))
    } finally {
      creatingSession.current = false
      setCreating(false)
    }
  }

  function updateDraft(value) {
    setDrafts(previous => ({ ...previous, [active]: value }))
  }

  const draft = drafts[active] ?? ''
  async function send() {
    const question = draft.trim()
    if (!question || creatingSession.current || requests.current.has(active)) return
    const id = active || await create()
    if (!id) return

    const requestID = crypto.randomUUID()
    requests.current.set(id, { requestID, content: '' })
    setStreams(previous => ({ ...previous, [id]: { running: true, content: '' } }))
    updateDraft('')
    try {
      await backend.StartChat(id, requestID, question)
    } catch (error) {
      if (requests.current.get(id)?.requestID !== requestID) return
      requests.current.delete(id)
      updateStream(id, { running: false, notice: String(error) })
      setDrafts(previous => ({ ...previous, [id]: previous[id] || question }))
    }
  }

  async function cancel() {
    try {
      await backend.CancelChat(active)
    } catch (error) {
      updateStream(active, { notice: String(error) })
    }
  }

  async function remove(id) {
    try {
      await backend.DeleteConversation(id)
      const next = state.sessions.find(item => item.id !== id)
      setState(previous => ({ ...previous, sessions: previous.sessions.filter(item => item.id !== id) }))
      setStreams(previous => omit(previous, id))
      setDrafts(previous => omit(previous, id))
      setActive(current => current === id ? (next?.id ?? '') : current)
    } catch (error) {
      setNotice(String(error))
    }
  }

  function saveConfig(config) {
    setState(previous => ({ ...previous, config, configured: true }))
  }

  return {
    state, active, setActive, streams, notice, setNotice, create, creating, remove,
    send, cancel, draft, updateDraft, saveConfig,
  }
}

function omit(record, id) {
  const copy = { ...record }
  delete copy[id]
  return copy
}
