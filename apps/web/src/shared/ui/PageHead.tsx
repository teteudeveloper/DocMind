import { type ReactNode } from 'react'

export function PageHead({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="page-head">
      <div>
        <h1>{title}</h1>
      </div>
      {children && <div className="row wrap">{children}</div>}
    </div>
  )
}
