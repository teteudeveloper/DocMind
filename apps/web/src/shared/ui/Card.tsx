import { type ReactNode } from 'react'
import { Icon } from './Icon'

export function Card({ children, className = '' }: { children: ReactNode; className?: string }) {
  return <section className={`card ${className}`}>{children}</section>
}

export function CardHead({ icon, title, children }: { icon?: string; title: ReactNode; children?: ReactNode }) {
  return (
    <header className="card-head">
      <div className="grow">
        <h2>{icon && <Icon name={icon} />}{title}</h2>
      </div>
      {children && <div className="row wrap">{children}</div>}
    </header>
  )
}
