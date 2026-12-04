import { useEffect, useState } from 'react'
import { getDefaultServer } from '../api/client'

/** Endereço da API configurado no backend; vazio enquanto carrega. */
export function useDefaultServer(): string {
  const [server, setServer] = useState('')
  useEffect(() => {
    let alive = true
    getDefaultServer().then((s) => alive && setServer(s))
    return () => {
      alive = false
    }
  }, [])
  return server
}
