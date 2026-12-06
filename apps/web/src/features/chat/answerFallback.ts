import type { Api } from '../../shared/api/client'
import type { AnswerOut, SearchHit } from '../../shared/api/types'

// Segunda chance quando a resposta volta sem fonte ("não encontrei").

/** Resolve com a primeira resposta que tiver fonte; null se nenhuma tiver. */
export function firstGrounded(list: Promise<AnswerOut>[]): Promise<AnswerOut | null> {
  return new Promise((resolve) => {
    let left = list.length
    if (!left) resolve(null)
    for (const p of list) {
      p.then(
        (a) => {
          if (a.grounded) resolve(a)
          else if (--left === 0) resolve(null)
        },
        () => {
          if (--left === 0) resolve(null)
        },
      )
    }
  })
}

/**
 * Reformulações da pergunta. Modelos menores costumam recusar perguntas abertas ("liste…",
 * "resumo") mesmo com o trecho certo em mãos; pedir explicitamente para usar os trechos ajuda.
 */
export function rephrasings(q: string, topTitle?: string): string[] {
  const doc = topTitle ? ` (documento: ${topTitle})` : ''
  const list = [
    `Usando os trechos fornecidos, resuma o que eles dizem para responder: ${q}${doc}`,
    `Liste o que os trechos fornecidos dizem sobre: ${q}${doc}`,
  ]
  if (doc) list.push(`Liste o que os trechos fornecidos dizem sobre: ${q}`)
  return list
}

/** Trechos mais parecidos com a pergunta, para mostrar quando não houver resposta. */
export async function findRelated(api: Api, slug: string, q: string): Promise<SearchHit[]> {
  try {
    const { results } = await api.search(slug, q, 5, null)
    const max = results[0]?.score ?? 0
    return results.filter((h) => h.score >= max * 0.6).slice(0, 3)
  } catch {
    return []
  }
}
