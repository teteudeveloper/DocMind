import { useEffect, useRef, useState } from 'react'
import type { Api } from '../../shared/api/client'
import { cleanText } from '../../shared/lib/text'
import { friendlyError } from '../../shared/lib/errors'
import { plural } from '../../shared/lib/format'
import { useStored } from '../../shared/hooks/useStored'
import type { AnswerOut, KnowledgeBase, SearchHit } from '../../shared/api/types'
import { Alert, Button, Icon } from '../../shared/ui'
import ChipMenu from '../../shared/ui/ChipMenu'
import Mascot from '../../shared/ui/Mascot'
import RichText from './RichText'
import { useToast } from '../../shared/ui/Toast'
import { useChats, type ChatMessage } from '../history/historyStore'
import { useDocNames } from '../documents/useDocNames'

// Inícios de pergunta: preenchem o campo para o usuário completar.
const STARTERS = [
  { icon: 'question-answer-line', title: 'Tirar uma dúvida', text: 'O que o documento diz sobre ' },
  { icon: 'list-check-3', title: 'Listar pontos', text: 'Liste os principais pontos sobre ' },
  { icon: 'calendar-check-line', title: 'Prazos e valores', text: 'Qual é o prazo de ' },
]

const DEPTHS = [
  { value: '', label: 'Automática', hint: 'Recomendada — o servidor escolhe quanto ler' },
  { value: '3', label: 'Direta', hint: 'Respostas curtas, como um prazo ou um valor' },
  { value: '8', label: 'Equilibrada', hint: 'Boa para a maioria das perguntas' },
  { value: '16', label: 'Detalhada', hint: 'Resumos, listas e comparações — mais lenta' },
]
const LANGUAGES = [
  { value: '', label: 'Automático', hint: 'Responde no idioma em que você perguntar' },
  { value: 'pt-BR', label: 'Português', hint: 'Sempre em português, mesmo com textos em inglês' },
  { value: 'en', label: 'Inglês', hint: 'Always in English' },
]

type Message = ChatMessage

// Resolve com a primeira resposta que tiver fonte; null se nenhuma tiver.
function firstGrounded(list: Promise<AnswerOut>[]): Promise<AnswerOut | null> {
  return new Promise((resolve) => {
    let left = list.length
    if (!left) resolve(null)
    for (const p of list) {
      p.then(
        (a) => {
          if (a.grounded) resolve(a)
          else if (--left === 0) resolve(null)
        },
        () => {
          if (--left === 0) resolve(null)
        },
      )
    }
  })
}

// O modelo do servidor costuma recusar perguntas abertas ("quem é o profeta?", "liste…", "resumo")
// mesmo com o trecho certo em mãos. Estas reformulações, testadas no servidor real, fazem ele responder.
function rephrasings(q: string, topTitle?: string): string[] {
  const doc = topTitle ? ` (documento: ${topTitle})` : ''
  const list = [
    `Usando os trechos fornecidos, resuma o que eles dizem para responder: ${q}${doc}`,
    `Liste o que os trechos fornecidos dizem sobre: ${q}${doc}`,
  ]
  if (doc) list.push(`Liste o que os trechos fornecidos dizem sobre: ${q}`)
  return list
}

// Quando o modelo responde "não encontrei", busca os trechos mais parecidos para mostrar ao usuário.
async function findRelated(api: Api, slug: string, q: string): Promise<SearchHit[]> {
  try {
    const { results } = await api.search(slug, q, 5, null)
    const max = results[0]?.score ?? 0
    return results.filter((h) => h.score >= max * 0.6).slice(0, 3)
  } catch {
    return []
  }
}

