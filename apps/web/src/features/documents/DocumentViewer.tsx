import type { DocumentOut } from '../../shared/api/types'
import { formatDate } from '../../shared/lib/format'
import { Badge, Modal } from '../../shared/ui'
import { fileKind } from './documentModel'

/** Detalhes e texto extraído de um documento. */
export default function DocumentViewer({ doc, name, onClose }: { doc: DocumentOut; name: string; onClose: () => void }) {
  const published = doc.status === 'published'
  const failed = doc.status === 'failed'
  return (
    <Modal title={name} icon={fileKind(doc.title).icon} size="lg" onClose={onClose}>
      <dl className="dl">
        <dt>Situação</dt>
        <dd>
          <Badge tone={published ? 'success' : failed ? 'danger' : 'warning'}>
            {published ? 'Pronto para perguntas' : failed ? 'Falhou' : 'Processando'}
          </Badge>
        </dd>
        <dt>Tipo</dt><dd>{doc.mime_type}</dd>
        <dt>Atualizado</dt><dd>{formatDate(doc.updated_at)}</dd>
        {doc.external_id && <><dt>Código</dt><dd>{doc.external_id}</dd></>}
        {Object.keys(doc.metadata).length > 0 && <><dt>Informações extras</dt><dd className="mono">{JSON.stringify(doc.metadata)}</dd></>}
        <dt>Código do documento</dt><dd className="mono">{doc.id}</dd>
      </dl>
      <div className="col-sm">
        <h3>Conteúdo lido do arquivo</h3>
        <div className="reader">{doc.text || 'Este arquivo não tem texto que possa ser lido (por exemplo, uma imagem).'}</div>
        {doc.truncated && <span className="small muted">Mostrando só o começo do texto.</span>}
      </div>
    </Modal>
  )
}
