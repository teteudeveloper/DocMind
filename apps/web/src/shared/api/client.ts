import type {
  AnswerOut, Citation, DeletionOut, DocumentOut, IngestOut, Job,
  KnowledgeBase, SearchOut, Usage,
} from './types'

/** Todas as chamadas passam pelo backend Go, que repassa /api para a Vlade-RAG. */
const API_BASE = '/api'

/** Cabeçalho que escolhe outro servidor da API (vazio = padrão do backend). */
const SERVER_HEADER = 'X-Vrag-Server'

/** Servidor padrão configurado no backend (VRAG_API_URL). */
let defaultServer: Promise<string> | null = null
export function getDefaultServer(): Promise<string> {
  defaultServer ??= fetch('/bff/config')
    .then((r) => (r.ok ? r.json() : { apiUrl: '' }))
    .then((c: { apiUrl?: string }) => c.apiUrl ?? '')
    .catch(() => '')
  return defaultServer
}

export interface ApiConfig {
  apiKey: string
  /** Servidor da API escolhido em Configurações; vazio usa o padrão. */
  server?: string
}

/** Erro no formato RFC 9457 devolvido pela API. */
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public retryable = false,
  ) {
    super(message)
  }
}

async function toError(res: Response): Promise<ApiError> {
  try {
    const body = await res.json()
    return new ApiError(res.status, body.code ?? 'error', body.detail ?? body.title ?? res.statusText, !!body.retryable)
  } catch {
    return new ApiError(res.status, 'http_error', `${res.status} ${res.statusText}`)
  }
}

export function createApi(cfg: ApiConfig) {
  function headersFor(init: RequestInit): Headers {
    const headers = new Headers(init.headers)
    if (cfg.apiKey) headers.set('Authorization', `Bearer ${cfg.apiKey}`)
    if (cfg.server) headers.set(SERVER_HEADER, cfg.server)
    if (init.body && !(init.body instanceof FormData)) headers.set('Content-Type', 'application/json')
    return headers
  }

  async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const res = await fetch(API_BASE + path, { ...init, headers: headersFor(init) })
    if (!res.ok) throw await toError(res)
    return res.json() as Promise<T>
  }

  const kb = (slug: string) => `/v1/knowledge-bases/${encodeURIComponent(slug)}`

  return {
    health: () => request<{ status: string; version: string; native_backend: string }>('/health/live'),
    ready: () => request<{ status: string }>('/health/ready'),

    listKbs: () => request<KnowledgeBase[]>('/v1/knowledge-bases'),
    getKb: (slug: string) => request<KnowledgeBase>(kb(slug)),
    createKb: (slug: string, name: string, config?: Record<string, unknown>) =>
      request<KnowledgeBase>('/v1/knowledge-bases', {
        method: 'POST',
        body: JSON.stringify(config ? { slug, name, config } : { slug, name }),
      }),

    upload: (slug: string, file: File, opts: { title?: string; externalId?: string; metadata?: string }) => {
      const fd = new FormData()
      fd.append('file', file)
      if (opts.title) fd.append('title', opts.title)
      if (opts.externalId) fd.append('external_id', opts.externalId)
      if (opts.metadata) fd.append('metadata', opts.metadata)
      return request<IngestOut>(`${kb(slug)}/documents`, { method: 'POST', body: fd })
    },
    listDocuments: (slug: string, limit = 100, offset = 0) =>
      request<DocumentOut[]>(`${kb(slug)}/documents?limit=${limit}&offset=${offset}`),
    getDocument: (slug: string, id: string, includeText = false) =>
      request<DocumentOut>(`${kb(slug)}/documents/${id}?include_text=${includeText}`),
    deleteDocument: (slug: string, id: string, confirm: boolean) =>
      request<DeletionOut>(`${kb(slug)}/documents/${id}?confirm=${confirm}`, { method: 'DELETE' }),
    getJob: (id: string) => request<Job>(`/v1/jobs/${id}`),

    search: (slug: string, query: string, topK: number, rerank: boolean | null) =>
      request<SearchOut>(`${kb(slug)}/search`, {
        method: 'POST',
        body: JSON.stringify({ query, top_k: topK, rerank }),
      }),
    query: (slug: string, question: string, topK: number | null, language: string | null, signal?: AbortSignal) =>
      request<AnswerOut>(`${kb(slug)}/query`, {
        method: 'POST',
        signal,
        body: JSON.stringify({ question, top_k: topK, language, stream: false }),
      }),

    /** Resposta em streaming (SSE sobre POST): eventos delta, replace, citations, done, error. */
    async queryStream(
      slug: string,
      body: { question: string; top_k: number | null; language: string | null },
      handlers: {
        onDelta: (t: string) => void
        onReplace: (t: string) => void
        onCitations: (c: Citation[]) => void
        onDone: (a: Omit<AnswerOut, 'citations'>) => void
      },
      signal?: AbortSignal,
    ) {
      const init: RequestInit = { method: 'POST', signal, body: JSON.stringify({ ...body, stream: true }) }
      const res = await fetch(API_BASE + `${kb(slug)}/query`, { ...init, headers: headersFor(init) })
      if (!res.ok) throw await toError(res)
      if (!res.body) throw new ApiError(0, 'no_body', 'Resposta sem corpo.')
      const reader = res.body.pipeThrough(new TextDecoderStream()).getReader()
      let buffer = ''
      let finished = false
      for (;;) {
        const { value, done } = await reader.read()
        if (done) break
        buffer += value
        let sep: number
        while ((sep = buffer.indexOf('\n\n')) >= 0) {
          const block = buffer.slice(0, sep)
          buffer = buffer.slice(sep + 2)
          let event = 'message'
          const data: string[] = []
          for (const line of block.split('\n')) {
            if (line.startsWith('event:')) event = line.slice(6).trim()
            else if (line.startsWith('data:')) data.push(line.slice(5).trimStart())
          }
          const payload = data.length ? JSON.parse(data.join('\n')) : null
          if (event === 'delta') handlers.onDelta(payload.text)
          else if (event === 'replace') handlers.onReplace(payload.text)
          else if (event === 'citations') handlers.onCitations(payload)
          else if (event === 'done') {
            finished = true
            handlers.onDone(payload)
          }
          else if (event === 'error') throw new ApiError(200, payload.code, payload.message)
        }
      }
      if (!finished) throw new ApiError(0, 'stream_interrupted', 'A resposta foi interrompida antes de terminar.')
    },

    usage: () => request<Usage>('/v1/usage'),
  }
}

export type Api = ReturnType<typeof createApi>
