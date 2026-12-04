import { type ReactNode } from 'react'
import { Icon } from './Icon'

export type Tone = 'brand' | 'success' | 'warning' | 'danger' | 'info' | 'neutral'

export function Badge({ tone = 'neutral', icon, children, spin }: { tone?: Tone; icon?: string; children: ReactNode; spin?: boolean }) {
  return (
    <span className={tone === 'neutral' ? 'badge' : `badge ${tone}`}>
      {icon && <Icon name={icon} className={spin ? 'spin' : ''} />}
      {children}
    </span>
  )
}
