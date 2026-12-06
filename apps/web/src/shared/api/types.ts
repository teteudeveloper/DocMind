// Espelha os formatos JSON da API REST v1 (apps/api/internal/transport/httpapi/schemas.go).
export interface KnowledgeBase {
  id: string
  slug: string
  name: string
  language: string
  document_count: number
  config: Record<string, unknown>
}

export interface Step {
  name: string
  status: string
  attempt: number
  error: Record<string, unknown> | null
  started_at: string | null
  finished_at: string | null
}

export type JobStatus = 'pending' | 'running' | 'succeeded' | 'failed' | 'cancelled'

export interface Job {
  id: string
  kind: string
  status: JobStatus
  knowledge_base_id: string | null
  input: Record<string, unknown>
  result: Record<string, unknown> | null
  error: Record<string, unknown> | null
  attempt: number
  steps: Step[]
  created_at: string | null
  started_at: string | null
  finished_at: string | null
}

export interface IngestOut {
  job: Job
  document_id: string
  skipped: boolean
}

export interface DocumentOut {
  id: string
  title: string
  mime_type: string
  source_type: string
  source_uri: string | null
  external_id: string | null
  metadata: Record<string, unknown>
  version: number | null
  status: string | null
  created_at: string | null
  updated_at: string | null
  text: string | null
  truncated: boolean
}

export interface DeletionOut {
  executed: boolean
  document_id: string
  will_delete: Record<string, number>
}

/** Prévia (ou resultado) da exclusão de uma pasta: documentos, versões, trechos e vetores. */
export interface KnowledgeBaseDeletionOut {
  executed: boolean
  knowledge_base_id: string
  will_delete: { documents: number; versions: number; chunks: number; embeddings: number }
}

export interface SearchHit {
  rank: number
  score: number
  chunk_id: string
  document_id: string
  document_title: string
  text: string
  page: number | null
  section: string | null
  metadata: Record<string, unknown>
}

export interface SearchOut {
  results: SearchHit[]
  trace_id: string | null
}

export interface Citation {
  index: number
  document_id: string
  chunk_id: string
  document_title: string
  page: number | null
  start_offset: number
  end_offset: number
}

export interface AnswerOut {
  answer: string
  grounded: boolean
  citations: Citation[]
  model: string
  prompt_name: string
  prompt_version: string
  usage: { input_tokens: number; output_tokens: number }
  trace_id: string | null
}

export interface Usage {
  documents: number
  bytes: number
  requests_today: number
  quotas: { documents: number | null; bytes: number | null; requests_per_day: number | null }
}

/** Documento como aparece na lista: dados do servidor somados ao andamento do envio. */
export interface LocalDoc {
  id: string
  title: string
  filename: string
  size: number
  jobId: string
  jobStatus: JobStatus
  error?: string
  skipped: boolean
  uploadedAt: string
}
