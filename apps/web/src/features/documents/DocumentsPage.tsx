import { useRef, useState } from 'react'
import { ApiError, type Api } from '../../shared/api/client'
import type { DeletionOut, DocumentOut, KnowledgeBase, LocalDoc } from '../../shared/api/types'
import { friendlyError } from '../../shared/lib/errors'
import { plural } from '../../shared/lib/format'
import { Alert, Button, Icon } from '../../shared/ui'
import { useToast } from '../../shared/ui/Toast'
import { notifyKbChanged } from '../knowledge-bases/useKnowledgeBases'
import DeleteDocumentModal from './DeleteDocumentModal'
import DocumentRow from './DocumentRow'
import DocumentViewer from './DocumentViewer'
import { isFinal, jobError, type DocumentFilter } from './documentModel'
import { useDocNames } from './useDocNames'
import { useDocuments } from './useDocuments'

export default function DocumentsPage({ api, kb }: { api: Api; kb: KnowledgeBase }) {
  const toast = useToast()
  const { docs, update, add, remove, sync } = useDocuments(api, kb.slug)
  const names = useDocNames(kb.slug)
  const nameOf = (d: { id: string; title: string }) => names.nameOf(d.id, d.title)

  const [over, setOver] = useState(false)
  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null)
  const [errors, setErrors] = useState<string[]>([])
  const [filter, setFilter] = useState('')
  const [show, setShow] = useState<DocumentFilter>('all')
  const [viewing, setViewing] = useState<DocumentOut | null>(null)
  const [deleting, setDeleting] = useState<{ doc: LocalDoc; report: DeletionOut } | null>(null)
  const [removing, setRemoving] = useState(false)
  const [renamingId, setRenamingId] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)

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
        add({
          id: res.document_id, title: file.name, filename: file.name, size: file.size,
          jobId: res.job.id, jobStatus: res.job.status, error: jobError(res.job), skipped: res.skipped, uploadedAt: new Date().toISOString(),
        })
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
        remove(d.id)
        toast('info', 'Esse documento já não existia no servidor e saiu da lista.')
      } else toast('error', friendlyError(e))
    }
  }

  async function confirmDelete() {
    if (!deleting) return
    setRemoving(true)
    try {
      await api.deleteDocument(kb.slug, deleting.doc.id, true)
      remove(deleting.doc.id)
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

  async function rename(d: LocalDoc, name: string) {
    setRenamingId(null)
    if (name === nameOf(d)) return
    try {
      const saved = await api.renameDocument(kb.slug, d.id, name)
      update(d.id, { title: saved.title })
      names.rename(d.id, null) // o nome passa a valer no servidor; descarta o nome local antigo
    } catch (e) {
      toast('error', `Não foi possível renomear. ${friendlyError(e)}`)
    }
  }

  const busy = !!progress
  const ready = docs.filter((d) => d.jobStatus === 'succeeded').length
  const processing = docs.filter((d) => !isFinal(d.jobStatus)).length
  const shown = docs.filter(
    (d) =>
      (show === 'all' || (show === 'ready') === (d.jobStatus === 'succeeded')) &&
      (!filter || nameOf(d).toLowerCase().includes(filter.toLowerCase())),
  )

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
              <input name="filter" placeholder="Procurar arquivo" aria-label="Procurar documento pelo nome" value={filter} onChange={(e) => setFilter(e.target.value)} />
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
          {shown.map((d) => (
            <DocumentRow
              key={d.id}
              doc={d}
              name={nameOf(d)}
              editing={renamingId === d.id}
              onOpen={() => open(d)}
              onStartRename={() => setRenamingId(d.id)}
              onCancelRename={() => setRenamingId(null)}
              onSaveRename={(name) => rename(d, name)}
              onDelete={() => askDelete(d)}
            />
          ))}
        </ul>
      )}

      {viewing && <DocumentViewer doc={viewing} name={nameOf(viewing)} onClose={() => setViewing(null)} />}

      {deleting && (
        <DeleteDocumentModal
          name={nameOf(deleting.doc)}
          report={deleting.report}
          removing={removing}
          onConfirm={confirmDelete}
          onClose={() => setDeleting(null)}
        />
      )}
    </div>
  )
}
