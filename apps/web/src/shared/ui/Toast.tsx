import { createContext, useCallback, useContext, useState, type ReactNode } from 'react'
import { Icon } from './index'

type Kind = 'success' | 'error' | 'info'
interface Toast { id: number; kind: Kind; text: string }

const Ctx = createContext<(kind: Kind, text: string) => void>(() => {})
const ICON: Record<Kind, string> = { success: 'checkbox-circle-fill', error: 'error-warning-fill', info: 'information-fill' }

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<Toast[]>([])
  const remove = (id: number) => setItems((l) => l.filter((t) => t.id !== id))
  const push = useCallback((kind: Kind, text: string) => {
    const id = Date.now() + Math.random()
    setItems((l) => [...l.slice(-3), { id, kind, text }])
    setTimeout(() => remove(id), kind === 'error' ? 8000 : 5000)
  }, [])
  return (
    <Ctx.Provider value={push}>
      {children}
      <div className="toasts" role="status" aria-live="polite">
        {items.map((t) => (
          <div key={t.id} className={`toast ${t.kind}`}>
            <Icon name={ICON[t.kind]} />
            <div className="grow">{t.text}</div>
            <button className="icon-btn" onClick={() => remove(t.id)} aria-label="Fechar aviso"><Icon name="close-line" /></button>
          </div>
        ))}
      </div>
    </Ctx.Provider>
  )
}

export const useToast = () => useContext(Ctx)
