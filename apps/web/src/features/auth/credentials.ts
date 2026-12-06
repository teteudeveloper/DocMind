import { useRef, useState } from 'react'
import { concat, equal, fromHex, hmac, random, sha256, td, te, toHex, xorStream } from '../../shared/lib/crypto'

// Chave de acesso guardada cifrada com a senha do usuário. A chave de cifra é derivada da senha
// (SHA-256 iterado com sal); sem a senha não há como recuperar a chave. Depois de desbloqueada,
// a chave fica só na memória desta aba.

const VAULT = 'docmind.vault'
const ITERATIONS = 60_000

// Formato anterior (cifra com segredo do próprio navegador): migrado no primeiro desbloqueio.
const OLD_SECRET = 'docmind.secret'
const OLD_LOCK = 'docmind.lock'
const OLD_DEVICE = 'docmind.device'
const OLD_SERVER = 'docmind.server'
const OLD_PLAIN = 'docmind.apiKey'
const OLD_KEYS = [OLD_SECRET, OLD_LOCK, OLD_DEVICE, OLD_SERVER, OLD_PLAIN]

interface Keys {
  salt: Uint8Array
  enc: Uint8Array
  mac: Uint8Array
}

interface Contents {
  apiKey: string
  server: string
}

function derive(password: string, salt: Uint8Array): Keys {
  let h = sha256(concat(salt, te.encode(password)))
  for (let i = 0; i < ITERATIONS; i++) h = sha256(concat(h, salt))
  return { salt, enc: sha256(concat(h, te.encode('enc'))), mac: sha256(concat(h, te.encode('mac'))) }
}

function seal(keys: Keys, contents: Contents) {
  const nonce = random(16)
  const data = xorStream(keys.enc, nonce, te.encode(JSON.stringify(contents)))
  const mac = hmac(keys.mac, concat(keys.salt, nonce, data))
  localStorage.setItem(VAULT, JSON.stringify({ v: 2, s: toHex(keys.salt), n: toHex(nonce), d: toHex(data), m: toHex(mac) }))
}

/** Abre o cofre; null se a senha estiver errada ou os dados tiverem sido alterados. */
function open(password: string): { keys: Keys; contents: Contents } | null {
  try {
    const raw = localStorage.getItem(VAULT)
    if (!raw) return openLegacy(password)
    const { s, n, d, m } = JSON.parse(raw) as { s: string; n: string; d: string; m: string }
    const keys = derive(password, fromHex(s))
    const nonce = fromHex(n)
    const data = fromHex(d)
    if (!equal(hmac(keys.mac, concat(keys.salt, nonce, data)), fromHex(m))) return null
    return { keys, contents: JSON.parse(td.decode(xorStream(keys.enc, nonce, data))) as Contents }
  } catch {
    return null
  }
}

function openLegacy(password: string): { keys: Keys; contents: Contents } | null {
  const lock = localStorage.getItem(OLD_LOCK)
  const device = localStorage.getItem(OLD_DEVICE)
  const secret = localStorage.getItem(OLD_SECRET)
  if (!lock || !device || !secret) return null
  const { s, h } = JSON.parse(lock) as { s: string; h: string }
  const salt = fromHex(s)
  let x = sha256(concat(salt, te.encode(password)))
  for (let i = 0; i < 20000; i++) x = sha256(concat(x, salt))
  if (toHex(x) !== h) return null
  const unseal = (raw: string | null) => {
    if (!raw) return ''
    const { n, d } = JSON.parse(raw) as { n: string; d: string }
    return td.decode(xorStream(fromHex(device), fromHex(n), fromHex(d)))
  }
  const contents = { apiKey: unseal(secret), server: unseal(localStorage.getItem(OLD_SERVER)) }
  const keys = derive(password, random(16))
  seal(keys, contents)
  OLD_KEYS.forEach((k) => localStorage.removeItem(k))
  return { keys, contents }
}

function initialStatus(): Status {
  if (localStorage.getItem(VAULT) || (localStorage.getItem(OLD_LOCK) && localStorage.getItem(OLD_SECRET))) return 'locked'
  localStorage.removeItem(OLD_PLAIN) // chave em texto puro de versões antigas: descartada
  return 'empty'
}

export type Status = 'empty' | 'locked' | 'unlocked'

export interface Credentials {
  status: Status
  /** Chave em uso; vazia enquanto bloqueado. */
  apiKey: string
  /** Cifra a chave com a senha e desbloqueia. */
  save: (key: string, password: string) => void
  /** Desbloqueia com a senha; false se estiver incorreta. */
  unlock: (password: string) => boolean
  /** Confere a senha sem alterar nada. */
  verify: (password: string) => boolean
  clear: () => void
}

export function useCredentials(): Credentials {
  const [status, setStatus] = useState<Status>(initialStatus)
  const [contents, setContents] = useState<Contents>({ apiKey: '', server: '' })
  const keys = useRef<Keys | null>(null)

  const apply = (k: Keys, c: Contents) => {
    keys.current = k
    setContents(c)
    setStatus('unlocked')
  }

  return {
    status,
    apiKey: status === 'unlocked' ? contents.apiKey : '',
    save: (key, password) => {
      const k = derive(password, random(16))
      const c = { apiKey: key, server: contents.server }
      seal(k, c)
      OLD_KEYS.forEach((x) => localStorage.removeItem(x))
      apply(k, c)
    },
    unlock: (password) => {
      const opened = open(password)
      if (!opened) return false
      apply(opened.keys, opened.contents)
      return true
    },
    verify: (password) => open(password) != null,
    clear: () => {
      ;[VAULT, ...OLD_KEYS].forEach((x) => localStorage.removeItem(x))
      keys.current = null
      setContents({ apiKey: '', server: '' })
      setStatus('empty')
    },
  }
}
