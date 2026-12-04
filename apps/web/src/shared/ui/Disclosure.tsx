import { useId, useState, type ReactNode } from 'react'
import { Icon } from './Icon'

export function Disclosure({ title, icon = 'equalizer-line', children, defaultOpen = false }: { title: string; icon?: string; children: ReactNode; defaultOpen?: boolean }) {
  const [open, setOpen] = useState(defaultOpen)
  const id = useId()
  return (
    <div className="disclosure">
      <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen((v) => !v)}>
        <Icon name={icon} />
        {title}
        <Icon name="arrow-down-s-line" className="chev" />
      </button>
      {open && <div className="disclosure-body" id={id}>{children}</div>}
    </div>
  )
}
