import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError, type Api } from '../../shared/api/client'
import { formatBytes, formatDate, plural } from '../../shared/lib/format'
import { friendlyError } from '../../shared/lib/errors'
import { useStored } from '../../shared/hooks/useStored'
import { notifyKbChanged } from '../knowledge-bases/useKnowledgeBases'
import type { DeletionOut, DocumentOut, Job, JobStatus, KnowledgeBase, LocalDoc } from '../../shared/api/types'
import { Alert, Badge, Button, Icon, Modal, type Tone } from '../../shared/ui'
import { useToast } from '../../shared/ui/Toast'
import { useDocNames } from './useDocNames'

const FINAL = new Set(['succeeded', 'failed', 'cancelled'])

// Separa o nome da extensão (".pdf", ".md"…): ao renomear, só o nome muda.
const EXT = /\.[a-z0-9]{1,8}$/i
function splitName(name: string, filename: string) {
  const ext = (name.match(EXT) ?? filename.match(EXT))?.[0] ?? ''
  const base = ext && name.toLowerCase().endsWith(ext.toLowerCase()) ? name.slice(0, -ext.length) : name
  return { base, ext }
}

type Show = 'all' | 'ready' | 'pending'

const STATUS: Record<string, { label: string; tone: Tone; icon: string; spin?: boolean }> = {
  pending: { label: 'Na fila', tone: 'info', icon: 'time-line' },
  running: { label: 'Lendo…', tone: 'warning', icon: 'loader-4-line', spin: true },
  succeeded: { label: 'Pronto', tone: 'success', icon: 'checkbox-circle-line' },
  failed: { label: 'Falhou', tone: 'danger', icon: 'close-circle-line' },
  cancelled: { label: 'Cancelado', tone: 'danger', icon: 'forbid-line' },
}

