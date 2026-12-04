import { useState } from 'react'
import type { Api } from '../../shared/api/client'
import { friendlyError } from '../../shared/lib/errors'
import type { KnowledgeBase } from '../../shared/api/types'
import { Alert, Button, Field, Modal } from '../../shared/ui'

const toSlug = (s: string) =>
  s.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 63)

export function CreateFolderForm({ api, onCreated, onCancel }: { api: Api; onCreated: (kb: KnowledgeBase) => void; onCancel?: () => void }) {
  const [name, setName] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const finalSlug = toSlug(name)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError(null)
    if (!finalSlug) return setError('Use pelo menos uma letra ou número no nome.')
    setSaving(true)
    try {
      onCreated(await api.createKb(finalSlug, name.trim()))
    } catch (err) {
      setError(friendlyError(err))
    } finally {
      setSaving(false)
    }
  }

  return (
    <form className="col" onSubmit={submit}>
      <Field label="Nome da pasta" htmlFor="kb-name">
        <input id="kb-name" className="input input-lg" value={name} maxLength={200} required autoFocus onChange={(e) => setName(e.target.value)} placeholder="Dê um nome para a pasta" />
      </Field>
      {error && <Alert>{error}</Alert>}
      <div className="row" style={{ justifyContent: 'flex-end' }}>
        {onCancel && <Button variant="ghost" onClick={onCancel}>Cancelar</Button>}
        <Button variant="primary" type="submit" icon="folder-add-line" loading={saving} size={onCancel ? 'md' : 'lg'} block={!onCancel}>
          Criar pasta
        </Button>
      </div>
    </form>
  )
}

export default function CreateKnowledgeBaseModal({ api, onClose, onCreated }: { api: Api; onClose: () => void; onCreated: (kb: KnowledgeBase) => void }) {
  return (
    <Modal title="Nova pasta" icon="folder-add-line" onClose={onClose}>
      <CreateFolderForm api={api} onCreated={onCreated} onCancel={onClose} />
    </Modal>
  )
}
