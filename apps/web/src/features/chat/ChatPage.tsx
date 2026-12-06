import { useEffect, useRef, useState } from 'react'
import type { Api } from '../../shared/api/client'
import type { AnswerOut, KnowledgeBase } from '../../shared/api/types'
import { friendlyError } from '../../shared/lib/errors'
import { useStored } from '../../shared/hooks/useStored'
import { Alert, Button, Icon } from '../../shared/ui'
import Mascot from '../../shared/ui/Mascot'
import { useChats, type ChatMessage } from '../history/historyStore'
import { useDocNames } from '../documents/useDocNames'
import AssistantMessage from './AssistantMessage'
import Composer from './Composer'
import { findRelated, firstGrounded, rephrasings } from './answerFallback'
import { STARTERS } from './chatOptions'

const NOT_FOUND = 'não encontrei essa informação'

const details = (a: Pick<AnswerOut, 'model' | 'usage'>) =>
  `Modelo ${a.model} · ${a.usage.input_tokens} tokens de entrada, ${a.usage.output_tokens} de saída`

export default function ChatPage({ api, kb, onGoDocs }: { api: Api; kb: KnowledgeBase; onGoDocs: () => void }) {
  const chat = useChats(kb.slug)
  const docNames = useDocNames(kb.slug)
  const messages = chat.active?.messages ?? []
  // Conversa que está recebendo a resposta em andamento (não muda se o usuário trocar de conversa).
  const convRef = useRef<string | null>(null)
  const setMessages = (fn: (l: ChatMessage[]) => ChatMessage[]) => {
    if (convRef.current) chat.update(convRef.current, fn)
  }
  const [question, setQuestion] = useState('')
  const [language, setLanguage] = useStored('docmind.lang', '')
  const [depth, setDepth] = useStored('docmind.topk', '')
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

  const patchLast = (patch: Partial<ChatMessage> | ((m: ChatMessage) => Partial<ChatMessage>)) =>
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
    const topK = depth ? +depth : null
    const lang = language || null
    let grounded: boolean | undefined
    // A busca de trechos (rápida) já sai junto com a pergunta, caso precise da segunda chance.
    const relatedP = findRelated(api, kb.slug, q)
    const ctrl = new AbortController()
    abortRef.current = ctrl
    try {
      await api.queryStream(kb.slug, { question: q, top_k: topK, language: lang }, {
        onDelta: (t) => patchLast((m) => ({ text: m.text + t })),
        onReplace: (t) => patchLast({ text: t }),
        onCitations: (c) => patchLast({ citations: c }),
        onDone: (a) => {
          grounded = a.grounded
          patchLast({ text: a.answer, grounded: a.grounded, details: details(a) })
        },
      }, ctrl.signal)
      if (grounded === false) {
        // Segunda chance: refaz a pergunta de outras formas, todas ao mesmo tempo,
        // e fica com a primeira que vier com fonte (as demais são canceladas).
        patchLast((m) => ({ retrying: true, firstAnswer: m.text, text: '', citations: undefined, grounded: undefined }))
        const related = await relatedP
        const alts = rephrasings(q, related[0]?.document_title)
        const ctrls = alts.map(() => new AbortController())
        const stopAll = () => ctrls.forEach((c) => c.abort())
        ctrl.signal.addEventListener('abort', stopAll)
        const best = await firstGrounded(alts.map((alt, k) => api.query(kb.slug, alt, topK, lang, ctrls[k].signal)))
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

  function fill(text: string) {
    setQuestion(text)
    requestAnimationFrame(() => {
      const ta = inputRef.current
      if (!ta) return
      ta.focus()
      ta.setSelectionRange(text.length, text.length)
    })
  }

  const writing = (i: number) => loading && i === messages.length - 1
  // Enquanto escreve, esconde um "Não encontrei…" provisório: ele pode ser trocado pela nova tentativa.
  const provisional = (m: ChatMessage, i: number) => {
    const t = m.text.trim().toLowerCase()
    return writing(i) && (NOT_FOUND.startsWith(t) || t.startsWith('não encontrei'))
  }

  const composer = (
    <Composer
      inputRef={inputRef}
      placeholder={`Pergunte sobre ${kb.name}…`}
      question={question}
      onQuestionChange={setQuestion}
      depth={depth}
      onDepthChange={setDepth}
      language={language}
      onLanguageChange={setLanguage}
      loading={loading}
      onSubmit={() => ask()}
      onStop={() => abortRef.current?.abort()}
    />
  )

  if (messages.length === 0) {
    return (
      <div className="chat empty">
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
      </div>
    )
  }

  return (
    <div className="chat">
      <div className="chat-scroll" ref={scrollRef} aria-live="polite">
        <div className="chat-inner">
          {messages.map((m, i) =>
            m.role === 'user' ? (
              <div key={i} className="msg user">
                <span className="sr-only">Você perguntou:</span>
                <div className="bubble">{m.text}</div>
              </div>
            ) : (
              <AssistantMessage
                key={i}
                message={m}
                index={i}
                writing={writing(i)}
                hideText={provisional(m, i)}
                disabled={loading}
                nameOf={docNames.nameOf}
                onRetry={() => retry(i)}
              />
            ),
          )}
        </div>
      </div>
      {composer}
    </div>
  )
}
