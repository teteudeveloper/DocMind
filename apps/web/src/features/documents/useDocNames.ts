import { load, save, useKey } from '../../shared/lib/localStore'

// Nomes dados aos documentos neste navegador (a API não permite renomear no servidor).
const NO_NAMES: Record<string, string> = {}

export function useDocNames(slug: string) {
  const key = `vrag.docNames.${slug}`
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
