import { useEffect, useState } from 'react'
import type { Api } from '../../shared/api/client'
import type { KnowledgeBase, KnowledgeBaseDeletionOut } from '../../shared/api/types'
import { friendlyError } from '../../shared/lib/errors'
import { plural } from '../../shared/lib/format'
import { Alert, Button, Field, Modal } from '../../shared/ui'

interface Props {
  api: Api
  kb: KnowledgeBase
  onClose: () => void
}

/** Troca o nome mostrado da pasta. O endereço interno (slug) continua o mesmo. */
export function RenameFolderModal({ api, kb, onClose, onRenamed }: Props & { onRenamed: (kb: KnowledgeBase) => void }) {
  const [name, setName] = useState(kb.name)
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const trimmed = name.trim()

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (!trimmed) return setError('Dê um nome para a pasta.')
    if (trimmed === kb.name) return onClose()
    setError(null)
    setSaving(true)
    try {
      onRenamed(await api.renameKb(kb.slug, trimmed))
    } catch (err) {
      setError(friendlyError(err))
      setSaving(false)
    }
  }

  return (
    <Modal title="Renomear pasta" icon="pencil-line" onClose={onClose}>
      <form className="col" onSubmit={submit}>
        <Field label="Nome da pasta" htmlFor="kb-rename">
          <input
            id="kb-rename"
            className="input input-lg"
            value={name}
            maxLength={200}
            required
            autoFocus
            onFocus={(e) => e.target.select()}
            onChange={(e) => setName(e.target.value)}
          />
        </Field>
        {error && <Alert>{error}</Alert>}
        <div className="row" style={{ justifyContent: 'flex-end' }}>
          <Button variant="ghost" onClick={onClose}>Cancelar</Button>
          <Button variant="primary" type="submit" icon="check-line" loading={saving} disabled={!trimmed}>Salvar nome</Button>
        </div>
      </form>
    </Modal>
  )
}

/**
 * Exclui a pasta e tudo o que há nela. Mostra antes o que será apagado e pede que a pessoa
 * digite o nome da pasta, porque a ação apaga vários documentos de uma vez e não pode ser desfeita.
 */
export function DeleteFolderModal({ api, kb, onClose, onDeleted }: Props & { onDeleted: () => void }) {
  const [report, setReport] = useState<KnowledgeBaseDeletionOut | null>(null)
  const [typed, setTyped] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [removing, setRemoving] = useState(false)

  useEffect(() => {
    let live = true
    api.deleteKb(kb.slug, false).then(
      (r) => live && setReport(r),
      (e) => live && setError(friendlyError(e)),
    )
    return () => {
      live = false
    }
  }, [api, kb.slug])

  const matches = typed.trim() === kb.name.trim()

  async function confirm(e: React.FormEvent) {
    e.preventDefault()
    if (!matches || !report) return
    setError(null)
    setRemoving(true)
    try {
      await api.deleteKb(kb.slug, true)
      onDeleted()
    } catch (err) {
      setError(friendlyError(err))
      setRemoving(false)
    }
  }

  const n = report?.will_delete
  return (
    <Modal title="Excluir pasta?" icon="delete-bin-6-line" tone="danger" onClose={onClose}>
      <form className="col" onSubmit={confirm}>
        <p>
          A pasta <b className="strong">{kb.name}</b> será apagada do servidor junto com todos os documentos dela.
          Esta ação <b>não pode ser desfeita</b>.
        </p>
        {n ? (
          <p className="small muted">
            Serão removidos {plural(n.documents, 'documento', 'documentos')} e {plural(n.chunks, 'trecho indexado', 'trechos indexados')}.
            As conversas e buscas desta pasta salvas neste navegador também serão apagadas.
          </p>
        ) : (
          !error && <p className="small muted" role="status">Verificando o que há na pasta…</p>
        )}
        <Field label={<>Para confirmar, digite o nome da pasta: <b className="strong">{kb.name}</b></>} htmlFor="kb-delete-confirm">
          <input
            id="kb-delete-confirm"
            className="input"
            value={typed}
            autoComplete="off"
            spellCheck={false}
            autoFocus
            onChange={(e) => setTyped(e.target.value)}
          />
        </Field>
        {error && <Alert>{error}</Alert>}
        <div className="row" style={{ justifyContent: 'flex-end' }}>
          <Button variant="ghost" onClick={onClose}>Não, manter</Button>
          <Button variant="danger" type="submit" icon="delete-bin-6-line" loading={removing} disabled={!matches || !report}>
            Excluir pasta
          </Button>
        </div>
      </form>
    </Modal>
  )
}
