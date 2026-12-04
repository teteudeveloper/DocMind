import { useCallback, useState } from 'react'
import { Icon, useDismiss } from '../../shared/ui'
import { plural } from '../../shared/lib/format'
import type { KnowledgeBase } from '../../shared/api/types'
import HistoryList from '../../features/history/HistoryList'
import Mascot from '../../shared/ui/Mascot'

export type Section = 'chat' | 'docs' | 'search' | 'settings'

export const SECTIONS: { id: Section; label: string; icon: string; description: string }[] = [
  { id: 'chat', label: 'Perguntar', icon: 'chat-smile-3-line', description: 'Converse com seus documentos' },
  { id: 'docs', label: 'Documentos', icon: 'file-copy-2-line', description: 'Envie e organize arquivos' },
  { id: 'search', label: 'Buscar trechos', icon: 'search-line', description: 'Encontre partes dos documentos' },
  { id: 'settings', label: 'Configurações', icon: 'settings-3-line', description: 'Aparência, conexão e uso' },
]

interface Props {
  kbs: KnowledgeBase[]
  kb: KnowledgeBase | null
  section: Section
  status: 'ok' | 'err' | 'idle'
  collapsed: boolean
  onToggleCollapse: () => void
  onSelectKb: (slug: string) => void
  onSection: (s: Section) => void
  onCreateKb: () => void
}

function FolderSwitcher({ kbs, kb, collapsed, onSelectKb, onCreateKb }: Pick<Props, 'kbs' | 'kb' | 'collapsed' | 'onSelectKb' | 'onCreateKb'>) {
  const [open, setOpen] = useState(false)
  const close = useCallback(() => setOpen(false), [])
  const ref = useDismiss(open, close)
  return (
    <div className="folder-switch" ref={ref}>
      <button
        className="folder-btn"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={`Pasta atual: ${kb?.name ?? 'nenhuma'}. Trocar de pasta`}
        title={collapsed ? `Pasta: ${kb?.name ?? 'nenhuma'}` : undefined}
        onClick={() => setOpen((v) => !v)}
      >
        <span className="folder-ico"><Icon name="folder-3-fill" /></span>
        <span className="grow folder-text" style={{ minWidth: 0 }}>
          <b className="truncate" title={kb?.name}>{kb?.name ?? 'Nenhuma pasta'}</b>
        </span>
        <Icon name="expand-up-down-line" />
      </button>
      {open && (
        <div className="folder-menu" role="menu">
          {kbs.map((k) => (
            <button
              key={k.id}
              role="menuitemradio"
              aria-checked={k.id === kb?.id}
              className="menu-item"
              onClick={() => {
                onSelectKb(k.slug)
                close()
              }}
            >
              <Icon name={k.id === kb?.id ? 'folder-open-line' : 'folder-3-line'} />
              <span className="truncate grow">{k.name}</span>
              <span className="end">{plural(k.document_count, 'doc.', 'docs.')}</span>
            </button>
          ))}
          {kbs.length > 0 && <div className="menu-sep" />}
          <button
            className="menu-item"
            role="menuitem"
            onClick={() => {
              close()
              onCreateKb()
            }}
          >
            <Icon name="folder-add-line" />
            Criar nova pasta
          </button>
        </div>
      )}
    </div>
  )
}

export default function Sidebar({ kbs, kb, section, status, collapsed, onToggleCollapse, onSelectKb, onSection, onCreateKb }: Props) {
  const statusText = status === 'ok' ? 'Conectado ao servidor' : status === 'err' ? 'Sem conexão com o servidor' : 'Não configurado'
  return (
    <aside className="sidebar" aria-label="Menu principal">
      <div className="brand">
        <span className="brand-mark mascot"><Mascot size={36} /></span>
        <span className="brand-text">
          <b>DocMind</b>
        </span>
        <button
          className="icon-btn collapse-btn"
          onClick={onToggleCollapse}
          aria-label={collapsed ? 'Expandir menu lateral' : 'Recolher menu lateral'}
          aria-expanded={!collapsed}
          title={collapsed ? 'Expandir menu' : 'Recolher menu'}
        >
          <Icon name={collapsed ? 'sidebar-unfold-line' : 'sidebar-fold-line'} />
        </button>
      </div>

      <div className="sidebar-body">
        {status === 'ok' && (
          <div>
            <div className="side-label">Pasta</div>
            <FolderSwitcher kbs={kbs} kb={kb} collapsed={collapsed} onSelectKb={onSelectKb} onCreateKb={onCreateKb} />
          </div>
        )}
        <nav className="nav" aria-label="Seções">
          <div className="side-label">Menu</div>
          {SECTIONS.map((s) => (
            <button
              key={s.id}
              className="nav-link"
              aria-current={section === s.id ? 'page' : undefined}
              aria-label={collapsed ? s.label : undefined}
              title={collapsed ? s.label : undefined}
              disabled={s.id !== 'settings' && !kb}
              onClick={() => onSection(s.id)}
            >
              <Icon name={s.icon} />
              <span className="nav-text">{s.label}</span>
            </button>
          ))}
        </nav>
        {status === 'ok' && kb && (section === 'chat' || section === 'search') && (
          <HistoryList key={`${kb.slug}-${section}`} slug={kb.slug} kind={section} onPick={() => onSection(section)} />
        )}
      </div>

      <div className="sidebar-foot" role="status" title={collapsed ? statusText : undefined}>
        <span className={`status-dot ${status === 'idle' ? '' : status}`} />
        <span className="foot-text">{statusText}</span>
      </div>
    </aside>
  )
}