export default function ChatPage({ api, kb, onGoDocs }: { api: Api; kb: KnowledgeBase; onGoDocs: () => void }) {
  const toast = useToast()
  const chat = useChats(kb.slug)
  const docNames = useDocNames(kb.slug)
  const messages = chat.active?.messages ?? []
  // Conversa que está recebendo a resposta em andamento (não muda se o usuário trocar de conversa).
  const convRef = useRef<string | null>(null)
  const setMessages = (fn: (l: Message[]) => Message[]) => {
    if (convRef.current) chat.update(convRef.current, fn)
  }
  const [question, setQuestion] = useState('')
  const live = true
  const [language, setLanguage] = useStored('vrag.lang', '')
  const [depth, setDepth] = useStored('vrag.topk', '')
  const [loading, setLoading] = useState(false)
  const abortRef = useRef<AbortController | null>(null)
  const scrollRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLTextAreaElement>(null)

  // Rolagem suave só quando entra mensagem nova; durante a escrita acompanha sem animação,
  // e só se o usuário já estiver perto do fim (não "puxa" a tela de quem está lendo acima).
  const count = messages.length
  useEffect(() => {
    scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight, behavior: 'smooth' })
  }, [count])
  const lastText = messages[count - 1]?.text
  useEffect(() => {
    const el = scrollRef.current
    if (el && el.scrollHeight - el.scrollTop - el.clientHeight < 160) el.scrollTop = el.scrollHeight
  }, [lastText])
  useEffect(() => () => abortRef.current?.abort(), [])
  // Trocou de conversa no histórico durante uma resposta: interrompe a que estava em andamento.
  useEffect(() => {
    if (abortRef.current && convRef.current !== chat.activeId) abortRef.current.abort()
  }, [chat.activeId])

  const patchLast = (patch: Partial<Message> | ((m: Message) => Partial<Message>)) =>
    setMessages((list) => {
      const copy = [...list]
      const last = copy[copy.length - 1]
      copy[copy.length - 1] = { ...last, ...(typeof patch === 'function' ? patch(last) : patch) }
      return copy
    })

  async function ask(text?: string) {
    const q = (text ?? question).trim()
    if (!q || loading) return
    setQuestion('')
    if (inputRef.current) inputRef.current.style.height = 'auto'
    setLoading(true)
    convRef.current = chat.ensure(q)
    setMessages((l) => [...l, { role: 'user', text: q }, { role: 'assistant', text: '' }])
    const body = { question: q, top_k: depth ? +depth : null, language: language || null }
    const details = (a: { model: string; usage: { input_tokens: number; output_tokens: number } }) =>
      `Modelo ${a.model} · ${a.usage.input_tokens} tokens de entrada, ${a.usage.output_tokens} de saída`
    let grounded: boolean | undefined
    // A busca de trechos (rápida) já sai junto com a pergunta, caso precise da segunda chance.
    const relatedP = findRelated(api, kb.slug, q)
    const ctrl = new AbortController()
    abortRef.current = ctrl
    try {
      if (live) {
        await api.queryStream(kb.slug, body, {
          onDelta: (t) => patchLast((m) => ({ text: m.text + t })),
          onReplace: (t) => patchLast({ text: t }),
          onCitations: (c) => patchLast({ citations: c }),
          onDone: (a) => {
            grounded = a.grounded
            patchLast({ text: a.answer, grounded: a.grounded, details: details(a) })
          },
        }, ctrl.signal)
      } else {
        const a = await api.query(kb.slug, body.question, body.top_k, body.language)
        grounded = a.grounded
        patchLast({ text: a.answer, citations: a.citations, grounded: a.grounded, details: details(a) })
      }
      if (grounded === false) {
        // Segunda chance: refaz a pergunta de outras formas, todas ao mesmo tempo,
        // e fica com a primeira que vier com fonte (as demais são canceladas).
        patchLast((m) => ({ retrying: true, firstAnswer: m.text, text: '', citations: undefined, grounded: undefined }))
        const related = await relatedP
        const alts = rephrasings(q, related[0]?.document_title)
        const ctrls = alts.map(() => new AbortController())
        const stopAll = () => ctrls.forEach((c) => c.abort())
        ctrl.signal.addEventListener('abort', stopAll)
        const best = await firstGrounded(alts.map((alt, k) => api.query(kb.slug, alt, body.top_k, body.language, ctrls[k].signal)))
        stopAll()
        if (ctrl.signal.aborted) throw new DOMException('Interrompido', 'AbortError')
        if (best) {
          patchLast({ retrying: false, text: best.answer, citations: best.citations, grounded: true, details: details(best) })
          return
        }
        patchLast((m) => ({ retrying: false, text: m.firstAnswer ?? 'Não encontrei essa informação nas fontes disponíveis.', grounded: false, related }))
      }
    } catch (err) {
      if ((err as Error).name === 'AbortError') patchLast({ stopped: true, retrying: false })
      else patchLast({ error: friendlyError(err) })
    } finally {
      abortRef.current = null
      setLoading(false)
      inputRef.current?.focus()
    }
  }

  function retry(i: number) {
    const q = messages[i - 1]?.text
    if (!q) return
    convRef.current = chat.activeId
    setMessages((l) => l.slice(0, i - 1))
    setTimeout(() => ask(q), 0)
  }

  const empty = messages.length === 0

  // Leva até a fonte citada e a destaca por um instante.
  function showSource(msg: number, n: number) {
    const el = document.getElementById(`src-${msg}-${n}`)
    if (!el) return
    el.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
    el.classList.remove('flash')
    void el.offsetWidth
    el.classList.add('flash')
  }

  function fill(text: string) {
    setQuestion(text)
    requestAnimationFrame(() => {
      const ta = inputRef.current
      if (!ta) return
      ta.focus()
      ta.setSelectionRange(text.length, text.length)
    })
  }

  const busyLast = (i: number) => loading && i === messages.length - 1
  // Enquanto escreve, esconde um "Não encontrei…" provisório: ele pode ser trocado pela nova tentativa.
  const NOT_FOUND = 'não encontrei essa informação'
  const provisional = (m: Message, i: number) => {
    const t = m.text.trim().toLowerCase()
    return busyLast(i) && (NOT_FOUND.startsWith(t) || t.startsWith('não encontrei'))
  }

  const composer = (
      <form
        className="composer"
        onSubmit={(e) => {
          e.preventDefault()
          ask()
        }}
      >
        <div className="composer-box">
          <label htmlFor="question" className="sr-only">Sua pergunta</label>
          <textarea
            id="question"
            ref={inputRef}
            rows={1}
            placeholder={`Pergunte sobre ${kb.name}…`}
            value={question}
            autoFocus
            onChange={(e) => {
              setQuestion(e.target.value)
              e.target.style.height = 'auto'
              e.target.style.height = `${e.target.scrollHeight}px`
            }}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault()
                ask()
              }
            }}
          />
          <div className="composer-bar">
            <ChipMenu up icon="stack-line" label="Nível de detalhe" value={depth} onChange={setDepth} options={DEPTHS} />
            <ChipMenu up icon="translate-2" label="Idioma da resposta" value={language} onChange={setLanguage} options={LANGUAGES} />
            <span className="grow" />
            {loading ? (
              <button type="button" className="send-btn stop" onClick={() => abortRef.current?.abort()} aria-label="Parar" title="Parar">
                <Icon name="stop-fill" />
              </button>
            ) : (
              <button type="submit" className="send-btn" disabled={!question.trim()} aria-label="Perguntar" title="Perguntar (Enter)">
                <Icon name="arrow-up-line" />
              </button>
            )}
          </div>
        </div>
      </form>
  )

  return (
    <div className={empty ? 'chat empty' : 'chat'}>
      {empty ? (
        <div className="chat-empty">
          <h1 className="chat-greet">
            <Mascot size={64} className="greet-mascot" />
            O que você quer saber?
          </h1>
          {kb.document_count === 0 && (
            <Alert tone="warning" title="Esta pasta ainda não tem documentos." action={<Button size="sm" variant="primary" icon="upload-2-line" onClick={onGoDocs}>Enviar documentos</Button>}>
              Envie arquivos primeiro para que eu possa responder.
            </Alert>
          )}
          {composer}
          {kb.document_count > 0 && (
            <div className="starters">
              {STARTERS.map((s) => (
                <button key={s.text} type="button" className="starter" onClick={() => fill(s.text)}>
                  <Icon name={s.icon} />
                  {s.title}
                </button>
              ))}
            </div>
          )}
        </div>
      ) : (
        <>
      <div className="chat-scroll" ref={scrollRef} aria-live="polite">
        <div className="chat-inner">
          {messages.map((m, i) =>
              m.role === 'user' ? (
                <div key={i} className="msg user">
                  <span className="sr-only">Você perguntou:</span>
                  <div className="bubble">{m.text}</div>
                </div>
              ) : (
                <div key={i} className="msg assistant">
                  <div className="msg-body">
                    <span className="sr-only">Resposta:</span>
                    {m.text && !provisional(m, i) ? (
                      <div className={m.grounded === false ? 'answer muted-answer' : 'answer'}>
                        <RichText text={m.text} onCite={(n) => showSource(i, n)} />
                      </div>
                    ) : busyLast(i) ? (
                      <div className="thinking" role="status">
                        <span className="thinking-text">Pensando…</span>
                      </div>
                    ) : null}

                    {m.stopped && <div className="small muted">Resposta interrompida.</div>}
                    {m.error && (
                      <Alert action={<Button size="sm" icon="refresh-line" onClick={() => retry(i)}>Tentar de novo</Button>}>{m.error}</Alert>
                    )}

                    {m.related && m.related.length > 0 && (
                      <div className="sources">
                        <div className="sources-title"><Icon name="file-search-line" />Trechos que parecem tratar do assunto</div>
                        <div className="related-list">
                          {m.related.map((h) => (
                            <article key={h.chunk_id} className="related">
                              <div className="related-head">
                                <Icon name="file-text-line" />
                                <b className="truncate">{docNames.nameOf(h.document_id, h.document_title)}</b>
                                {h.page != null && <span className="muted">· pág. {h.page}</span>}
                              </div>
                              <p>{cleanText(h.text.length > 420 ? `${h.text.slice(0, 420)}…` : h.text)}</p>
                            </article>
                          ))}
                        </div>
                      </div>
                    )}

                    {m.citations && m.citations.length > 0 && !busyLast(i) && (
                      <div className="sources">
                        <div className="sources-title"><Icon name="book-open-line" />Fontes</div>
                        <div className="source-grid">
                          {m.citations.map((c) => (
                            <div key={`${c.index}-${c.chunk_id}`} id={`src-${i}-${c.index}`} className="source-card" title={docNames.nameOf(c.document_id, c.document_title)}>
                              <span className="source-num">{c.index}</span>
                              <span className="grow" style={{ minWidth: 0 }}>
                                <b className="truncate">{docNames.nameOf(c.document_id, c.document_title)}{c.page != null && <span className="muted"> · p. {c.page}</span>}</b>
                              </span>
                            </div>
                          ))}
                        </div>
                      </div>
                    )}

                    {m.text && !busyLast(i) && (
                      <div className="msg-tools">
                        <button
                          type="button"
                          className="icon-btn sm"
                          aria-label="Copiar resposta"
                          title="Copiar"
                          onClick={() => navigator.clipboard?.writeText(m.text).then(() => toast('success', 'Resposta copiada.'), () => toast('error', 'Não foi possível copiar.'))}
                        >
                          <Icon name="file-copy-line" />
                        </button>
                        <button type="button" className="icon-btn sm" aria-label="Perguntar de novo" title="Perguntar de novo" onClick={() => retry(i)} disabled={loading}>
                          <Icon name="refresh-line" />
                        </button>
                        {m.grounded === true && <span className="answer-meta ok"><Icon name="shield-check-line" />{plural(m.citations?.length || 1, 'fonte', 'fontes')}</span>}
                        {m.grounded === false && <span className="answer-meta warn"><Icon name="error-warning-line" />Fora dos documentos</span>}
                      </div>
                    )}
                  </div>
                </div>
              ),
            )}
        </div>
      </div>
      {composer}
        </>
      )}
    </div>
  )
}
