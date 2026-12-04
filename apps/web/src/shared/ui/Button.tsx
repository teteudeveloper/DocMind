import { type ButtonHTMLAttributes } from 'react'
import { Icon } from './Icon'

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: 'primary' | 'secondary' | 'ghost' | 'danger' | 'danger-ghost'
  size?: 'sm' | 'md' | 'lg'
  icon?: string
  iconRight?: string
  loading?: boolean
  block?: boolean
  /** Botão só com ícone: o texto vira rótulo acessível e dica. */
  iconOnly?: string
}

export function Button({
  variant = 'secondary', size = 'md', icon, iconRight, loading, block, iconOnly, children, className = '', disabled, type = 'button', ...rest
}: ButtonProps) {
  const cls = ['btn', variant !== 'secondary' && `btn-${variant}`, size !== 'md' && `btn-${size}`, iconOnly && 'btn-icon', block && 'btn-block', className]
    .filter(Boolean).join(' ')
  return (
    <button type={type} className={cls} disabled={disabled || loading} aria-label={iconOnly} title={iconOnly} aria-busy={loading || undefined} {...rest}>
      {loading ? <Icon name="loader-4-line" className="spin" /> : icon && <Icon name={icon} />}
      {children}
      {iconRight && !loading && <Icon name={iconRight} />}
    </button>
  )
}