function fileKind(name: string): { icon: string; cls: string; label: string } {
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
function mergeServer(cur: LocalDoc[], server: DocumentOut[]): LocalDoc[] {
  const local = new Map(cur.map((d) => [d.id, d]))
  const ids = new Set(server.map((d) => d.id))
  const fromServer = server.map((s): LocalDoc => {
    const l = local.get(s.id)
    const status = serverStatus(s.status)
    const jobRunning = !!l?.jobId && !FINAL.has(l.jobStatus)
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
  const onlyLocal = cur.filter((d) => !ids.has(d.id) && d.jobId && (!FINAL.has(d.jobStatus) || d.jobStatus === 'failed'))
  return [...onlyLocal, ...fromServer]
}

function jobError(job: Job): string | undefined {
  const e = job.error ?? job.steps.find((s) => s.error)?.error
  if (!e) return undefined
  return String(e.message ?? e.detail ?? JSON.stringify(e))
}

export default function DocumentsPage({ api, kb }: { api: Api; kb: KnowledgeBase }) {
  const toast = useToast()
  const [docs, setDocs] = useStored<LocalDoc[]>(`vrag.docs.${kb.slug}`, [])
  const [over, setOver] = useState(false)
  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null)
  const [errors, setErrors] = useState<string[]>([])
  const [filter, setFilter] = useState('')
  const [viewing, setViewing] = useState<DocumentOut | null>(null)
  const [deleting, setDeleting] = useState<{ doc: LocalDoc; report: DeletionOut } | null>(null)
  const [removing, setRemoving] = useState(false)
  const [show, setShow] = useState<Show>('all')
  const [renaming, setRenaming] = useState<{ id: string; base: string; ext: string } | null>(null)
  const names = useDocNames(kb.slug)
  const nameOf = (d: { id: string; title: string }) => names.nameOf(d.id, d.title)
  const inputRef = useRef<HTMLInputElement>(null)

  const update = (id: string, patch: Partial<LocalDoc>) => setDocs((l) => l.map((d) => (d.id === id ? { ...d, ...patch } : d)))

  // Busca a lista de documentos da pasta no servidor (todas as páginas).
  const sync = useCallback(async () => {
    try {
      const all: DocumentOut[] = []
      for (let offset = 0; offset < 5000; offset += 100) {
        const page = await api.listDocuments(kb.slug, 100, offset)
        all.push(...page)
        if (page.length < 100) break
      }
      setDocs((cur) => mergeServer(cur, all))
    } catch (e) {
      toast('error', `Não foi possível carregar a lista de documentos. ${friendlyError(e)}`)
    }
  }, [api, kb.slug, setDocs, toast])

  useEffect(() => {
    sync()
  }, [sync])

  // Acompanha a leitura dos arquivos enviados.
  const pending = docs.filter((d) => d.jobId && !FINAL.has(d.jobStatus))
  const pendingKey = pending.map((d) => d.jobId).join(',')
  const processingElsewhere = docs.some((d) => !d.jobId && d.jobStatus === 'running')
  useEffect(() => {
    if (!processingElsewhere) return
    const timer = setInterval(sync, 3000)
    return () => clearInterval(timer)
  }, [processingElsewhere, sync])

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
          /* tenta de novo */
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

  async function upload(files: FileList | File[]) {
    const list = Array.from(files)
    if (!list.length || progress) return
    setErrors([])
    setProgress({ done: 0, total: list.length })
    const errs: string[] = []
    let sent = 0
    for (const [i, file] of list.entries()) {
      try {
        const res = await api.upload(kb.slug, file, {})
        const entry: LocalDoc = {
          id: res.document_id, title: file.name, filename: file.name, size: file.size,
          jobId: res.job.id, jobStatus: res.job.status, error: jobError(res.job), skipped: res.skipped, uploadedAt: new Date().toISOString(),
        }
        setDocs((cur) => [entry, ...cur.filter((d) => d.id !== entry.id)])
        sent++
      } catch (e) {
        errs.push(`${file.name}: ${friendlyError(e)}`)
      }
      setProgress({ done: i + 1, total: list.length })
    }
    setErrors(errs)
    if (sent) toast('info', `${plural(sent, 'arquivo enviado', 'arquivos enviados')}. Estamos lendo o conteúdo…`)
    setProgress(null)
    if (inputRef.current) inputRef.current.value = ''
    notifyKbChanged()
    sync()
  }

  async function open(d: LocalDoc) {
    try {
      const doc = await api.getDocument(kb.slug, d.id, true)
      setViewing(doc)
      update(d.id, { title: doc.title })
    } catch (e) {
      toast('error', friendlyError(e))
    }
  }

  async function askDelete(d: LocalDoc) {
    try {
      setDeleting({ doc: d, report: await api.deleteDocument(kb.slug, d.id, false) })
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) {
        setDocs((l) => l.filter((x) => x.id !== d.id))
        toast('info', 'Esse documento já não existia no servidor e saiu da lista.')
      } else toast('error', friendlyError(e))
    }
  }

  async function confirmDelete() {
    if (!deleting) return
    setRemoving(true)
    try {
      await api.deleteDocument(kb.slug, deleting.doc.id, true)
      setDocs((l) => l.filter((x) => x.id !== deleting.doc.id))
      toast('success', `“${nameOf(deleting.doc)}” foi excluído.`)
      notifyKbChanged()
      sync()
    } catch (e) {
      toast('error', friendlyError(e))
    } finally {
      setRemoving(false)
      setDeleting(null)
    }
  }

  const isReady = (d: LocalDoc) => d.jobStatus === 'succeeded'
  const shown = docs.filter(
    (d) =>
      (show === 'all' || (show === 'ready') === isReady(d)) &&
      (!filter || nameOf(d).toLowerCase().includes(filter.toLowerCase())),
  )

  function startRename(d: LocalDoc) {
    setRenaming({ id: d.id, ...splitName(nameOf(d), d.filename) })
  }
  function saveRename(d: LocalDoc) {
    if (!renaming) return
    const base = renaming.base.trim()
    if (base) {
      const name = base + renaming.ext
      names.rename(d.id, name === d.title ? null : name)
    }
    setRenaming(null)
  }
  const busy = !!progress
  const ready = docs.filter((d) => d.jobStatus === 'succeeded').length

  const processing = docs.filter((d) => !FINAL.has(d.jobStatus)).length

  return (
    <div
      className="docs-page"
      onDragOver={(e) => {
        e.preventDefault()
        setOver(true)
      }}
      onDragLeave={(e) => {
        if (e.currentTarget === e.target) setOver(false)
      }}
      onDrop={(e) => {
        e.preventDefault()
        setOver(false)
        upload(e.dataTransfer.files)
      }}
    >
      <header className="docs-head">
        <div>
          <h1>Documentos</h1>
          <p className="docs-count">
            {docs.length === 0
              ? 'Nenhum arquivo ainda'
              : `${plural(docs.length, 'arquivo', 'arquivos')} · ${plural(ready, 'pronto', 'prontos')}${processing ? ` · ${processing} em leitura` : ''}`}
          </p>
        </div>
        <div className="docs-actions">
          {docs.length > 3 && (
            <div className="search-pill">
              <Icon name="search-line" />
              <input placeholder="Procurar arquivo" aria-label="Procurar documento pelo nome" value={filter} onChange={(e) => setFilter(e.target.value)} />
            </div>
          )}
          <input ref={inputRef} id="file-input" type="file" multiple hidden onChange={(e) => e.target.files && upload(e.target.files)} />
          <Button variant="primary" icon={busy ? undefined : 'upload-2-line'} loading={busy} onClick={() => inputRef.current?.click()}>
            {busy ? `Enviando ${Math.min(progress!.done + 1, progress!.total)} de ${progress!.total}` : 'Enviar arquivos'}
          </Button>
        </div>
      </header>

      {errors.length > 0 && (
        <Alert title="Alguns arquivos não foram enviados:">
          <ul style={{ margin: '0.25rem 0 0', paddingLeft: '1.1rem' }}>{errors.map((e) => <li key={e}>{e}</li>)}</ul>
        </Alert>
      )}

      <button type="button" className={over ? 'dropline over' : 'dropline'} onClick={() => inputRef.current?.click()} disabled={busy}>
        <Icon name={busy ? 'loader-4-line' : 'upload-cloud-2-line'} className={busy ? 'spin' : ''} />
        {over ? 'Solte para enviar' : busy ? 'Enviando arquivos…' : 'Arraste arquivos para cá ou clique para escolher'}
      </button>

      {docs.length > 0 && (
        <div className="doc-filters" role="group" aria-label="Mostrar documentos">
          {([
            ['all', 'Todos', docs.length],
            ['ready', 'Prontos', ready],
            ['pending', 'Não prontos', docs.length - ready],
          ] as const).map(([v, label, n]) => (
            <button key={v} type="button" className="doc-filter" aria-pressed={show === v} onClick={() => setShow(v)}>
              {label} <span className="n">{n}</span>
            </button>
          ))}
        </div>
      )}

      {shown.length === 0 ? (
        docs.length > 0 && <p className="docs-empty">{filter ? `Nenhum arquivo com “${filter}”.` : show === 'ready' ? 'Nenhum arquivo pronto ainda.' : 'Todos os arquivos estão prontos.'}</p>
      ) : (
        <ul className="doc-list">
          {shown.map((d) => {
            const k = fileKind(d.filename)
            const st = STATUS[d.jobStatus] ?? STATUS.pending
            return (
              <li key={d.id} className="doc">
                <div className={`file-ico ${k.cls}`}><Icon name={k.icon} /></div>
                {renaming?.id === d.id ? (
                  <form
                    className="doc-rename"
                    onSubmit={(e) => {
                      e.preventDefault()
                      saveRename(d)
                    }}
                  >
                    <label className="rename-field">
                      <span className="sr-only">Novo nome</span>
                      <input
                        value={renaming.base}
                        autoFocus
                        maxLength={200}
                        onFocus={(e) => e.target.select()}
                        onChange={(e) => setRenaming({ ...renaming, base: e.target.value })}
                        onKeyDown={(e) => e.key === 'Escape' && setRenaming(null)}
                      />
                      {renaming.ext && <span className="rename-ext">{renaming.ext}</span>}
                    </label>
                    <button type="submit" className="icon-btn sm" aria-label="Salvar nome" title="Salvar" disabled={!renaming.base.trim()}><Icon name="check-line" /></button>
                    <button type="button" className="icon-btn sm" aria-label="Cancelar" title="Cancelar" onClick={() => setRenaming(null)}><Icon name="close-line" /></button>
                  </form>
                ) : (
                <button type="button" className="doc-main" onClick={() => open(d)} title={`Abrir ${nameOf(d)}`}>
                  <span className="doc-name truncate">{nameOf(d)}</span>
                  <span className="doc-meta">
                    {k.label}
                    {d.size > 0 && <> · {formatBytes(d.size)}</>}
                    {' · '}{formatDate(d.uploadedAt)}
                    {d.skipped && ' · já existia'}
                  </span>
                  {d.error && <span className="small danger-text">{d.error}</span>}
                </button>
                )}
                <span className={`status ${st.tone}`}>
                  {st.spin ? <Icon name="loader-4-line" className="spin" /> : <span className="dot" />}
                  {st.label}
                </span>
                <div className="doc-actions">
                  <button type="button" className="icon-btn sm" onClick={() => open(d)} aria-label={`Abrir ${nameOf(d)}`} title="Abrir"><Icon name="eye-line" /></button>
                  <button type="button" className="icon-btn sm" onClick={() => startRename(d)} aria-label={`Renomear ${nameOf(d)}`} title="Renomear"><Icon name="pencil-line" /></button>
                  <button type="button" className="icon-btn sm danger" onClick={() => askDelete(d)} aria-label={`Excluir ${nameOf(d)}`} title="Excluir"><Icon name="delete-bin-6-line" /></button>
                </div>
              </li>
            )
          })}
        </ul>
      )}

      {viewing && (
        <Modal title={nameOf(viewing)} icon={fileKind(viewing.title).icon} size="lg" onClose={() => setViewing(null)}>
          <dl className="dl">
            <dt>Situação</dt>
            <dd><Badge tone={viewing.status === 'published' ? 'success' : viewing.status === 'failed' ? 'danger' : 'warning'}>{viewing.status === 'published' ? 'Pronto para perguntas' : viewing.status === 'failed' ? 'Falhou' : 'Processando'}</Badge></dd>
            <dt>Tipo</dt><dd>{viewing.mime_type}</dd>
            <dt>Atualizado</dt><dd>{formatDate(viewing.updated_at)}</dd>
            {viewing.external_id && <><dt>Código</dt><dd>{viewing.external_id}</dd></>}
            {Object.keys(viewing.metadata).length > 0 && <><dt>Informações extras</dt><dd className="mono">{JSON.stringify(viewing.metadata)}</dd></>}
            <dt>Código do documento</dt><dd className="mono">{viewing.id}</dd>
          </dl>
          <div className="col-sm">
            <h3>Conteúdo lido do arquivo</h3>
            <div className="reader">{viewing.text || 'Este arquivo não tem texto que possa ser lido (por exemplo, uma imagem).'}</div>
            {viewing.truncated && <span className="small muted">Mostrando só o começo do texto.</span>}
          </div>
        </Modal>
      )}

      {deleting && (
        <Modal
          title="Excluir documento?"
          icon="delete-bin-6-line"
          tone="danger"
          onClose={() => setDeleting(null)}
          footer={
            <>
              <Button variant="ghost" onClick={() => setDeleting(null)}>Não, manter</Button>
              <Button variant="danger" icon="delete-bin-6-line" loading={removing} onClick={confirmDelete}>Sim, excluir</Button>
            </>
          }
        >
          <p>
            <b className="strong">{nameOf(deleting.doc)}</b> será apagado do servidor e não poderá mais ser usado nas respostas.
            Esta ação <b>não pode ser desfeita</b>.
          </p>
          <p className="small muted">
            Serão removidos {plural(deleting.report.will_delete.chunks ?? 0, 'trecho indexado', 'trechos indexados')} e {plural(deleting.report.will_delete.versions ?? 0, 'versão', 'versões')}.
          </p>
        </Modal>
      )}
    </div>
  )
}
