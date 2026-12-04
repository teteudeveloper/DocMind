/** Troca marcadores de lista de PDF (caracteres de uso privado, ex.: U+F0B7) por "•". */
export function cleanText(text: string): string {
  return text.replace(/[-]/g, '•')
}

/** Destaca as palavras da busca no texto. */
export function highlightParts(text: string, query: string): { t: string; hit: boolean }[] {
  const terms = query.toLowerCase().split(/\s+/).filter((w) => w.length > 2)
  if (!terms.length) return [{ t: text, hit: false }]
  const re = new RegExp(`(${terms.map((t) => t.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')})`, 'gi')
  return text.split(re).filter(Boolean).map((t) => ({ t, hit: terms.includes(t.toLowerCase()) }))
}
