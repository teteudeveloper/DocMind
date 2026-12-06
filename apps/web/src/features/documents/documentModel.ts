import type { DocumentOut, Job, JobStatus, LocalDoc } from '../../shared/api/types'
import type { Tone } from '../../shared/ui'

// Regras da lista de documentos, sem React: situação, tipo de arquivo e junção com o servidor.

export const FINAL_STATUSES = new Set(['succeeded', 'failed', 'cancelled'])

export const isFinal = (status: string) => FINAL_STATUSES.has(status)

export type DocumentFilter = 'all' | 'ready' | 'pending'

export const STATUS: Record<string, { label: string; tone: Tone; icon: string; spin?: boolean }> = {
  pending: { label: 'Na fila', tone: 'info', icon: 'time-line' },
  running: { label: 'Lendo…', tone: 'warning', icon: 'loader-4-line', spin: true },
  succeeded: { label: 'Pronto', tone: 'success', icon: 'checkbox-circle-line' },
  failed: { label: 'Falhou', tone: 'danger', icon: 'close-circle-line' },
  cancelled: { label: 'Cancelado', tone: 'danger', icon: 'forbid-line' },
}

// Separa o nome da extensão (".pdf", ".md"…): ao renomear, só o nome muda.
const EXT = /\.[a-z0-9]{1,8}$/i
export function splitName(name: string, filename: string) {
  const ext = (name.match(EXT) ?? filename.match(EXT))?.[0] ?? ''
  const base = ext && name.toLowerCase().endsWith(ext.toLowerCase()) ? name.slice(0, -ext.length) : name
  return { base, ext }
}

export function fileKind(name: string): { icon: string; cls: string; label: string } {
  const ext = name.split('.').pop()?.toLowerCase() ?? ''
  if (ext === 'pdf') return { icon: 'file-pdf-2-line', cls: 'pdf', label: 'PDF' }
  if (['doc', 'docx', 'odt', 'rtf'].includes(ext)) return { icon: 'file-word-2-line', cls: 'word', label: 'Documento' }
  if (['xls', 'xlsx', 'csv', 'ods'].includes(ext)) return { icon: 'file-excel-2-line', cls: 'sheet', label: 'Planilha' }
  if (['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'svg'].includes(ext)) return { icon: 'image-line', cls: 'image', label: 'Imagem' }
  if (['html', 'htm'].includes(ext)) return { icon: 'global-line', cls: 'web', label: 'Página web' }
  if (['md', 'markdown'].includes(ext)) return { icon: 'markdown-line', cls: '', label: 'Markdown' }
  if (ext === 'txt') return { icon: 'file-text-line', cls: '', label: 'Texto' }
  return { icon: 'file-line', cls: '', label: ext ? ext.toUpperCase() : 'Arquivo' }
}

// Situação do documento no servidor → situação usada na lista.
function serverStatus(s: string | null): JobStatus {
  if (s === 'published') return 'succeeded'
  if (s === 'failed') return 'failed'
  return 'running'
}

// Junta a lista do servidor (fonte da verdade) com o que só este navegador sabe:
// tamanho do arquivo, job em andamento e envios que falharam.
export function mergeServer(cur: LocalDoc[], server: DocumentOut[]): LocalDoc[] {
  const local = new Map(cur.map((d) => [d.id, d]))
  const ids = new Set(server.map((d) => d.id))
  const fromServer = server.map((s): LocalDoc => {
    const l = local.get(s.id)
    const status = serverStatus(s.status)
    const jobRunning = !!l?.jobId && !isFinal(l.jobStatus)
    return {
      id: s.id,
      title: s.title,
      filename: l?.filename ?? s.title,
      size: l?.size ?? 0,
      jobId: l?.jobId ?? '',
      jobStatus: jobRunning && status !== 'succeeded' ? l!.jobStatus : status,
      error: status === 'succeeded' ? undefined : l?.error,
      skipped: l?.skipped ?? false,
      uploadedAt: s.created_at ?? l?.uploadedAt ?? new Date().toISOString(),
    }
  })
  fromServer.sort((a, b) => b.uploadedAt.localeCompare(a.uploadedAt))
  const onlyLocal = cur.filter((d) => !ids.has(d.id) && d.jobId && (!isFinal(d.jobStatus) || d.jobStatus === 'failed'))
  return [...onlyLocal, ...fromServer]
}

export function jobError(job: Job): string | undefined {
  const e = job.error ?? job.steps.find((s) => s.error)?.error
  if (!e) return undefined
  return String(e.message ?? e.detail ?? JSON.stringify(e))
}
