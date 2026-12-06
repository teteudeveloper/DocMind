import type { DeletionOut } from '../../shared/api/types'
import { plural } from '../../shared/lib/format'
import { Button, Modal } from '../../shared/ui'

interface Props {
  name: string
  /** Prévia do que será apagado (exclusão simulada no servidor). */
  report: DeletionOut
  removing: boolean
  onConfirm: () => void
  onClose: () => void
}

/** Confirmação de exclusão, com a contagem do que sai do índice. */
export default function DeleteDocumentModal({ name, report, removing, onConfirm, onClose }: Props) {
  return (
    <Modal
      title="Excluir documento?"
      icon="delete-bin-6-line"
      tone="danger"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>Não, manter</Button>
          <Button variant="danger" icon="delete-bin-6-line" loading={removing} onClick={onConfirm}>Sim, excluir</Button>
        </>
      }
    >
      <p>
        <b className="strong">{name}</b> será apagado do servidor e não poderá mais ser usado nas respostas.
        Esta ação <b>não pode ser desfeita</b>.
      </p>
      <p className="small muted">
        Serão removidos {plural(report.will_delete.chunks ?? 0, 'trecho indexado', 'trechos indexados')} e {plural(report.will_delete.versions ?? 0, 'versão', 'versões')}.
      </p>
    </Modal>
  )
}
