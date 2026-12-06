import { cleanText } from '../../shared/lib/text'
import { plural } from '../../shared/lib/format'
import { Alert, Button, Icon } from '../../shared/ui'
import { useToast } from '../../shared/ui/Toast'
import type { ChatMessage } from '../history/historyStore'
import RichText from './RichText'

interface Props {
  message: ChatMessage
  /** Posição na conversa: identifica as fontes (`src-<index>-<n>`). */
  index: number
  /** Esta é a resposta sendo escrita agora. */
  writing: boolean
  /** Esconde o texto provisório ("Não encontrei…") enquanto há nova tentativa possível. */
  hideText: boolean
  disabled: boolean
  nameOf: (id: string, fallback: string) => string
  onRetry: () => void
}

/** Uma resposta: texto com citações, trechos relacionados, fontes e ações. */
export default function AssistantMessage({ message: m, index, writing, hideText, disabled, nameOf, onRetry }: Props) {
  const toast = useToast()

  // Leva até a fonte citada e a destaca por um instante.
  function showSource(n: number) {
    const el = document.getElementById(`src-${index}-${n}`)
    if (!el) return
    el.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
    el.classList.remove('flash')
    void el.offsetWidth
    el.classList.add('flash')
  }

  function copy() {
    navigator.clipboard?.writeText(m.text).then(
      () => toast('success', 'Resposta copiada.'),
      () => toast('error', 'Não foi possível copiar.'),
    )
  }

  return (
    <div className="msg assistant">
      <div className="msg-body">
        <span className="sr-only">Resposta:</span>
        {m.text && !hideText ? (
          <div className={m.grounded === false ? 'answer muted-answer' : 'answer'}>
            <RichText text={m.text} onCite={showSource} />
          </div>
        ) : writing ? (
          <div className="thinking" role="status">
            <span className="thinking-text">Pensando…</span>
          </div>
        ) : null}

        {m.stopped && <div className="small muted">Resposta interrompida.</div>}
        {m.error && (
          <Alert action={<Button size="sm" icon="refresh-line" onClick={onRetry}>Tentar de novo</Button>}>{m.error}</Alert>
        )}

        {m.related && m.related.length > 0 && (
          <div className="sources">
            <div className="sources-title"><Icon name="file-search-line" />Trechos que parecem tratar do assunto</div>
            <div className="related-list">
              {m.related.map((h) => (
                <article key={h.chunk_id} className="related">
                  <div className="related-head">
                    <Icon name="file-text-line" />
                    <b className="truncate">{nameOf(h.document_id, h.document_title)}</b>
                    {h.page != null && <span className="muted">· pág. {h.page}</span>}
                  </div>
                  <p>{cleanText(h.text.length > 420 ? `${h.text.slice(0, 420)}…` : h.text)}</p>
                </article>
              ))}
            </div>
          </div>
        )}

        {m.citations && m.citations.length > 0 && !writing && (
          <div className="sources">
            <div className="sources-title"><Icon name="book-open-line" />Fontes</div>
            <div className="source-grid">
              {m.citations.map((c) => (
                <div key={`${c.index}-${c.chunk_id}`} id={`src-${index}-${c.index}`} className="source-card" title={nameOf(c.document_id, c.document_title)}>
                  <span className="source-num">{c.index}</span>
                  <span className="grow" style={{ minWidth: 0 }}>
                    <b className="truncate">{nameOf(c.document_id, c.document_title)}{c.page != null && <span className="muted"> · p. {c.page}</span>}</b>
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}

        {m.text && !writing && (
          <div className="msg-tools">
            <button type="button" className="icon-btn sm" aria-label="Copiar resposta" title="Copiar" onClick={copy}>
              <Icon name="file-copy-line" />
            </button>
            <button type="button" className="icon-btn sm" aria-label="Perguntar de novo" title="Perguntar de novo" onClick={onRetry} disabled={disabled}>
              <Icon name="refresh-line" />
            </button>
            {m.grounded === true && <span className="answer-meta ok"><Icon name="shield-check-line" />{plural(m.citations?.length || 1, 'fonte', 'fontes')}</span>}
            {m.grounded === false && <span className="answer-meta warn"><Icon name="error-warning-line" />Fora dos documentos</span>}
          </div>
        )}
      </div>
    </div>
  )
}
