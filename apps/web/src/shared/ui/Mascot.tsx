import { useId } from 'react'

// Mascote em pixel art: uma folha de documento com olhos (o assistente que lê seus arquivos).
// # corpo · f dobra da folha · e olhos · w brilho dos olhos · m boca
const MAP = [
  '...#######f...',
  '...########f..',
  '...#########f.',
  '...##########.',
  '...##########.',
  '...##we##we##.',
  '...##ee##ee##.',
  '..############',
  '...####mm####.',
  '...##########.',
  '...##########.',
  '...#.#....#.#.',
]

const FILL: Record<string, string> = { '#': 'body', f: '#c7d2fe', e: '#1e1b4b', w: '#ffffff', m: '#1e1b4b' }

// Um path por cor: os pixels vizinhos se unem sem emenda.
const PATHS = Object.entries(FILL).map(([c, fill]) => ({
  c,
  fill,
  d: MAP.flatMap((row, y) => [...row].map((ch, x) => (ch === c ? `M${x} ${y}h1v1h-1z` : ''))).join(''),
}))

export default function Mascot({ size = 44, className = '' }: { size?: number; className?: string }) {
  // id único por instância: o degradê não pode depender de outro mascote (que pode estar oculto).
  const gid = `mascot-${useId().replace(/:/g, '')}`
  const w = MAP[0].length
  const h = MAP.length
  return (
    <svg className={className} width={size} height={size} viewBox={`0 0 ${w + 2} ${h + 2}`} shapeRendering="crispEdges" aria-hidden="true">
      <defs>
        <linearGradient id={gid} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="#818cf8" />
          <stop offset="1" stopColor="#a855f7" />
        </linearGradient>
      </defs>
      <g transform="translate(0 2)">
        {PATHS.map((p) => <path key={p.c} d={p.d} fill={p.fill === 'body' ? `url(#${gid})` : p.fill} />)}
      </g>
    </svg>
  )
}
