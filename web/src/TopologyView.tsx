import { useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { PointerEvent } from 'react'
import {
  ChevronRight,
  Globe2,
  Laptop,
  Link2,
  LockKeyhole,
  MousePointer2,
  Plus,
  Router,
  SlidersHorizontal,
  Trash2,
} from 'lucide-react'
import { adapterLabel, cleanQuery, family, indexOf, isDefault, isV6, kind, onLink } from './model'
import type { Draft, Match, ModalState, Query, Route, Snapshot } from './model'
import { draftFor, graphRoutes, graphWindow, layout } from './topology'
import { Filters } from './RouteTable'
import { Empty, NetIcon } from './Shared'

interface Props {
  data: Snapshot
  show: (modal: ModalState) => void
  notify: (msg: string) => void
  match?: Match
}

type Source = { from: 'nic' | 'hop'; route: Route; x: number; y: number }
interface Drag {
  source: Source
  startX: number
  startY: number
  x: number
  y: number
  target?: string
  gateway?: string
  moved: boolean
}

// Horizontal positions use the same 1000-unit width as the SVG viewBox.
const host = { x: 20, w: 130 }
const port = { x: 204, w: 192 }
const gate = { x: 457, w: 189 }
const dest = { x: 708, w: 272 }
const columns = [host, port, gate, dest]
const position = (col: typeof host, y: number) => ({
  left: col.x / 10 + '%',
  width: col.w / 10 + '%',
  top: y,
})
const curve = (x1: number, y1: number, x2: number, y2: number) =>
  ['M', x1, y1, 'C', (x1 + x2) / 2, y1, (x1 + x2) / 2, y2, x2, y2].join(' ')

export function Topology({ data, show, notify, match }: Props) {
  const board = useRef<HTMLDivElement>(null)
  const scroll = useRef<HTMLDivElement>(null)
  const [viewport, setViewport] = useState({ top: 0, height: 480 })
  const [q, setQuery] = useState(cleanQuery)
  const [expanded, setExpanded] = useState(false)
  const [filters, setFilters] = useState(false)
  const filtered = !!(q.kind || q.manual || q.nic || q.search || q.family !== '全部')
  const { routes, exits, manual, system } = useMemo(
    () => graphRoutes(data, q, expanded, match),
    [data, q, expanded, match],
  )
  const graph = useMemo(() => layout(routes, data.adapters, !!match), [routes, data.adapters, match])
  const byId = useMemo(() => new Map(routes.map((r) => [r.id, r])), [routes])
  const { interfaces, hops, targets, hostY, top, bottom } = useMemo(
    () => graphWindow(graph, viewport.top, viewport.height),
    [graph, viewport],
  )
  const populated = routes.length > 0
  useLayoutEffect(() => {
    const el = scroll.current
    if (!el) return
    function measure() {
      if (!board.current || !el) return
      setViewport({ top: el.scrollTop, height: el.clientHeight - board.current.offsetTop })
    }
    const observer = new ResizeObserver(measure)
    observer.observe(el)
    measure()
    return () => observer.disconnect()
  }, [populated])
  useLayoutEffect(() => {
    if (scroll.current) scroll.current.scrollTop = 0
  }, [q, expanded])
  const [active, setActive] = useState('')
  const [drag, setDrag] = useState<Drag>()
  const visible = targets.filter((t) => t.y >= top && t.y <= bottom)
  const focus =
    drag?.source.route.id ?? (visible.some((t) => t.route.id === active) ? active : visible[0]?.route.id)
  const update = (values: Partial<Query>) => setQuery((old) => ({ ...old, ...values }))
  const detail = (route: Route) => show({ kind: 'detail', route })
  function startDraft(s: Source, target?: Route, gateway?: Route) {
    const draft: Draft = draftFor(s.route, data.adapters)
    if (s.from === 'nic') {
      draft.nextHop = gateway && !onLink(gateway) ? gateway.nextHop : ''
      const endpoint = target ?? gateway
      if (endpoint) {
        const nic = data.adapters.find((a) => indexOf(a, draft.v6) === s.route.interfaceIndex)
        draft.v6 = isV6(endpoint.destination)
        draft.interfaceIndex = nic?.up ? indexOf(nic, draft.v6) : 0
      }
    } else if (target && isV6(target.destination) !== draft.v6) {
      notify('网关和目标地址必须使用相同的 IP 版本。')
      return
    }
    if (target) draft.destination = target.destination
    show({ kind: 'add', seed: draft })
  }

  function track(e: PointerEvent<HTMLButtonElement>, state: Drag): Drag {
    const box = board.current!.getBoundingClientRect()
    const x = ((e.clientX - box.left) * 1000) / box.width
    const y = e.clientY - box.top
    const over = document
      .elementFromPoint(e.clientX, e.clientY)
      ?.closest<HTMLElement>('[data-target],[data-gateway]')?.dataset
    const gateway = state.source.from === 'nic' ? over?.gateway : undefined
    return {
      ...state,
      x,
      y,
      target: over?.target,
      gateway,
      moved: state.moved || Math.hypot(e.clientX - state.startX, e.clientY - state.startY) > 5,
    }
  }

  function connector(s: Source, label: string, enabled: boolean) {
    if (match || !enabled) return null
    return (
      <button
        className="port"
        title={label + '，也可拖到目标地址'}
        aria-label={label}
        onClick={(e) => {
          if (e.detail === 0) startDraft(s)
        }}
        onPointerDown={(e) => {
          if (e.button !== 0 || !e.isPrimary) return
          e.currentTarget.setPointerCapture(e.pointerId)
          setDrag({ source: s, startX: e.clientX, startY: e.clientY, x: s.x, y: s.y, moved: false })
        }}
        onPointerMove={(e) => {
          if (drag && e.currentTarget.hasPointerCapture(e.pointerId)) setDrag(track(e, drag))
        }}
        onPointerUp={(e) => {
          if (!drag || !e.currentTarget.hasPointerCapture(e.pointerId)) return
          const d = track(e, drag)
          setDrag(undefined)
          if (!d.moved || d.target || (d.x > 0 && d.x < 1000 && d.y > top && d.y < bottom))
            startDraft(
              d.source,
              d.target ? byId.get(d.target) : undefined,
              d.gateway ? byId.get(d.gateway) : undefined,
            )
        }}
        onLostPointerCapture={() => setDrag(undefined)}
        onKeyDown={(e) => {
          if (e.key === 'Escape') setDrag(undefined)
        }}
      >
        <Plus size={14} />
      </button>
    )
  }

  return (
    <section className={'panel topology' + (match ? ' trace' : '')} aria-label="路由拓扑图">
      {!match && (
        <>
          <div className="graph-tools">
            <div className="graph-count">
              <strong>{expanded ? '完整视图' : '简洁视图'}</strong>
              <span>
                {filtered
                  ? '筛选出 ' + routes.length + ' 条路径'
                  : exits +
                    ' 个默认出口 · ' +
                    manual +
                    ' 条手动路由' +
                    (expanded ? ' · ' + system + ' 条系统路由' : '')}
              </span>
            </div>
            <button
              className="graph-switch"
              role="switch"
              aria-label="显示系统自动路由"
              aria-checked={expanded}
              title="显示系统生成的本机、局域网、虚拟网卡等路由"
              onClick={() => setExpanded(!expanded)}
            >
              显示系统自动路由 ({system}) <i />
            </button>
            <button
              className={'btn' + (filters || filtered ? ' active' : '')}
              aria-expanded={filters}
              onClick={() => setFilters(!filters)}
            >
              <SlidersHorizontal size={15} />
              筛选路径
            </button>
          </div>
          {filters && <Filters q={q} update={update} adapters={data.adapters} />}
        </>
      )}
      {populated ? (
        <>
          <div
            className="graph-scroll"
            ref={scroll}
            data-route-count={routes.length}
            onScroll={(e) => {
              const currentTop = e.currentTarget.scrollTop
              if (currentTop !== viewport.top) {
                setViewport({ ...viewport, top: currentTop })
                setDrag(undefined)
              }
            }}
          >
            <div className="canvas">
              <div className="graph-titles">
                {['出发点', '通过哪张网卡', '经由网关 / 路由器', '去哪里'].map((label, i) => (
                  <span key={label} style={position(columns[i], 0)}>
                    {label}
                  </span>
                ))}
              </div>
              <div
                className={'graph' + (drag?.moved ? ' dragging' : '')}
                style={{ height: graph.height }}
                ref={board}
              >
                <svg
                  className="wires"
                  aria-hidden="true"
                  style={{ top, height: bottom - top }}
                  viewBox={'0 ' + top + ' 1000 ' + (bottom - top)}
                  preserveAspectRatio="none"
                >
                  {Array.from(interfaces.values(), (n) => (
                    <path
                      key={n.id}
                      className={n.routeIds.includes(focus) ? 'lit' : ''}
                      d={curve(host.x + host.w, hostY, port.x, n.y)}
                    />
                  ))}
                  {Array.from(hops.values(), (h) => (
                    <path
                      key={h.id}
                      className={h.routeIds.includes(focus) ? 'lit' : ''}
                      d={curve(port.x + port.w, interfaces.get(h.interfaceId)!.y, gate.x, h.y)}
                    />
                  ))}
                  {targets.map(({ route: r, y, hopId }) => {
                    const path = curve(gate.x + gate.w, hops.get(hopId)!.y, dest.x, y)
                    return (
                      <g
                        key={r.id}
                        className="branch"
                        onMouseEnter={() => setActive(r.id)}
                        onClick={() => detail(r)}
                      >
                        <path
                          className={
                            'last-wire ' + (r.editable ? 'managed' : 'auto') + (r.id === focus ? ' lit' : '')
                          }
                          d={path}
                        />
                        <path className="hit" d={path} />
                        <path
                          className={r.id === focus ? 'arrow lit' : 'arrow'}
                          d={'M' + (dest.x - 7) + ' ' + (y - 4) + ' l5 4 -5 4'}
                        />
                      </g>
                    )
                  })}
                  {drag?.moved && (
                    <path className="draft-wire" d={curve(drag.source.x, drag.source.y, drag.x, drag.y)} />
                  )}
                </svg>
                <div className="node host-node" style={position(host, hostY)}>
                  <Laptop size={33} />
                  <strong>这台电脑</strong>
                  <span>{match ? match.source : 'Windows'}</span>
                  {!match && (
                    <button
                      className="host-add"
                      aria-label="从这台电脑添加路由"
                      onClick={() => show({ kind: 'add' })}
                    >
                      <Plus size={14} />
                      添加路由
                    </button>
                  )}
                </div>
                {Array.from(interfaces.values(), (n) => {
                  const name = n.nic?.name ?? '网卡 #' + n.index
                  const selected = n.routeIds.includes(focus)
                  const r = byId.get(selected ? focus : n.routeIds[0])!
                  return (
                    <div
                      className={'node nic-node' + (selected ? ' lit' : '')}
                      key={n.id}
                      style={position(port, n.y)}
                      onMouseEnter={() => {
                        if (!selected) setActive(r.id)
                      }}
                    >
                      <button
                        className="node-body"
                        title={name + (match ? ' · 查看路径详情' : ' · 点击筛选网卡')}
                        disabled={!n.nic && !match}
                        onClick={() => {
                          if (match) return detail(r)
                          update({ nic: q.nic === n.id ? '' : n.id })
                          setFilters(true)
                        }}
                      >
                        <span className="node-icon">
                          <NetIcon nic={n.nic} size={18} />
                        </span>
                        <span className="node-label">
                          <strong>{n.nic ? adapterLabel(n.nic) : name}</strong>
                          <small>
                            {n.nic?.up ? '已连接' : '未连接'} · #{r.interfaceIndex}
                          </small>
                        </span>
                      </button>
                      {connector(
                        { from: 'nic', route: r, x: port.x + port.w, y: n.y },
                        '从接口 ' + name + ' 添加路由',
                        !!n.nic?.up,
                      )}
                    </div>
                  )
                })}
                {Array.from(hops.values(), (h) => {
                  const r = byId.get(h.routeIds[0])!
                  const label = h.onLink ? '直接相连' : h.nextHop
                  const Icon = h.onLink ? Link2 : Router
                  const selected = h.routeIds.includes(focus)
                  const online = !!interfaces.get(h.interfaceId)!.nic?.up
                  const source: Source = { from: 'hop', route: r, x: gate.x + gate.w, y: h.y }
                  const info = h.onLink
                    ? '通过当前网卡直接到达，不经过路由器'
                    : '由 ' + label + ' 负责转发流量'
                  return (
                    <div
                      data-gateway={r.id}
                      className={
                        'node hop-node' + (selected ? ' lit' : '') + (drag?.gateway === r.id ? ' drop' : '')
                      }
                      key={h.id}
                      style={position(gate, h.y)}
                      onMouseEnter={() => {
                        if (!selected) setActive(r.id)
                      }}
                    >
                      <button
                        className="node-body"
                        title={info + (match ? ' · 查看路径详情' : ' · 点击沿这条路径添加路由')}
                        onClick={() => (match ? detail(r) : startDraft(source))}
                        disabled={!online && !match}
                      >
                        <span className="node-icon">
                          <Icon size={18} />
                        </span>
                        <span className="node-label">
                          <strong className={h.onLink ? '' : 'address'}>{label}</strong>
                          <small>{h.onLink ? '不经过路由器' : (h.v6 ? 'IPv6' : 'IPv4') + ' 网关'}</small>
                        </span>
                      </button>
                      {connector(source, '经 ' + label + ' 添加路由', online)}
                    </div>
                  )
                })}
                {targets.map(({ route: r, y }) => {
                  const compatible =
                    !drag || drag.source.from === 'nic' || family(r) === family(drag.source.route)
                  const isExit = isDefault(r)
                  const address = r.destination.replace(isV6(r.destination) ? /\/128$/ : /\/32$/, '')
                  const description = isExit
                    ? '没有单独指定去向的流量可走这个出口'
                    : r.editable
                      ? '手动指定的路径'
                      : onLink(r)
                        ? '直接相连'
                        : kind(r) + '路由'
                  return (
                    <div
                      key={r.id}
                      data-target={r.id}
                      style={position(dest, y)}
                      onMouseEnter={() => setActive(r.id)}
                      onFocus={() => setActive(r.id)}
                      className={
                        'node target-node' +
                        (focus === r.id ? ' lit' : '') +
                        (drag?.target === r.id ? ' drop' : '') +
                        (drag?.moved && !compatible ? ' incompatible' : '')
                      }
                    >
                      <button
                        className="node-body"
                        onClick={() => detail(r)}
                        title={r.destination + ' · ' + description + ' · 查看详情'}
                      >
                        <span className="node-icon">
                          <Globe2 size={19} />
                        </span>
                        <span className="node-label">
                          <strong className={isExit && !match ? '' : 'address'}>
                            {match ? match.address : isExit ? '其他所有网站（默认出口）' : address}
                          </strong>
                          <small>
                            {family(r)} ·{' '}
                            {match && isExit ? '默认出口' : r.editable ? '手动指定' : '系统维护'}
                          </small>
                        </span>
                      </button>
                      {match ? (
                        <ChevronRight size={16} />
                      ) : r.editable ? (
                        <button
                          className="icon-button unlink"
                          title="删除路由"
                          aria-label={'删除路由 ' + r.destination}
                          onClick={() =>
                            show(data.elevated ? { kind: 'delete', route: r } : { kind: 'access' })
                          }
                        >
                          <Trash2 size={15} />
                          <span>删除</span>
                        </button>
                      ) : (
                        <button
                          className="icon-button protected"
                          title="系统维护的路由，点击查看详情"
                          aria-label={'查看系统路由 ' + r.destination}
                          onClick={() => detail(r)}
                        >
                          <LockKeyhole size={15} />
                        </button>
                      )}
                    </div>
                  )
                })}
              </div>
            </div>
          </div>
          {!match && (
            <div className="graph-tip">
              <span>
                <MousePointer2 size={16} />
                点击目标查看详情。点击 <b>+</b> 或将它拖到网关或目标，即可添加路由。
              </span>
              <div className="legend">
                <span>手动指定</span>
                <span>系统维护</span>
              </div>
            </div>
          )}
          <div className="graph-mobile-tip">
            左右滑动查看完整路径 <ChevronRight size={14} />
          </div>
        </>
      ) : filtered ? (
        <Empty label="当前视图没有符合条件的路径" reset={() => update(cleanQuery)} />
      ) : (
        <div className="empty">
          <Globe2 size={30} />
          <strong>暂时没有默认出口或手动路由</strong>
          {system > 0 ? (
            <button className="link" onClick={() => setExpanded(true)}>
              查看 {system} 条系统自动路由
            </button>
          ) : (
            <span>请检查网络连接后刷新。</span>
          )}
        </div>
      )}
    </section>
  )
}
