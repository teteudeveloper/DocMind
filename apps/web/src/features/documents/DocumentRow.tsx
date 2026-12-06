import { useState } from 'react'
import type { LocalDoc } from '../../shared/api/types'
import { formatBytes, formatDate } from '../../shared/lib/format'
import { Icon } from '../../shared/ui'
import { fileKind, splitName, STATUS } from './documentModel'

interface Props {
  doc: LocalDoc
  /** Nome mostrado (o do servidor ou um nome local antigo). */
  name: string
  editing: boolean
  onOpen: () => void
  onStartRename: () => void
  onCancelRename: () => void
  /** Recebe o nome completo, com a extensão. */
  onSaveRename: (name: string) => void
  onDelete: () => void
}

/** Um documento da lista: ícone, nome (ou o campo de renomear), situação e ações. */
export default function DocumentRow({ doc, name, editing, onOpen, onStartRename, onCancelRename, onSaveRename, onDelete }: Props) {
  const kind = fileKind(doc.filename)
  const status = STATUS[doc.jobStatus] ?? STATUS.pending

  return (
    <li className="doc">
      <div className={`file-ico ${kind.cls}`}><Icon name={kind.icon} /></div>
      {editing ? (
        <RenameForm name={name} filename={doc.filename} onSave={onSaveRename} onCancel={onCancelRename} />
      ) : (
        <button type="button" className="doc-main" onClick={onOpen} title={`Abrir ${name}`}>
          <span className="doc-name truncate">{name}</span>
          <span className="doc-meta">
            {kind.label}
            {doc.size > 0 && <> · {formatBytes(doc.size)}</>}
            {' · '}{formatDate(doc.uploadedAt)}
            {doc.skipped && ' · já existia'}
          </span>
          {doc.error && <span className="small danger-text">{doc.error}</span>}
        </button>
      )}
      <span className={`status ${status.tone}`}>
        {status.spin ? <Icon name="loader-4-line" className="spin" /> : <span className="dot" />}
        {status.label}
      </span>
      <div className="doc-actions">
        <button type="button" className="icon-btn sm" onClick={onOpen} aria-label={`Abrir ${name}`} title="Abrir"><Icon name="eye-line" /></button>
        <button type="button" className="icon-btn sm" onClick={onStartRename} aria-label={`Renomear ${name}`} title="Renomear"><Icon name="pencil-line" /></button>
        <button type="button" className="icon-btn sm danger" onClick={onDelete} aria-label={`Excluir ${name}`} title="Excluir"><Icon name="delete-bin-6-line" /></button>
      </div>
    </li>
  )
}

/** Campo de renomear: só o nome muda, a extensão fica fixa ao lado. */
function RenameForm({ name, filename, onSave, onCancel }: { name: string; filename: string; onSave: (name: string) => void; onCancel: () => void }) {
  const [{ base, ext }, setDraft] = useState(() => splitName(name, filename))
  return (
    <form
      className="doc-rename"
      onSubmit={(e) => {
        e.preventDefault()
        onSave(base.trim() + ext)
      }}
    >
      <label className="rename-field">
        <span className="sr-only">Novo nome</span>
        <input
          name="title"
          value={base}
          autoFocus
          maxLength={200}
          onFocus={(e) => e.target.select()}
          onChange={(e) => setDraft({ base: e.target.value, ext })}
          onKeyDown={(e) => e.key === 'Escape' && onCancel()}
        />
        {ext && <span className="rename-ext">{ext}</span>}
      </label>
      <button type="submit" className="icon-btn sm" aria-label="Salvar nome" title="Salvar" disabled={!base.trim()}><Icon name="check-line" /></button>
      <button type="button" className="icon-btn sm" aria-label="Cancelar" title="Cancelar" onClick={onCancel}><Icon name="close-line" /></button>
    </form>
  )
}
