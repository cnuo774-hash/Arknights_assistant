import { useCallback, useEffect, useRef, useState } from 'react'
import { backend, subscribe } from './bridge'

export function useKnowledge() {
  const [status, setStatus] = useState(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const sequence = useRef(0)
  const pending = useRef(false)

  const readStatus = useCallback(async () => {
    if (pending.current) return
    const request = ++sequence.current
    try {
      const result = await backend.GetKnowledgeStatus()
      if (request === sequence.current) {
        setStatus(result)
        setError('')
      }
    } catch (failure) {
      if (request === sequence.current) setError(String(failure))
    }
  }, [])

  useEffect(() => {
    const stop = subscribe('knowledge:status', result => {
      sequence.current++
      setStatus(result)
      setError('')
    })
    void readStatus()
    return () => {
      sequence.current++
      stop()
    }
  }, [readStatus])

  useEffect(() => {
    if (!status?.checking) return
    const timer = setInterval(readStatus, 2500)
    return () => clearInterval(timer)
  }, [status?.checking, readStatus])

  async function run(action) {
    if (pending.current) return
    pending.current = true
    setBusy(true)
    setError('')
    const request = ++sequence.current
    try {
      const result = await action()
      if (request === sequence.current) setStatus(result)
    } catch (failure) {
      setError(String(failure))
    } finally {
      pending.current = false
      setBusy(false)
    }
  }

  return {
    status, readStatus, busy, error,
    check: () => run(() => backend.CheckKnowledgeUpdate()),
    toggle: () => run(() => backend.SetKnowledgeAutoUpdate(!status.auto)),
  }
}
