import type { ReactNode } from 'react'

/**
 * Renderiza a resposta do assistente com formatação simples de Markdown
 * (títulos, listas, **negrito**) e transforma marcas de citação [1] em botões.
 * Monta elementos React — nunca injeta HTML.
 */
export default function RichText({ text, onCite }: { text: string; onCite?: (n: number) => void }) {
  const blocks: ReactNode[] = []
  const lines = text.replace(/\r\n/g, '\n').split('\n')
  let list: { ordered: boolean; items: string[] } | null = null
  let para: string[] = []

  const flushPara = () => {
    if (para.length) blocks.push(<p key={blocks.length}>{inline(para.join('\n'), onCite)}</p>)
    para = []
  }
  const flushList = () => {
    if (!list) return
    const items = list.items.map((it, i) => <li key={i}>{inline(it, onCite)}</li>)
    blocks.push(list.ordered ? <ol key={blocks.length}>{items}</ol> : <ul key={blocks.length}>{items}</ul>)
    list = null
  }

  for (const raw of lines) {
    const line = raw.trimEnd()
    const bullet = /^\s*[-*•]\s+(.*)$/.exec(line)
    const number = /^\s*\d+[.)]\s+(.*)$/.exec(line)
    const heading = /^#{1,4}\s+(.*)$/.exec(line)
    if (bullet || number) {
      flushPara()
      const ordered = !!number
      if (list && list.ordered !== ordered) flushList()
      if (!list) list = { ordered, items: [] }
      list.items.push((bullet ?? number)![1])
    } else if (heading) {
      flushPara()
      flushList()
      blocks.push(<h4 key={blocks.length}>{inline(heading[1], onCite)}</h4>)
    } else if (!line.trim()) {
      flushPara()
      flushList()
    } else if (list && /^\s{2,}/.test(raw)) {
      // continuação do item anterior
      list.items[list.items.length - 1] += ' ' + line.trim()
    } else {
      flushList()
      para.push(line)
    }
  }
  flushPara()
  flushList()
  return <div className="md">{blocks}</div>
}

function inline(text: string, onCite?: (n: number) => void): ReactNode[] {
  const out: ReactNode[] = []
  const re = /\*\*([^*]+)\*\*|((?:\[\d+\])+)/g
  let last = 0
  let m: RegExpExecArray | null
  while ((m = re.exec(text))) {
    if (m.index > last) out.push(text.slice(last, m.index))
    if (m[1]) out.push(<strong key={out.length}>{m[1]}</strong>)
    else {
      const nums = [...m[2].matchAll(/\d+/g)].map((x) => +x[0])
      out.push(
        <span key={out.length} className="cites">
          {nums.map((n, i) => (
            <button key={i} type="button" className="cite" onClick={() => onCite?.(n)} aria-label={`Ver fonte ${n}`} title={`Ver fonte ${n}`}>
              {n}
            </button>
          ))}
        </span>,
      )
    }
    last = m.index + m[0].length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}
