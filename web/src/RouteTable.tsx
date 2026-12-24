import { useEffect, useRef, useState } from 'react'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  ChevronLeft,
  ChevronRight,
  CircleHelp,
  Funnel,
  Link2,
  X,
} from 'lucide-react'
import {
  cleanQuery,
  adapterLabel,
  adapterKey,
  cost,
  family,
  getAdapter,
  nicName,
  onLink,
  protocol,
  routeTypes,
} from './model'
import type { Adapter, Family, ModalState, Order, Query, Route, SortKey } from './model'
import { Empty, NetIcon, RouteBadge, SearchBox, Segments, Select } from './Shared'

export function Filters({
  q,
  update,
  adapters,
}: {
  q: Query
  update: (p: Partial<Query>) => void
  adapters: Adapter[]
}) {
  const [open, setOpen] = useState(false)
  const area = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const click = (e: PointerEvent) => {
      if (!area.current?.contains(e.target as Node)) setOpen(false)
    }
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    document.addEventListener('pointerdown', click)
    document.addEventListener('keydown', key)
    return () => {
      document.removeEventListener('pointerdown', click)
      document.removeEventListener('keydown', key)
    }
  }, [open])
  const count = Number(!!q.kind) + Number(q.manual)
  return (
    <>
      <div className="toolbar">
        <Segments<Family>
          options={['全部', 'IPv4', 'IPv6']}
          value={q.family}
          change={(family) => update({ family })}
        />
        <div className="controls">
          <SearchBox
            value={q.search}
            change={(search) => update({ search })}
            placeholder="搜索 IP、网关、网卡、#编号或协议"
          />
          <Select label="网络接口" value={q.nic} change={(nic) => update({ nic })}>
            <option value="">全部接口</option>
            {adapters.map((a) => (
              <option key={adapterKey(a)} value={adapterKey(a)}>
                {adapterLabel(a)} · #{a.index}
                {adapterLabel(a) !== a.name && ' · ' + a.name}
              </option>
            ))}
            {q.nic && !adapters.some((a) => adapterKey(a) === q.nic) && (
              <option value={q.nic}>接口已断开</option>
            )}
          </Select>
          <div className="filter" ref={area}>
            <button
              className={'btn' + (open || count ? ' active' : '')}
              aria-expanded={open}
              onClick={() => setOpen(!open)}
            >
              <Funnel size={16} />
              筛选{count > 0 && <b>{count}</b>}
            </button>
            {open && (
              <div className="dropdown">
                <div>
                  <strong>路由类型</strong>
                  <button className="link" onClick={() => update({ kind: '', manual: false })}>
                    重置
                  </button>
                </div>
                <div className="choices">
                  {routeTypes.map((k) => (
                    <button
                      key={k}
                      aria-pressed={q.kind === k}
                      onClick={() => update({ kind: q.kind === k ? '' : k })}
                    >
                      {k === '直连' ? '直接相连' : k}
                    </button>
                  ))}
                </div>
                <label>
                  <input
                    type="checkbox"
                    checked={q.manual}
                    onChange={(e) => update({ manual: e.target.checked })}
                  />
                  仅看可管理的静态路由
                </label>
                <button className="btn primary" onClick={() => setOpen(false)}>
                  完成
                </button>
              </div>
            )}
          </div>
        </div>
      </div>
      {count > 0 && (
        <div className="applied">
          {q.kind && (
            <button onClick={() => update({ kind: '' })}>
              {q.kind}路由 <X size={13} />
            </button>
          )}
          {q.manual && (
            <button onClick={() => update({ manual: false })}>
              可管理的静态路由 <X size={13} />
            </button>
          )}
        </div>
      )}
    </>
  )
}

export function Pagination({
  total,
  page,
  size,
  go,
  resize,
  options = [10, 20, 50, 100],
}: {
  total: number
  page: number
  size: number
  go: (p: number) => void
  resize: (n: number) => void
  options?: number[]
}) {
  const pages = Math.ceil(total / size)
  const numbers = Array.from({ length: pages }, (_, i) => i + 1).filter(
    (p) =>
      p === 1 ||
      p === pages ||
      Math.abs(p - page) <= 1 ||
      (p <= 4 && page <= 3) ||
      (p > pages - 4 && page > pages - 3),
  )
  return (
    <div className="pagination">
      <span>
        共 <strong>{total}</strong> 条路由
      </span>
      <div className="pages">
        <button className="step" disabled={page === 1} aria-label="上一页" onClick={() => go(page - 1)}>
          <ChevronLeft size={16} />
        </button>
        {numbers.map((p, i) => (
          <span key={p}>
            {p - numbers[i - 1] > 1 && <span className="dots">…</span>}
            <button
              aria-label={'第 ' + p + ' 页'}
              aria-current={p === page ? 'page' : undefined}
              onClick={() => go(p)}
            >
              {p}
            </button>
          </span>
        ))}
        <button className="step" disabled={page === pages} aria-label="下一页" onClick={() => go(page + 1)}>
          <ChevronRight size={16} />
        </button>
      </div>
      <Select label="每页条数" value={String(size)} change={(s) => resize(Number(s))}>
        {options.map((n) => (
          <option key={n} value={n}>
            {n} 条 / 页
          </option>
        ))}
      </Select>
    </div>
  )
}

