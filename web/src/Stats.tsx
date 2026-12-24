import { kind } from './model'
import type { Snapshot } from './model'

const palette = [
  ['#a9daff', '#579aff', '#2266f5', '#1246c8'],
  ['#99f2e3', '#32ceb5', '#07ac95', '#048375'],
  ['#dbc4ff', '#ae81ff', '#8554f6', '#6035d6'],
  ['#ffe4a1', '#ffb042', '#fb8b21', '#de631c'],
]

// All four illustrations share the same isometric projection.
function Artwork({ i }: { i: number }) {
  const [light, mid, dark, shade] = palette[i]
  const id = 'art' + i
  const top = 'url(#' + id + 'top)'
  const edge = 'url(#' + id + 'edge)'
  const plate = (x: number, y: number, scale: number, faint = false) => (
    <g transform={'translate(' + x + ',' + y + ') scale(' + scale + ')'} opacity={faint ? 0.32 : 1}>
      <path d="M-32 0v6q0 2 3 4L-4 24q4 2 8 0L29 10q3-2 3-4V0Z" fill={edge} />
      <path d="M0 20v5q2 0 4-1L29 10q3-2 3-4V0Z" fill={shade} opacity=".28" />
      <path
        d="m-29-3 25-14q4-2 8 0L29-3q6 3 0 6L4 17q-4 2-8 0L-29 3q-6-3 0-6"
        fill={top}
        stroke="white"
        strokeOpacity=".6"
        strokeWidth="1.2"
      />
    </g>
  )
  const block = (x: number, y: number) => (
    <g transform={'translate(' + x + ',' + y + ')'}>
      <path d="M-11 0 0 6 11 0v13L0 19l-11-6" fill={edge} />
      <path d="M0 6 11 0v13L0 19" fill={shade} opacity=".6" />
      <path d="M-11 0 0-6 11 0 0 6Z" fill={top} stroke="white" strokeWidth="1.1" />
    </g>
  )
  const server = (y: number) => (
    <g transform={'translate(73 ' + y + ')'}>
      <path d="M-31 0 6 18 31 5V18L6 32-31 13Z" fill={edge} />
      <path d="M6 18 31 5V18L6 32" fill={shade} opacity=".46" />
      <path d="M-31 0-6-13 31 5 6 18Z" fill={top} stroke="#fff" strokeLinejoin="round" strokeWidth="1.2" />
      <g strokeWidth="2.5" strokeLinecap="round" stroke="white">
        <path d="M-25 10v-2m5 4.5v-2m5 4.5v-2" opacity=".95" />
        <path d="M12 22 25 15" opacity=".7" />
      </g>
    </g>
  )
  return (
    <svg className="artwork" viewBox="0 0 148 102" aria-hidden="true">
      <defs>
        <linearGradient id={id + 'top'} x1="0" x2="0.8" y1="0.1" y2="1">
          <stop stopColor={light} />
          <stop offset=".73" stopColor={mid} />
          <stop offset="1" stopColor={dark} />
        </linearGradient>
        <linearGradient id={id + 'edge'}>
          <stop stopColor={mid} />
          <stop offset=".55" stopColor={dark} />
          <stop offset="1" stopColor={shade} />
        </linearGradient>
        <pattern id={id + 'grid'} width="38" height="22" patternUnits="userSpaceOnUse">
          <path d="M0 0 38 22M38 0 0 22" stroke={mid} strokeWidth=".75" opacity=".32" />
        </pattern>
        <radialGradient id={id + 'fade'}>
          <stop stopColor="white" />
          <stop offset="1" />
        </radialGradient>
        <mask id={id + 'mask'}>
          <ellipse cx="78" cy="56" rx="89" ry="65" fill={'url(#' + id + 'fade)'} />
        </mask>
      </defs>
      <path fill={'url(#' + id + 'grid)'} mask={'url(#' + id + 'mask)'} d="M0 0H148V102H0z" />
      <path
        d="M17 56 41 70 72 52 99 67 129 50M74 55 118 30"
        stroke={mid}
        fill="none"
        strokeWidth="1.15"
        strokeDasharray="3 3"
        opacity=".72"
      />
      <g fill={mid}>
        <circle cx="17" cy="56" r="2.4" />
        <circle cx="129" cy="50" r="2.8" />
        <circle cx="118" cy="30" r="2.2" />
        <circle cx="100" cy="82" r="2" opacity=".65" />
        <circle cx="38" cy="28" r="1.9" opacity=".7" />
      </g>
      {plate(73, 63, 1.05, true)}
      {i === 0 && (
        <>
          {plate(73, 57, 1)}
          {plate(73, 45, 1)}
          {plate(73, 33, 1)}
          <path
            d="M55 33 73 23 91 33 73 43Z"
            fill="none"
            stroke="white"
            strokeOpacity=".8"
            strokeWidth="1.4"
          />
          <path d="M65 33 73 28.5 81 33 73 37.5Z" fill="#fff" opacity=".95" />
        </>
      )}
      {i === 1 && (
        <>
          {plate(73, 62, 0.76)}
          <path d="M69 63V19l4-2 4 2v44l-4 2z" fill={edge} />
          <path d="M73 65V17l4 2v44z" fill={shade} opacity=".5" />
          <path
            d="M46 32 93 16l9 6-9 10-47 16z"
            fill={edge}
            stroke="white"
            strokeWidth="1.5"
            strokeLinejoin="round"
          />
          <path d="M46 32 93 16l9 6-56 20z" fill={top} />
          <path d="M57 36 88 25" stroke="#fff" strokeWidth="2.2" strokeLinecap="round" />
          <path
            d="M42 41 51 36 95 50v15L51 51Z"
            fill={top}
            stroke="#fff"
            strokeWidth="1.5"
            strokeLinejoin="round"
          />
          <path d="m55 44 30 10" stroke="#fff" strokeWidth="2.2" strokeLinecap="round" />
        </>
      )}
      {i === 2 && (
        <>
          <path
            d="M48 58 73 44 99 58M73 44v31"
            stroke={dark}
            strokeWidth="4.5"
            fill="none"
            strokeLinejoin="round"
          />
          <path
            d="M48 55 73 41 99 55M73 41v31"
            stroke={light}
            strokeWidth="3.2"
            fill="none"
            strokeLinejoin="round"
          />
          {block(46, 47)}
          {block(101, 47)}
          {block(73, 62)}
          <g transform="translate(73 25) scale(1.42)">{block(0, 0)}</g>
        </>
      )}
      {i === 3 && (
        <>
          {server(47)}
          {server(29)}
        </>
      )}
    </svg>
  )
}

export function Stats({
  data,
  selected,
  select,
}: {
  data: Snapshot
  selected: string
  select: (v: string) => void
}) {
  const count = (type: string) => data.routes.filter((r) => kind(r) === type).length
  const cards = [
    { label: '路由总数', value: data.routes.length, action: '' },
    { label: '默认路由', value: count('默认'), action: '默认' },
    { label: '直连路由', value: count('直连'), action: '直连' },
    { label: '活动接口', value: data.adapters.filter((a) => a.up).length, action: '接口' },
  ]
  return (
    <section className="stats" aria-label="路由概览">
      {cards.map(({ label, value, action }, i) => (
        <button
          key={label}
          className={'stat tone' + i + (selected && selected === action ? ' chosen' : '')}
          onClick={() => select(selected === action ? '' : action)}
        >
          <span>{label}</span>
          <strong>
            {value}
            {i === 3 && <small> / {data.adapters.length}</small>}
          </strong>
          <Artwork i={i} />
        </button>
      ))}
    </section>
  )
}
