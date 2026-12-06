import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import 'remixicon/fonts/remixicon.css'
import './styles/tokens.css'
import './styles/base.css'
import './styles/layout.css'
import './styles/components.css'
import App from './app/App'
import { ToastProvider } from './shared/ui/Toast'

// Aplica tema e tamanho do texto salvos antes da primeira renderização (evita piscar).
function applySavedPreferences() {
  const read = (key: string) => {
    try {
      return JSON.parse(localStorage.getItem(key) ?? 'null') as string | null
    } catch {
      return null
    }
  }
  let theme = read('docmind.theme') ?? 'system'
  if (theme === 'system') theme = matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
  document.documentElement.dataset.theme = theme
  document.documentElement.dataset.text = read('docmind.textSize') ?? 'md'
}
applySavedPreferences()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ToastProvider>
      <App />
    </ToastProvider>
  </StrictMode>,
)
