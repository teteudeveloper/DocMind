import { useCallback, useState } from 'react'
import { Icon, useDismiss } from '../../shared/ui'
import type { ThemeMode } from '../../shared/hooks/useTheme'

export const THEME_OPTIONS: { value: ThemeMode; label: string; icon: string }[] = [
  { value: 'light', label: 'Claro', icon: 'sun-line' },
  { value: 'dark', label: 'Escuro', icon: 'moon-line' },
  { value: 'system', label: 'Automático', icon: 'computer-line' },
]

export default function ThemeMenu({ mode, onChange }: { mode: ThemeMode; onChange: (m: ThemeMode) => void }) {
  const [open, setOpen] = useState(false)
  const close = useCallback(() => setOpen(false), [])
  const ref = useDismiss(open, close)
  const current = THEME_OPTIONS.find((o) => o.value === mode)!
  return (
    <div className="menu-wrap" ref={ref}>
      <button
        className="icon-btn"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={`Tema: ${current.label}. Alterar tema`}
        title="Alterar tema"
        onClick={() => setOpen((v) => !v)}
      >
        <Icon name={current.icon} />
      </button>
      {open && (
        <div className="menu" role="menu">
          {THEME_OPTIONS.map((o) => (
            <button
              key={o.value}
              className="menu-item"
              role="menuitemradio"
              aria-checked={o.value === mode}
              onClick={() => {
                onChange(o.value)
                close()
              }}
            >
              <Icon name={o.icon} />
              {o.label}
              {o.value === mode && <Icon name="check-line" className="end" />}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
