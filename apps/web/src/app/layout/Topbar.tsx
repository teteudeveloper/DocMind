import { Icon } from '../../shared/ui'
import ThemeMenu from './ThemeMenu'
import type { Preferences } from '../../shared/hooks/useTheme'

export default function Topbar({ title, folder, prefs, onMenu }: { title: string; folder?: string; prefs: Preferences; onMenu: () => void }) {
  return (
    <header className="topbar">
      <button className="icon-btn menu-btn" onClick={onMenu} aria-label="Abrir menu">
        <Icon name="menu-line" />
      </button>
      <nav className="crumbs" aria-label="Você está em">
        {folder && (
          <>
            <span className="crumb-folder"><Icon name="folder-3-fill" /><span className="truncate">{folder}</span></span>
            <Icon name="arrow-right-s-line" className="sep" />
          </>
        )}
        <b aria-current="page">{title}</b>
      </nav>
      <div className="topbar-actions">
        <a
          className="icon-btn"
          href="https://github.com/teteudeveloper/DocMind"
          target="_blank"
          rel="noopener noreferrer"
          aria-label="Código do DocMind no GitHub (abre em nova aba)"
          title="Ver no GitHub"
        >
          <Icon name="github-fill" />
        </a>
        <ThemeMenu mode={prefs.mode} onChange={prefs.setMode} />
      </div>
    </header>
  )
}
