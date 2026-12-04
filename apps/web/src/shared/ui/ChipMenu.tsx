import { useCallback, useState } from 'react'
import { Icon, useDismiss } from './index'

export interface ChipOption {
  value: string
  label: string
  hint?: string
}

/** Seletor compacto em formato de "chip": mostra o valor atual e abre um menu com as opções. */
export default function ChipMenu({ icon, label, value, onChange, options, up = false }: {
  icon: string
  label: string
  value: string
  onChange: (v: string) => void
  options: ChipOption[]
  /** Abre o menu para cima (ex.: na caixa de pergunta, no rodapé). */
  up?: boolean
}) {
  const [open, setOpen] = useState(false)
  const close = useCallback(() => setOpen(false), [])
  const ref = useDismiss(open, close)
  const current = options.find((o) => o.value === value) ?? options[0]
  return (
    <div className="chip-menu" ref={ref}>
      <button type="button" className={open ? 'chip open' : 'chip'} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen((v) => !v)} title={label}>
        <Icon name={icon} />
        <span>{current.label}</span>
        <Icon name="arrow-down-s-line" className="chev" />
      </button>
      {open && (
        <div className={up ? 'menu chip-list up' : 'menu chip-list'} role="menu" aria-label={label}>
          <div className="menu-title">{label}</div>
          {options.map((o) => (
            <button
              key={o.value}
              type="button"
              role="menuitemradio"
              aria-checked={o.value === value}
              className="menu-item"
              onClick={() => {
                onChange(o.value)
                close()
              }}
            >
              <span className="grow">
                {o.label}
                {o.hint && <small className="menu-hint">{o.hint}</small>}
              </span>
              {o.value === value && <Icon name="check-line" />}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
