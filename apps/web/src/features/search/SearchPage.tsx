import { useState } from 'react'
import type { Api } from '../../shared/api/client'
import { cleanText, highlightParts } from '../../shared/lib/text'
import { friendlyError } from '../../shared/lib/errors'
import { plural } from '../../shared/lib/format'
import type { KnowledgeBase } from '../../shared/api/types'
import { Alert, Icon } from '../../shared/ui'
import ChipMenu from '../../shared/ui/ChipMenu'
import Mascot from '../../shared/ui/Mascot'
import { useSearches } from '../history/historyStore'
import { useDocNames } from '../documents/useDocNames'

const AMOUNTS = [
  { value: '3', label: '3 trechos', hint: 'Só os mais certeiros' },
  { value: '8', label: '8 trechos', hint: 'Bom ponto de partida' },
  { value: '15', label: '15 trechos', hint: 'Para comparar partes diferentes' },
  { value: '30', label: '30 trechos', hint: 'Varredura ampla da pasta' },
]
const ORDER = [
  { value: 'auto', label: 'Ordem padrão', hint: 'Como o servidor estiver configurado' },
  { value: 'on', label: 'Reordenar', hint: 'Confere de novo os resultados — mais preciso, mais lento' },
  { value: 'off', label: 'Sem reordenar', hint: 'Mais rápido' },
]

// Relevância relativa ao melhor resultado, em 4 barrinhas.
function level(score: number, max: number) {
  const r = max ? score / max : 0
  return r > 0.85 ? 4 : r > 0.6 ? 3 : r > 0.35 ? 2 : 1
}
const LEVEL = ['', 'Pouco relevante', 'Relevante', 'Muito relevante', 'Mais relevante']

export default function SearchPage({ api, kb }: { api: Api; kb: KnowledgeBase }) {
  const history = useSearches(kb.slug)
  const docNames = useDocNames(kb.slug)
  const entry = history.active
  const result = entry?.result ?? null
  const searched = entry?.query ?? ''
  const [query, setQuery] = useState(searched)
  const [topK, setTopK] = useState(entry?.topK ?? '8')
  const [rerank, setRerank] = useState(entry?.rerank ?? 'auto')
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  // Abriu outra busca pelo histórico (ou "Nova busca"): o campo e as opções acompanham.
  const [shownId, setShownId] = useState(entry?.id ?? null)
  if (shownId !== (entry?.id ?? null)) {
    setShownId(entry?.id ?? null)
    setQuery(entry?.query ?? '')
    if (entry) {
      setTopK(entry.topK)
      setRerank(entry.rerank)
    }
    setExpanded(new Set())
    setError(null)
  }
  const toggle = (id: string) =>
    setExpanded((cur) => {
      const next = new Set(cur)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })

  async function run(e: { preventDefault: () => void }) {
    e.preventDefault()
    const q = query.trim()
    if (!q) return
    setLoading(true)
    setError(null)
    try {
      const res = await api.search(kb.slug, q, +topK, rerank === 'auto' ? null : rerank === 'on')
      history.add({ query: q, topK, rerank, result: res })
    } catch (err) {
      setError(friendlyError(err))
    } finally {
      setLoading(false)
    }
  }

  const max = result?.results.reduce((m, h) => Math.max(m, h.score), 0) || 1

  const box = (
    <div className="composer">
      <form className="search-box" onSubmit={run} role="search">
        <div className="search-row">
          <Icon name="search-line" />
          <label htmlFor="q" className="sr-only">O que você procura?</label>
          <input id="q" placeholder={`Busque um assunto em ${kb.name}…`} value={query} onChange={(e) => setQuery(e.target.value)} autoFocus autoComplete="off" />
        </div>
        <div className="composer-bar">
          <ChipMenu up={!!result} icon="list-check-2" label="Quantidade de trechos" value={topK} onChange={setTopK} options={AMOUNTS} />
          <ChipMenu up={!!result} icon="sort-desc" label="Ordenação" value={rerank} onChange={setRerank} options={ORDER} />
          <span className="grow" />
          <button type="submit" className="send-btn" disabled={!query.trim() || loading} aria-label="Buscar" title="Buscar (Enter)">
            <Icon name={loading ? 'loader-4-line' : 'arrow-up-line'} className={loading ? 'spin' : ''} />
          </button>
        </div>
      </form>
    </div>
  )

  // Sem busca aberta: mesma tela inicial de Perguntar.
  if (!result) {
    return (
      <div className="chat empty">
        <div className="chat-empty">
          <h1 className="chat-greet">
            <Mascot size={64} className="greet-mascot" />
            O que você procura?
          </h1>
          {error && <Alert>{error}</Alert>}
          {box}
        </div>
      </div>
    )
  }

  return (
    <div className="chat">
      <div className="chat-scroll" key={entry?.id}>
        <div className="search-page">
          {result.results.length === 0 ? (
            <p className="search-empty">Nenhum trecho fala sobre “{searched}”.</p>
          ) : (
            <>
              <p className="search-meta">{plural(result.results.length, 'trecho', 'trechos')} para “{searched}”</p>
              <div className="hits">
                {result.results.map((h) => {
                  const lv = level(h.score, max)
                  return (
                    <article key={h.chunk_id} className="hit">
                      <div className="hit-head">
                        <Icon name="file-text-line" />
                        <b className="truncate">{docNames.nameOf(h.document_id, h.document_title)}</b>
                        {h.page != null && <span>· p. {h.page}</span>}
                        {h.section && <span className="truncate">· {h.section}</span>}
                        <span className="hit-score" title={`${LEVEL[lv]} (pontuação ${h.score.toFixed(4)})`}>
                          <span className="bars" aria-hidden="true">
                            {[1, 2, 3, 4].map((n) => <span key={n} className={n <= lv ? 'on' : ''} />)}
                          </span>
                          <span className="sr-only">{LEVEL[lv]}</span>
                        </span>
                      </div>
                      <p className={expanded.has(h.chunk_id) ? 'open' : undefined}>
                        {highlightParts(cleanText(h.text), searched).map((p, i) => (p.hit ? <mark key={i}>{p.t}</mark> : <span key={i}>{p.t}</span>))}
                      </p>
                      {h.text.length > 380 && (
                        <button type="button" className="link-btn more" onClick={() => toggle(h.chunk_id)} aria-expanded={expanded.has(h.chunk_id)}>
                          {expanded.has(h.chunk_id) ? 'Mostrar menos' : 'Ver trecho completo'}
                        </button>
                      )}
                    </article>
                  )
                })}
              </div>
            </>
          )}
        </div>
      </div>
      {error && <div className="composer-alert"><Alert>{error}</Alert></div>}
      {box}
    </div>
  )
}
