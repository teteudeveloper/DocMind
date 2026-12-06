import { useEffect, useState } from 'react'
import { useStored } from './useStored'

export type ThemeMode = 'light' | 'dark' | 'system'
export type TextSize = 'md' | 'lg' | 'xl'

const media = () => window.matchMedia('(prefers-color-scheme: dark)')

/** Tema (claro, escuro ou do sistema, como no Cereus) e tamanho do texto. */
export function usePreferences() {
  const [mode, setMode] = useStored<ThemeMode>('docmind.theme', 'system')
  const [textSize, setTextSize] = useStored<TextSize>('docmind.textSize', 'md')
  const [systemDark, setSystemDark] = useState(() => media().matches)

  useEffect(() => {
    const m = media()
    const h = (e: MediaQueryListEvent) => setSystemDark(e.matches)
    m.addEventListener('change', h)
    return () => m.removeEventListener('change', h)
  }, [])

  const resolved = mode === 'system' ? (systemDark ? 'dark' : 'light') : mode

  useEffect(() => {
    document.documentElement.dataset.theme = resolved
  }, [resolved])
  useEffect(() => {
    document.documentElement.dataset.text = textSize
  }, [textSize])

  return { mode, resolved, setMode, textSize, setTextSize }
}

export type Preferences = ReturnType<typeof usePreferences>
