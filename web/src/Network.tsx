import { useState } from 'react'
import type { FormEvent } from 'react'
import { ArrowRight, LoaderCircle, ScanSearch, Search, Waypoints } from 'lucide-react'
import type { Adapter, Match, ModalState, Snapshot } from './model'
import { adapterKey, adapterLabel, getAdapter, isDefault, isV6, onLink } from './model'
import { api, message } from './api'
import { Alert, Empty, NetIcon, SearchBox, Segments, Select } from './Shared'
import { Topology } from './TopologyView'

type State = '全部' | '已连接' | '未连接'
function speed(n: number) {
  if (!n) return '—'
  return n >= 1e9 ? +(n / 1e9).toFixed(2) + ' Gbps' : +(n / 1e6).toFixed(2) + ' Mbps'
}

export function Interfaces({
  data,
  onlyUp,
  filter,
}: {
  data: Snapshot
  onlyUp: boolean
  filter: (a: Adapter) => void
}) {
  const [search, setSearch] = useState('')
  const [state, setState] = useState<State>(onlyUp ? '已连接' : '全部')
  const items = data.adapters.filter(
    (a) =>
      (state === '全部' || a.up === (state === '已连接')) &&
      [a.name, adapterLabel(a), a.description, a.mac, '#' + a.index, ...a.addresses].some((v) =>
        v.toLowerCase().includes(search.trim().toLowerCase()),
      ),
  )
  return (
    <div className="adapters">
      <div className="toolbar panel">
        <Segments<State> options={['全部', '已连接', '未连接']} value={state} change={setState} />
        <SearchBox value={search} change={setSearch} placeholder="搜索网络接口、IP 或 MAC 地址" />
      </div>
      <section className="adapter-grid">
        {items.map((a) => (
          <article className="panel adapter" key={adapterKey(a)}>
            <div className="adapter-head">
              <span className="adapter-icon">
                <NetIcon nic={a} size={23} />
              </span>
              <div>
                <h2>
                  {adapterLabel(a)} <small>#{a.index}</small>
                </h2>
                <p>
                  {[...new Set([a.name, a.description])]
                    .filter((s) => s && s !== adapterLabel(a))
                    .join(' · ')}
                </p>
              </div>
              <span className={'badge ' + (a.up ? 'type2' : 'type3')}>{a.up ? '已连接' : '未连接'}</span>
            </div>
            <dl>
              <dt>IPv4 地址</dt>
              <dd>{a.addresses.filter((v) => !isV6(v)).join(' · ') || '—'}</dd>
              <dt>IPv6 地址</dt>
              <dd>{a.addresses.filter(isV6).join(' · ') || '—'}</dd>
              <dt>默认网关</dt>
              <dd>{a.gateways.join(' · ') || '—'}</dd>
              <dt>MAC 地址</dt>
              <dd>{a.mac || '—'}</dd>
              <dt>链路速率</dt>
              <dd>{speed(a.speed)}</dd>
              <dt>MTU</dt>
              <dd>{a.mtu || '—'}</dd>
              <dt title="Windows 接口跃点数">网卡优先级</dt>
              <dd>
                IPv4 {a.ipv4Metric} · IPv6 {a.ipv6Metric}
              </dd>
            </dl>
            <button className="link" onClick={() => filter(a)}>
              查看关联路由 ({data.routes.filter((r) => getAdapter(r, data.adapters) === a).length})
              <ArrowRight size={15} />
            </button>
          </article>
        ))}
      </section>
      {!items.length && (
        <Empty
          label="没有符合条件的网络接口"
          reset={() => {
            setState('全部')
            setSearch('')
          }}
        />
      )}
    </div>
  )
}

interface LookupProps {
  data: Snapshot
  home: boolean
  open: () => void
  show: (s: ModalState) => void
  notify: (s: string) => void
}

