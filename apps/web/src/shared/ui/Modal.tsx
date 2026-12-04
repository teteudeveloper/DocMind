import { useEffect, useId, useRef, type ReactNode } from 'react'
import { Icon } from './Icon'

export function Modal({
  title, icon, tone, onClose, children, footer, size,
}: { title: ReactNode; icon?: string; tone?: 'danger'; onClose: () => void; children: ReactNode; footer?: ReactNode; size?: 'lg' }) {
  const ref = useRef<HTMLDivElement>(null)
  const titleId = useId()
  const closeRef = useRef(onClose)
  closeRef.current = onClose
  // Só na abertura: foca o primeiro campo e devolve o foco ao fechar.
  useEffect(() => {
    const prev = document.activeElement as HTMLElement | null
    ref.current?.querySelector<HTMLElement>('[autofocus], input, textarea, select, .btn-primary, .btn-danger')?.focus()
    const h = (e: KeyboardEvent) => e.key === 'Escape' && closeRef.current()
    window.addEventListener('keydown', h)
    return () => {
      window.removeEventListener('keydown', h)
      prev?.focus?.()
    }
  }, [])
  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div ref={ref} className={size ? `modal ${size}` : 'modal'} role="dialog" aria-modal="true" aria-labelledby={titleId}>
        <header className="modal-head">
          <h2 id={titleId} className={tone}>{icon && <Icon name={icon} />}<span className="truncate">{title}</span></h2>
          <button className="icon-btn" onClick={onClose} aria-label="Fechar" title="Fechar"><Icon name="close-line" /></button>
        </header>
        <div className="modal-body">{children}</div>
        {footer && <footer className="modal-foot">{footer}</footer>}
      </div>
    </div>
  )
}
