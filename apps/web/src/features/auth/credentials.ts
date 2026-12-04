import { useState } from 'react'

// Chave de acesso guardada cifrada neste navegador, com uma senha de proteção para exibi-la.
// crypto.subtle só existe em HTTPS/localhost; o site é acessado por http na rede, então o SHA-256 é feito aqui.

const SECRET = 'vrag.secret' // chave cifrada
const LOCK = 'vrag.lock' // sal + hash da senha de proteção
const DEVICE = 'vrag.device' // segredo deste navegador usado na cifra
const LEGACY = 'vrag.apiKey' // versão antiga: chave em texto puro
const SERVER = 'vrag.server' // servidor escolhido (cifrado); ausente = padrão

const K256 = new Uint32Array([
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
])

const ror = (x: number, n: number) => (x >>> n) | (x << (32 - n))

export function sha256(msg: Uint8Array): Uint8Array {
  const len = msg.length
  const buf = new Uint8Array(((len + 9 + 63) >> 6) << 6)
  buf.set(msg)
  buf[len] = 0x80
  const dv = new DataView(buf.buffer)
  dv.setUint32(buf.length - 8, Math.floor((len * 8) / 2 ** 32))
  dv.setUint32(buf.length - 4, (len * 8) >>> 0)
  const H = new Uint32Array([0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19])
  const W = new Uint32Array(64)
  for (let o = 0; o < buf.length; o += 64) {
    for (let i = 0; i < 16; i++) W[i] = dv.getUint32(o + i * 4)
    for (let i = 16; i < 64; i++) {
      const x = W[i - 15]
      const y = W[i - 2]
      W[i] = W[i - 16] + (ror(x, 7) ^ ror(x, 18) ^ (x >>> 3)) + W[i - 7] + (ror(y, 17) ^ ror(y, 19) ^ (y >>> 10))
    }
    let [a, b, c, d, e, f, g, h] = H
    for (let i = 0; i < 64; i++) {
      const t1 = (h + (ror(e, 6) ^ ror(e, 11) ^ ror(e, 25)) + ((e & f) ^ (~e & g)) + K256[i] + W[i]) | 0
      const t2 = ((ror(a, 2) ^ ror(a, 13) ^ ror(a, 22)) + ((a & b) ^ (a & c) ^ (b & c))) | 0
      h = g
      g = f
      f = e
      e = (d + t1) | 0
      d = c
      c = b
      b = a
      a = (t1 + t2) | 0
    }
    H[0] += a
    H[1] += b
    H[2] += c
    H[3] += d
    H[4] += e
    H[5] += f
    H[6] += g
    H[7] += h
  }
  const out = new Uint8Array(32)
  const odv = new DataView(out.buffer)
  H.forEach((v, i) => odv.setUint32(i * 4, v))
  return out
}

const te = new TextEncoder()
const td = new TextDecoder()
const toHex = (b: Uint8Array) => Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('')
const fromHex = (s: string) => new Uint8Array((s.match(/../g) ?? []).map((x) => parseInt(x, 16)))
const random = (n: number) => crypto.getRandomValues(new Uint8Array(n))
function concat(...parts: Uint8Array[]) {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0))
  let o = 0
  for (const p of parts) {
    out.set(p, o)
    o += p.length
  }
  return out
}

// Cifra de fluxo: XOR com SHA-256(segredo ‖ nonce ‖ contador).
function xorStream(key: Uint8Array, nonce: Uint8Array, data: Uint8Array) {
  const out = new Uint8Array(data.length)
  for (let i = 0; i < data.length; i += 32) {
    const block = sha256(concat(key, nonce, new Uint8Array([i >>> 24, (i >>> 16) & 255, (i >>> 8) & 255, i & 255])))
    for (let j = 0; j < 32 && i + j < data.length; j++) out[i + j] = data[i + j] ^ block[j]
  }
  return out
}

function deviceKey() {
  let hex = localStorage.getItem(DEVICE)
  if (!hex) {
    hex = toHex(random(32))
    localStorage.setItem(DEVICE, hex)
  }
  return fromHex(hex)
}

function seal(text: string) {
  const nonce = random(16)
  return JSON.stringify({ n: toHex(nonce), d: toHex(xorStream(deviceKey(), nonce, te.encode(text))) })
}

function unseal(raw: string) {
  const { n, d } = JSON.parse(raw) as { n: string; d: string }
  return td.decode(xorStream(deviceKey(), fromHex(n), fromHex(d)))
}

// Senha nunca é guardada: só o hash com sal, repetido para encarecer tentativas.
function stretch(password: string, salt: Uint8Array) {
  let h = sha256(concat(salt, te.encode(password)))
  for (let i = 0; i < 20000; i++) h = sha256(concat(h, salt))
  return toHex(h)
}

function readServer(): string {
  try {
    const raw = localStorage.getItem(SERVER)
    return raw ? unseal(raw) : ''
  } catch {
    return ''
  }
}

function readKey(): string {
  try {
    const raw = localStorage.getItem(SECRET)
    if (raw) return unseal(raw)
    return JSON.parse(localStorage.getItem(LEGACY) ?? '""') as string
  } catch {
    return ''
  }
}

export interface Credentials {
  apiKey: string
  /** Servidor escolhido; vazio = padrão do site. */
  server: string
  setServer: (url: string) => void
  /** Há uma chave da versão antiga, ainda sem senha de proteção. */
  needsPassword: boolean
  save: (key: string, password: string) => void
  verify: (password: string) => boolean
  clear: () => void
}

export function useCredentials(): Credentials {
  const [apiKey, setApiKey] = useState(readKey)
  const [locked, setLocked] = useState(() => localStorage.getItem(LOCK) != null)
  const [server, setServerState] = useState(readServer)
  return {
    apiKey,
    server,
    setServer: (url) => {
      if (url) localStorage.setItem(SERVER, seal(url))
      else localStorage.removeItem(SERVER)
      setServerState(url)
    },
    needsPassword: !!apiKey && !locked,
    save: (key, password) => {
      const salt = random(16)
      localStorage.setItem(LOCK, JSON.stringify({ s: toHex(salt), h: stretch(password, salt) }))
      localStorage.setItem(SECRET, seal(key))
      localStorage.removeItem(LEGACY)
      setApiKey(key)
      setLocked(true)
    },
    verify: (password) => {
      try {
        const { s, h } = JSON.parse(localStorage.getItem(LOCK) ?? '') as { s: string; h: string }
        return stretch(password, fromHex(s)) === h
      } catch {
        return false
      }
    },
    clear: () => {
      ;[SECRET, LOCK, LEGACY, SERVER].forEach((k) => localStorage.removeItem(k))
      setApiKey('')
      setServerState('')
      setLocked(false)
    },
  }
}
