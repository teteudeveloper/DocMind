import { useCallback, useEffect, useState } from 'react'
import type { Api } from '../../shared/api/client'
import { friendlyError } from '../../shared/lib/errors'
import type { KnowledgeBase } from '../../shared/api/types'

export const KB_CHANGED = 'docmind:kb-changed'
export const notifyKbChanged = () => window.dispatchEvent(new Event(KB_CHANGED))

export function useKnowledgeBases(api: Api, enabled: boolean) {
  const [kbs, setKbs] = useState<KnowledgeBase[]>([])
  const [loaded, setLoaded] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const reload = useCallback(async () => {
    if (!enabled) {
      setKbs([])
      setLoaded(false)
      return
    }
    try {
      setKbs(await api.listKbs())
      setError(null)
    } catch (e) {
      setError(friendlyError(e))
    } finally {
      setLoaded(true)
    }
  }, [api, enabled])

  useEffect(() => {
    setLoaded(false)
    reload()
    window.addEventListener(KB_CHANGED, reload)
    return () => window.removeEventListener(KB_CHANGED, reload)
  }, [reload])

  return { kbs, loaded, error, reload }
}
