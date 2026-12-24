import { useEffect, useRef } from 'react'
import type { ReactNode } from 'react'
import {
  Cable,
  Check,
  ChevronDown,
  CircleAlert,
  Network,
  Repeat2,
  Search,
  Unplug,
  Wifi,
  X,
} from 'lucide-react'
import {
  adapterLabel,
  cost,
  family,
  getAdapter,
  isDefault,
  kind,
  nicName,
  onLink,
  protocol,
  routeTypes,
} from './model'
import type { Adapter, Route } from './model'

export function NetIcon({ nic, size = 16 }: { nic?: Adapter; size?: number }) {
  const Icon =
    nic && !nic.up
      ? Unplug
      : nic?.type === 71
        ? Wifi
        : nic?.type === 24
          ? Repeat2
          : nic?.type === 6
            ? Network
            : Cable
  return <Icon size={size} aria-hidden="true" />
}

export function RouteBadge({ route }: { route: Route }) {
  const label = kind(route)
  return (
    <span className={'badge type' + routeTypes.indexOf(label)}>{label === '直连' ? '直接相连' : label}</span>
  )
}

export function Details({ r, adapters }: { r: Route; adapters: Adapter[] }) {
  const nic = getAdapter(r, adapters)
  const origin = ['手动', '系统预设', 'DHCP', '路由器通告', '6to4'][r.origin] ?? r.origin
  return (
    <dl className="details">
      <dt>要去的地址</dt>
      <dd>
        {isDefault(r) && <span title="没有单独指定去向的流量会使用默认出口">其他所有网站（默认出口）</span>}
        <code>{r.destination}</code>
      </dd>
      <dt title="负责把流量转发出去的下一站">经由网关</dt>
      <dd>{onLink(r) ? '直接相连，不经过路由器' : <code>{r.nextHop}</code>}</dd>
      <dt>通过的网卡</dt>
      <dd>
        <NetIcon nic={nic} />
        {nic && adapterLabel(nic) !== nic.name && adapterLabel(nic) + ' · '}
        {nicName(r, adapters)} <span className="muted">#{r.interfaceIndex}</span>
      </dd>
      <dt>路由类型</dt>
      <dd>
        <RouteBadge route={r} />
        {family(r)}
      </dd>
      <dt>路由协议 / 来源</dt>
      <dd>
        {protocol(r)} / {origin}
      </dd>
      <dt title="Windows 总跃点数">优先级</dt>
      <dd>
        {cost(r)}（路由 {r.metric} + 网卡 {r.interfaceMetric}）<small>匹配范围相同时，数字越小越优先。</small>
      </dd>
    </dl>
  )
}

export function SearchBox({
  value,
  change,
  placeholder,
}: {
  value: string
  change: (v: string) => void
  placeholder: string
}) {
  const search = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const handle = (e: KeyboardEvent) => {
      if (e.key !== '/' || document.querySelector('dialog[open]') || e.target instanceof HTMLInputElement)
        return
      e.preventDefault()
      search.current?.focus()
    }
    document.addEventListener('keydown', handle)
    return () => document.removeEventListener('keydown', handle)
  }, [])
  return (
    <label className="search">
      <Search size={17} />
      <input
        type="text"
        ref={search}
        placeholder={placeholder}
        aria-label={placeholder}
        value={value}
        onChange={(e) => change(e.target.value)}
      />
      {value ? (
        <button className="clear icon-button" aria-label="清空搜索" onClick={() => change('')}>
          <X size={15} />
        </button>
      ) : (
        <kbd>/</kbd>
      )}
    </label>
  )
}

export function Select({
  label,
  value,
  change,
  children,
}: {
  label: string
  value: string
  change: (v: string) => void
  children: ReactNode
}) {
  return (
    <span className="select">
      <select aria-label={label} value={value} onChange={(e) => change(e.target.value)}>
        {children}
      </select>
      <ChevronDown size={15} />
    </span>
  )
}

export function Segments<T extends string>({
  options,
  value,
  change,
}: {
  options: T[]
  value: T
  change: (s: T) => void
}) {
  return (
    <div className="segments">
      {options.map((o) => (
        <button key={o} aria-pressed={o === value} onClick={() => change(o)}>
          {o}
        </button>
      ))}
    </div>
  )
}

export function Empty({ label, reset }: { label: string; reset?: () => void }) {
  return (
    <div className="empty">
      <Search size={30} />
      <strong>{label}</strong>
      {reset && (
        <button className="link" onClick={reset}>
          清空筛选条件
        </button>
      )}
    </div>
  )
}

export function Alert({ children, ok = false }: { children: ReactNode; ok?: boolean }) {
  return (
    <div role={ok ? 'status' : 'alert'} className={ok ? 'notice success' : 'notice error'}>
      {ok ? <Check size={18} /> : <CircleAlert size={18} />}
      {children}
    </div>
  )
}
