import { useState } from 'react'
import { Icon } from '../../shared/ui'
import { useChats, useSearches } from './historyStore'

const DAY = 86_400_000

function groupOf(at: number) {
  const today = new Date()
  today.setHours(0, 0, 0, 0)
  const start = today.getTime()
  if (at >= start) return 'Hoje'
  if (at >= start - DAY) return 'Ontem'
  if (at >= start - 6 * DAY) return 'Últimos 7 dias'
  return 'Mais antigas'
}

// Lista "Recentes" da barra lateral: conversas em Perguntar, buscas em Buscar trechos.
export default function HistoryList({ slug, kind, onPick }: { slug: string; kind: 'chat' | 'search'; onPick: () => void }) {
  const chats = useChats(slug)
  const searches = useSearches(slug)
  const [editing, setEditing] = useState<string | null>(null)
  const [draft, setDraft] = useState('')
  const isChat = kind === 'chat'
  const store = isChat ? chats : searches
  const items = isChat
    ? chats.list.map((c) => ({ id: c.id, title: c.title, at: c.updatedAt }))
    : searches.list.map((s) => ({ id: s.id, title: s.title ?? s.query, at: s.at }))

  const groups: { label: string; items: typeof items }[] = []
  for (const it of [...items].sort((a, b) => b.at - a.at)) {
    const label = groupOf(it.at)
    const g = groups[groups.length - 1]
    if (g?.label === label) g.items.push(it)
    else groups.push({ label, items: [it] })
  }

  const open = (id: string | null) => {
    store.select(id)
    onPick()
  }
  const commit = () => {
    if (editing && draft.trim()) store.rename(editing, draft)
    setEditing(null)
  }

  return (
    <div className="history">
      <button className="nav-link" onClick={() => open(null)} title={isChat ? 'Nova conversa' : 'Nova busca'}>
        <Icon name={isChat ? 'chat-new-line' : 'search-2-line'} />
        <span className="nav-text">{isChat ? 'Nova conversa' : 'Nova busca'}</span>
      </button>
      {groups.map((g) => (
        <div key={g.label} className="history-group">
          <div className="side-label">{g.label}</div>
          {g.items.map((it) =>
            editing === it.id ? (
              <input
                name="title"
                key={it.id}
                className="history-edit"
                aria-label={isChat ? 'Novo nome da conversa' : 'Novo nome da busca'}
                value={draft}
                maxLength={80}
                autoFocus
                onFocus={(e) => e.target.select()}
                onChange={(e) => setDraft(e.target.value)}
                onBlur={commit}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') commit()
                  if (e.key === 'Escape') setEditing(null)
                }}
              />
            ) : (
              <div key={it.id} className="history-item" aria-current={it.id === store.activeId ? 'true' : undefined}>
                <button className="history-open" onClick={() => open(it.id)} title={it.title}>
                  <span className="truncate">{it.title}</span>
                </button>
                <button
                  className="history-act"
                  onClick={() => {
                    setDraft(it.title)
                    setEditing(it.id)
                  }}
                  aria-label={`Renomear “${it.title}”`}
                  title="Renomear"
                >
                  <Icon name="pencil-line" />
                </button>
                <button className="history-act del" onClick={() => store.remove(it.id)} aria-label={`Apagar “${it.title}”`} title="Apagar">
                  <Icon name="delete-bin-6-line" />
                </button>
              </div>
            ),
          )}
        </div>
      ))}
    </div>
  )
}