function lookupAddress(value: string) {
  // Convert international domain names to their ASCII equivalents. Do not
  // accept URLs, ports, or credentials as implicit domain names.
  if (/[^\x00-\x7F]/.test(value) && !/[\\/:@?#%\s]/.test(value)) {
    try {
      return new URL('http://' + value).hostname
    } catch {
      throw Error('请输入有效的 IP 或域名。')
    }
  }
  return value
}

function routeVersion(data: Snapshot) {
  return data.routes
    .map((r) => r.id + '|' + r.metric + '|' + r.interfaceMetric)
    .sort()
    .join(',')
}

export function Lookup({ data, home, open, show, notify }: LookupProps) {
  const [address, setAddress] = useState('')
  const [error, setError] = useState('')
  const [result, setResult] = useState<{ match: Match; version: string }>()
  const [resolved, setResolved] = useState<string[]>([])
  const [selected, setSelected] = useState('')
  const [busy, setBusy] = useState(false)
  const stale = result && result.version !== routeVersion(data)
  const match = stale ? undefined : result?.match
  const nic = match && getAdapter(match.route, data.adapters)
  const gateway = data.adapters.find((a) => a.up && a.gateways?.length)?.gateways[0]

  async function lookup(value: string, alternate = false) {
    if (busy || !value.trim()) return
    if (!alternate) {
      setAddress(value.trim())
      setResolved([])
    }
    if (home) open()
    setBusy(true)
    setSelected(value)
    setError('')
    setResult(undefined)
    try {
      const found = await api<Match>('lookup', 'POST', { address: lookupAddress(value.trim()) })
      setSelected(found.address)
      if (!alternate) setResolved(found.addresses ?? [])
      setResult({ match: found, version: routeVersion(data) })
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy(false)
    }
  }
  function submit(e: FormEvent) {
    e.preventDefault()
    void lookup(address)
  }
  return (
    <>
      <section className={'panel lookup' + (home ? ' quick' : '')}>
        <div className="lookup-line">
          <div className="lookup-header">
            <div className="adapter-icon">
              <ScanSearch size={23} />
            </div>
            <div>
              <h2>访问这个地址会走哪条路？</h2>
              <p>查看 Windows 选择的网卡和网关</p>
            </div>
          </div>
          <form onSubmit={submit}>
            <input
              type="text"
              required
              aria-label="目标 IP 或域名"
              autoComplete="off"
              spellCheck={false}
              placeholder="输入 IP 或域名，例如 10.20.0.9 或 example.com"
              value={address}
              disabled={busy}
              onChange={(e) => {
                setAddress(e.target.value)
                setError('')
                setResult(undefined)
                setResolved([])
              }}
            />
            <button className="btn primary" disabled={busy || !address.trim()}>
              {busy ? <LoaderCircle size={17} className="spin" /> : <Search size={17} />}查询路由
            </button>
          </form>
        </div>
        {!home && (
          <>
            <div className="lookup-tips">
              {resolved.length > 1 ? (
                <>
                  <span>域名解析出 {resolved.length} 个 IP，切换地址可分别查看路径</span>
                  <Select label="已解析的 IP" value={selected} change={(ip) => void lookup(ip, true)}>
                    {resolved.map((ip) => (
                      <option key={ip} value={ip} disabled={busy}>
                        {ip}
                      </option>
                    ))}
                  </Select>
                </>
              ) : (
                !match &&
                !busy && (
                  <>
                    <span>试一试</span>
                    {Array.from(new Set([gateway, '1.1.1.1', 'example.com'])).map(
                      (ip) =>
                        ip && (
                          <button className="example" type="button" key={ip} onClick={() => void lookup(ip)}>
                            {ip}
                          </button>
                        ),
                    )}
                  </>
                )
              )}
              <span>
                {!match && '域名会通过系统 DNS 解析。'}查询显示电脑选择的路径，无法判断目标是否能连通。
              </span>
            </div>
            {error && <Alert>{error}</Alert>}
            {stale && <Alert>路由表已变化，请重新查询当前路径。</Alert>}
          </>
        )}
      </section>
      {!home && match && (
        <>
          <section className="result" aria-live="polite">
            <Waypoints size={23} />
            <div>
              <h2>
                访问 <strong>{address}</strong> 时，
                {match.route.loopback || nic?.type === 24 ? (
                  <>流量留在本机，无需经过路由器。</>
                ) : (
                  <>
                    会通过{' '}
                    <strong title={nic?.name}>
                      {nic ? adapterLabel(nic) : '网卡 #' + match.route.interfaceIndex}
                    </strong>
                    {onLink(match.route) ? (
                      ' 直接到达目标，无需经过路由器。'
                    ) : (
                      <>
                        ，交给网关 <strong>{match.route.nextHop}</strong> 转发。
                      </>
                    )}
                  </>
                )}
              </h2>
              <div className="result-meta">
                {!!resolved.length && (
                  <span>
                    目标 IP <code>{match.address}</code>
                  </span>
                )}
                <span>
                  本机地址 <code>{match.source}</code>
                </span>
                <span>
                  {isDefault(match.route) ? '使用默认出口' : '匹配网段'}{' '}
                  <code>{match.route.destination}</code>
                </span>
              </div>
            </div>
            <button className="link" onClick={() => show({ kind: 'detail', route: match.route })}>
              路由详情 <ArrowRight size={15} />
            </button>
          </section>
          <Topology data={data} show={show} notify={notify} match={match} />
        </>
      )}
    </>
  )
}
