import { load, save, useKey } from '../../shared/lib/localStore'

// Nomes dados aos documentos neste navegador por versões antigas, quando a API não renomeava.
// Hoje o nome é salvo no servidor (PATCH); estes nomes locais só valem até o próximo renomear.
const NO_NAMES: Record<string, string> = {}

export function useDocNames(slug: string) {
  const key = `docmind.docNames.${slug}`
  const names = useKey<Record<string, string>>(key, NO_NAMES)
  return {
    nameOf: (id: string, fallback: string) => names[id] ?? fallback,
    rename: (id: string, name: string | null) => {
      const next = { ...load<Record<string, string>>(key, NO_NAMES) }
      if (name) next[id] = name
      else delete next[id]
      save(key, next)
    },
  }
}
