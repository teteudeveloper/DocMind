import { type ReactNode } from 'react'
import { Icon } from './Icon'

export function Alert({ tone = 'danger', title, children, action }: { tone?: 'danger' | 'success' | 'info' | 'warning'; title?: string; children?: ReactNode; action?: ReactNode }) {
  const icon = { danger: 'error-warning-line', success: 'checkbox-circle-line', info: 'information-line', warning: 'alert-line' }[tone]
  return (
    <div className={`alert ${tone}`} role={tone === 'danger' ? 'alert' : 'status'}>
      <Icon name={icon} />
      <div className="grow">
        {title && <b>{title} </b>}
        {children}
      </div>
      {action}
    </div>
  )
}
