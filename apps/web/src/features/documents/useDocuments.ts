import { useCallback, useEffect } from 'react'
import type { Api } from '../../shared/api/client'
import type { DocumentOut, LocalDoc } from '../../shared/api/types'
import { friendlyError } from '../../shared/lib/errors'
import { useStored } from '../../shared/hooks/useStored'
import { useToast } from '../../shared/ui/Toast'
import { notifyKbChanged } from '../knowledge-bases/useKnowledgeBases'
import { isFinal, jobError, mergeServer } from './documentModel'

const PAGE_SIZE = 100
const MAX_DOCUMENTS = 5000

/**
 * Lista de documentos de uma pasta: carrega do servidor, guarda neste navegador o que só ele sabe
 * e acompanha os envios até ficarem prontos.
 */
export function useDocuments(api: Api, slug: string) {
  const toast = useToast()
  const [docs, setDocs] = useStored<LocalDoc[]>(`docmind.docs.${slug}`, [])

  const update = useCallback(
    (id: string, patch: Partial<LocalDoc>) => setDocs((l) => l.map((d) => (d.id === id ? { ...d, ...patch } : d))),
    [setDocs],
  )
  const add = useCallback((entry: LocalDoc) => setDocs((cur) => [entry, ...cur.filter((d) => d.id !== entry.id)]), [setDocs])
  const remove = useCallback((id: string) => setDocs((l) => l.filter((d) => d.id !== id)), [setDocs])

  // Busca a lista de documentos da pasta no servidor (todas as páginas).
  const sync = useCallback(async () => {
    try {
      const all: DocumentOut[] = []
      for (let offset = 0; offset < MAX_DOCUMENTS; offset += PAGE_SIZE) {
        const page = await api.listDocuments(slug, PAGE_SIZE, offset)
        all.push(...page)
        if (page.length < PAGE_SIZE) break
      }
      setDocs((cur) => mergeServer(cur, all))
    } catch (e) {
      toast('error', `Não foi possível carregar a lista de documentos. ${friendlyError(e)}`)
    }
  }, [api, slug, setDocs, toast])

  useEffect(() => {
    sync()
  }, [sync])

  // Documentos sendo lidos por envios de outro navegador: atualiza a lista de tempos em tempos.
  const processingElsewhere = docs.some((d) => !d.jobId && d.jobStatus === 'running')
  useEffect(() => {
    if (!processingElsewhere) return
    const timer = setInterval(sync, 3000)
    return () => clearInterval(timer)
  }, [processingElsewhere, sync])

  // Acompanha os jobs dos envios feitos aqui.
  const pending = docs.filter((d) => d.jobId && !isFinal(d.jobStatus))
  const pendingKey = pending.map((d) => d.jobId).join(',')
  useEffect(() => {
    if (!pendingKey) return
    const timer = setInterval(async () => {
      const ok: string[] = []
      const failed: string[] = []
      for (const d of pending) {
        try {
          const job = await api.getJob(d.jobId)
          if (job.status === d.jobStatus) continue
          update(d.id, { jobStatus: job.status, error: jobError(job) })
          if (job.status === 'succeeded') ok.push(d.title)
          if (job.status === 'failed' || job.status === 'cancelled') failed.push(d.title)
        } catch {
          /* tenta de novo na próxima rodada */
        }
      }
      // Um aviso por rodada, não um por arquivo.
      if (ok.length) toast('success', ok.length === 1 ? `“${ok[0]}” está pronto para perguntas.` : `${ok.length} documentos estão prontos para perguntas.`)
      if (failed.length) toast('error', failed.length === 1 ? `Não foi possível ler “${failed[0]}”.` : `Não foi possível ler ${failed.length} documentos.`)
      if (ok.length || failed.length) {
        notifyKbChanged()
        sync()
      }
    }, 1500)
    return () => clearInterval(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pendingKey, api])

  return { docs, update, add, remove, sync }
}
