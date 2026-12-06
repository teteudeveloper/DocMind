import { load, save, useKey } from '../../shared/lib/localStore'
import type { Citation, SearchHit, SearchOut } from '../../shared/api/types'

// Histórico local (neste navegador) de conversas e buscas, por pasta.
// Store único sobre o localStorage: a barra lateral e as páginas enxergam a mesma lista.

export interface ChatMessage {
  role: 'user' | 'assistant'
  text: string
  citations?: Citation[]
  grounded?: boolean
  details?: string
  error?: string
  stopped?: boolean
  /** Trechos achados pela busca quando o modelo não conseguiu responder. */
  related?: SearchHit[]
  /** Refazendo a pergunta de outras formas depois de um "não encontrei". */
  retrying?: boolean
  firstAnswer?: string
}

export interface Conversation {
  id: string
  title: string
  updatedAt: number
  messages: ChatMessage[]
}

export interface SavedSearch {
  id: string
  query: string
  /** Nome dado pelo usuário no histórico; sem ele, mostra a própria busca. */
  title?: string
  topK: string
  rerank: string
  at: number
  result: SearchOut
}

const MAX_CHATS = 50
const MAX_SEARCHES = 20
const NONE: never[] = []

const newId = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 8)

export function titleOf(text: string) {
  const t = text.trim().replace(/\s+/g, ' ')
  return t.length > 60 ? `${t.slice(0, 60).trimEnd()}…` : t || 'Conversa'
}

// A versão anterior guardava uma única conversa por pasta: vira o primeiro item do histórico.
function migrate(slug: string) {
  const key = `docmind.chats.${slug}`
  if (localStorage.getItem(key) != null) return
  try {
    const old = JSON.parse(localStorage.getItem(`docmind.chat.${slug}`) || '[]') as ChatMessage[]
    if (!old.length) return
    const first = old.find((m) => m.role === 'user')?.text ?? ''
    const list: Conversation[] = [{ id: newId(), title: titleOf(first), updatedAt: Date.now(), messages: old }]
    save(key, list)
  } catch {
    // sem conversa antiga legível
  }
}

export function useChats(slug: string) {
  const key = `docmind.chats.${slug}`
  const activeKey = `docmind.chatActive.${slug}`
  migrate(slug)
  const list = useKey<Conversation[]>(key, NONE)
  const activeId = useKey<string | null>(activeKey, null)
  const active = list.find((c) => c.id === activeId) ?? null

  return {
    list,
    active,
    activeId: active?.id ?? null,
    select: (id: string | null) => save(activeKey, id),
    remove: (id: string) => {
      save(key, load<Conversation[]>(key, NONE).filter((c) => c.id !== id))
      if (load(activeKey, null) === id) save(activeKey, null)
    },
    /** Conversa aberta; se não houver, cria uma com o título da pergunta. */
    ensure: (question: string) => {
      const all = load<Conversation[]>(key, NONE)
      const cur = load<string | null>(activeKey, null)
      if (cur && all.some((c) => c.id === cur)) return cur
      const conv: Conversation = { id: newId(), title: titleOf(question), updatedAt: Date.now(), messages: [] }
      save(key, [conv, ...all].slice(0, MAX_CHATS))
      save(activeKey, conv.id)
      return conv.id
    },
    rename: (id: string, title: string) => {
      const t = title.trim().replace(/\s+/g, ' ')
      if (t) save(key, load<Conversation[]>(key, NONE).map((c) => (c.id === id ? { ...c, title: t } : c)))
    },
    update: (id: string, fn: (messages: ChatMessage[]) => ChatMessage[]) => {
      const all = load<Conversation[]>(key, NONE)
      const conv = all.find((c) => c.id === id)
      if (!conv) return // apagada no meio da resposta
      const next = { ...conv, messages: fn(conv.messages), updatedAt: Date.now() }
      save(key, [next, ...all.filter((c) => c !== conv)])
    },
  }
}

export function useSearches(slug: string) {
  const key = `docmind.searches.${slug}`
  const activeKey = `docmind.searchActive.${slug}`
  const list = useKey<SavedSearch[]>(key, NONE)
  const activeId = useKey<string | null>(activeKey, null)
  const active = list.find((s) => s.id === activeId) ?? null

  return {
    list,
    active,
    activeId: active?.id ?? null,
    select: (id: string | null) => save(activeKey, id),
    remove: (id: string) => {
      save(key, load<SavedSearch[]>(key, NONE).filter((s) => s.id !== id))
      if (load(activeKey, null) === id) save(activeKey, null)
    },
    rename: (id: string, title: string) => {
      const t = title.trim().replace(/\s+/g, ' ')
      if (t) save(key, load<SavedSearch[]>(key, NONE).map((s) => (s.id === id ? { ...s, title: t } : s)))
    },
    /** Guarda a busca (a mesma pergunta repetida substitui a anterior) e a deixa aberta. */
    add: (entry: Omit<SavedSearch, 'id' | 'at'>) => {
      const same = entry.query.trim().toLowerCase()
      const item: SavedSearch = { ...entry, id: newId(), at: Date.now() }
      const rest = load<SavedSearch[]>(key, NONE).filter((s) => s.query.trim().toLowerCase() !== same)
      save(key, [item, ...rest].slice(0, MAX_SEARCHES))
      save(activeKey, item.id)
    },
  }
}
