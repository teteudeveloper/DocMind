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
        <ThemeMenu mode={prefs.mode} onChange={prefs.setMode} />
      </div>
    </header>
  )
}
