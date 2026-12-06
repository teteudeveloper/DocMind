import { useCallback, useSyncExternalStore } from 'react'

// Valores do localStorage compartilhados entre componentes: quem grava avisa quem lê.
const cache = new Map<string, unknown>()
const subs = new Map<string, Set<() => void>>()

export function load<T>(key: string, fallback: T): T {
  if (!cache.has(key)) {
    let value: unknown = fallback
    try {
      const raw = localStorage.getItem(key)
      if (raw) value = JSON.parse(raw)
    } catch {
      // valor corrompido: começa vazio
    }
    cache.set(key, value)
  }
  return cache.get(key) as T
}

export function save<T>(key: string, value: T) {
  cache.set(key, value)
  try {
    localStorage.setItem(key, JSON.stringify(value))
  } catch {
    // Sem espaço no navegador: descarta os itens mais antigos (fim da lista) e tenta de novo.
    if (Array.isArray(value) && value.length > 1) return save(key, value.slice(0, Math.ceil(value.length / 2)) as T)
  }
  subs.get(key)?.forEach((fn) => fn())
}

export function useKey<T>(key: string, fallback: T): T {
  const subscribe = useCallback(
    (fn: () => void) => {
      let set = subs.get(key)
      if (!set) subs.set(key, (set = new Set()))
      set.add(fn)
      return () => set.delete(fn)
    },
    [key],
  )
  return useSyncExternalStore(subscribe, () => load(key, fallback))
}

/** Prefixo das chaves deste app no localStorage. */
export const STORAGE_PREFIX = 'docmind.'

/** Dados guardados por pasta neste navegador (lista de envios, conversas, buscas e nomes). */
const FOLDER_KEYS = ['docs', 'docNames', 'chats', 'chatActive', 'searches', 'searchActive']

/** Apaga deste navegador o que pertencia a uma pasta excluída no servidor. */
export function forgetFolder(slug: string) {
  for (const k of FOLDER_KEYS) localStorage.removeItem(`${STORAGE_PREFIX}${k}.${slug}`)
}