interface TableProps {
  rows: Route[]
  adapters: Adapter[]
  q: Query
  update: (q: Partial<Query>) => void
  order: Order | null
  sort: (order: Order | null) => void
  show: (modal: ModalState) => void
  page: number
  go: (n: number) => void
  size: number
  resize: (n: number) => void
}

export function RouteTable({
  rows,
  adapters,
  q,
  update,
  order,
  sort,
  show,
  page,
  go,
  size,
  resize,
}: TableProps) {
  function heading(label: string, key: SortKey) {
    const active = key === order?.key
    const Icon = active ? (order.asc ? ArrowUp : ArrowDown) : ArrowUpDown
    const next = !active ? { key, asc: true } : order.asc ? { key, asc: false } : null
    return (
      <th aria-sort={!active ? 'none' : order.asc ? 'ascending' : 'descending'}>
        <button className={'sort' + (active ? ' sorted' : '')} onClick={() => sort(next)}>
          {label}
          {key === 'cost' && (
            <CircleHelp className="help-icon" size={14} aria-label="路由跃点数与接口跃点数之和">
              <title>路由跃点数与接口跃点数之和</title>
            </CircleHelp>
          )}
          <Icon size={14} />
        </button>
      </th>
    )
  }
  const activePage = Math.max(1, Math.min(page, Math.ceil(rows.length / size)))
  const start = size * (activePage - 1)
  return (
    <section className="panel routes" aria-label="活动路由表">
      <Filters q={q} update={update} adapters={adapters} />
      <div className="table-scroll">
        <table>
          <thead>
            <tr>
              {heading('目标网络', 'destination')}
              <th>IP 版本</th>
              {heading('网关', 'nextHop')}
              {heading('网络接口', 'interface')}
              {heading('总跃点数', 'cost')}
              <th>路由类型</th>
              {heading('协议', 'protocol')}
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {rows.slice(start, start + size).map((r) => {
              const nic = getAdapter(r, adapters)
              const name = nicName(r, adapters)
              return (
                <tr
                  key={r.id}
                  onClick={(e) => {
                    if (e.detail && window.getSelection()?.type === 'Range') return
                    show({ kind: 'detail', route: r })
                  }}
                >
                  <td>
                    <code className="destination" title={r.destination}>
                      {r.destination}
                    </code>
                  </td>
                  <td>
                    <span className={'family ' + family(r)}>{family(r)}</span>
                  </td>
                  <td>
                    {onLink(r) ? (
                      <span className="onlink" title={'无需经过网关 · ' + r.nextHop}>
                        <Link2 size={15} />
                        直接相连
                      </span>
                    ) : (
                      <code title={r.nextHop}>{r.nextHop}</code>
                    )}
                  </td>
                  <td>
                    <div
                      className={'nic' + (nic && !nic.up ? ' offline' : '')}
                      title={name + (nic && !nic.up ? '（未连接）' : '')}
                    >
                      <NetIcon nic={nic} />
                      <span>{nic ? adapterLabel(nic) : name}</span>
                      <small>#{r.interfaceIndex}</small>
                    </div>
                  </td>
                  <td>
                    <span className="cost" title={'路由 ' + r.metric + ' + 接口 ' + r.interfaceMetric}>
                      {cost(r)}
                    </span>
                    <small className="metric-parts" title="路由 + 接口">
                      = {r.metric} + {r.interfaceMetric}
                    </small>
                  </td>
                  <td>
                    <RouteBadge route={r} />
                  </td>
                  <td>
                    <span className="protocol" title={'Protocol ' + r.protocol + ' · Origin ' + r.origin}>
                      {protocol(r)}
                    </span>
                  </td>
                  <td>
                    <button className="link detail-link" aria-label={'查看 ' + r.destination + ' 详情'}>
                      详情
                      <ChevronRight size={14} />
                    </button>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      {!rows.length ? (
        <Empty label="没有符合条件的路由" reset={() => update(cleanQuery)} />
      ) : (
        <Pagination
          total={rows.length}
          page={activePage}
          size={size}
          go={(p) => {
            go(p)
            const table = document.querySelector('.routes')
            if (table && table.getBoundingClientRect().top < 0) table.scrollIntoView()
          }}
          resize={resize}
        />
      )}
    </section>
  )
}
