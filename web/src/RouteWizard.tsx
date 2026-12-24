import { useState } from 'react'
import type { FormEvent } from 'react'
import {
  Building2,
  Check,
  ChevronDown,
  Globe2,
  Info,
  Monitor,
  Route as RouteIcon,
  Shield,
} from 'lucide-react'
import { ChangeFooter } from './ChangeFooter'
import type { Adapter, Draft, Route, Snapshot } from './model'
import { adapterLabel, cost, getAdapter, indexOf, isV6 } from './model'
import { Alert, Select } from './Shared'
import {
  defaultTarget,
  friendlyTarget,
  gatewayIP,
  networkSuggestion,
  suggestPath,
  targetPrefix,
  usableAdapters,
} from './wizard'
import type { Scenario } from './wizard'

const scenarios = [
  { id: 'lan', icon: Building2, name: '访问公司内网', hint: '内网网段或 VPN' },
  { id: 'host', icon: Monitor, name: '指定单个 IP', hint: '让一台设备走指定网卡' },
  { id: 'default', icon: Globe2, name: '调整默认出口', hint: '其他网站从哪儿上网' },
] as const

type Body = {
  destination: string
  interfaceIndex: number
  nextHop: string
  metric: number
  persistent: boolean
}

export function MetricField({
  value,
  change,
  persistent = false,
  disabled = false,
}: {
  value: string
  change: (s: string) => void
  persistent?: boolean
  disabled?: boolean
}) {
  return (
    <label className="field metric-field">
      <span>优先级（数字越小越先走）</span>
      <input
        required
        disabled={disabled}
        type="number"
        min={0}
        max={persistent ? 65535 : 2147483647}
        step="1"
        value={value}
        onChange={(e) => change(e.target.value)}
      />
      <small>
        目标范围相同时，Windows 会把这里的数字和网卡的优先级相加，优先选择总和较小的路径。
        {persistent && '重启后保留的路由最多填 65535。'}
      </small>
    </label>
  )
}

export function RouteSummary({
  destination,
  nextHop,
  interfaceIndex,
  metric,
  persistent,
  nic,
}: {
  destination: string
  nextHop: string
  interfaceIndex: number
  metric: number
  persistent?: boolean
  nic?: Adapter
}) {
  const direct = !nextHop || nextHop === '0.0.0.0' || nextHop === '::'
  return (
    <dl className="details summary">
      <dt>目的地</dt>
      <dd>
        {destination.endsWith('/0') && '默认出口 '}
        <code>{destination}</code>
      </dd>
      <dt>通过网卡</dt>
      <dd>
        {nic?.name ?? '未知网卡'} <span className="muted">#{interfaceIndex}</span>
      </dd>
      <dt>经由网关</dt>
      <dd>{direct ? '直接相连' : <code>{nextHop}</code>}</dd>
      <dt>{persistent === undefined ? '当前优先级' : '优先级'}</dt>
      <dd>{metric}</dd>
      {persistent !== undefined && (
        <>
          <dt>重启电脑后</dt>
          <dd>{persistent ? '保留这条路由' : '不保留'}</dd>
        </>
      )}
    </dl>
  )
}

export function ChangeWarning({
  isDefault,
  warnPersistent = false,
}: {
  isDefault: boolean
  warnPersistent?: boolean
}) {
  if (!isDefault && !warnPersistent) return null
  return (
    <p className={'hint' + (isDefault ? ' caution' : '')}>
      <Info size={16} />
      <span>
        {isDefault && '更改默认出口可能导致电脑断网，请先核对网卡和网关。'}
        {warnPersistent && '如果这条路由设置了重启后保留，保存的配置也会同步更改。'}
      </span>
    </p>
  )
}

interface WizardProps {
  data: Snapshot
  seed?: Draft
  review: boolean
  busy: boolean
  edit: (route: Route) => void
  setReview: (value: boolean) => void
  save: (body: Body) => void
  close: () => void
}

export function RouteWizard({ data, seed, review, busy, edit, setReview, save, close }: WizardProps) {
  const [scene, setScene] = useState<Scenario>(() => {
    if (seed?.destination?.endsWith('/0')) return 'default'
    if (seed?.destination && targetPrefix(seed.destination)?.endsWith(seed.v6 ? '/128' : '/32')) return 'host'
    return 'lan'
  })
  const [path, setPath] = useState<Draft>(
    () => seed ?? suggestPath(data, scene, !usableAdapters(data, false).length),
  )
  const [destination, setDestination] = useState(seed?.destination ?? '')
  const [metric, setMetric] = useState('5')
  const [persistent, setPersistent] = useState(false)
  const [advanced, setAdvanced] = useState(false)
  const [validation, setValidation] = useState('')
  const { v6, interfaceIndex, nextHop } = path
  const adapters = usableAdapters(data, v6)
  const nic = adapters.find((a) => indexOf(a, v6) === interfaceIndex)
  const prefix = targetPrefix(destination)
  const gateway = gatewayIP(nextHop, v6, interfaceIndex)
  const direct = gateway === '0.0.0.0' || gateway === '::'
  const isDefault = prefix === defaultTarget(v6)
  const correction = prefix && networkSuggestion(prefix)
  const sameTarget = data.routes.filter((r) => r.destination === prefix)
  const existing = sameTarget.find((r) => r.interfaceIndex === interfaceIndex && r.nextHop === gateway)
  const others = sameTarget.filter((r) => r !== existing && getAdapter(r, adapters))
  const total = Number(metric) + (v6 ? (nic?.ipv6Metric ?? 0) : (nic?.ipv4Metric ?? 0))
  const lessPreferred = others.some((r) => cost(r) <= total)
  const body = {
    destination: destination.trim(),
    interfaceIndex,
    nextHop: nextHop.trim(),
    metric: Number(metric),
    persistent,
  }

  function chooseScenario(nextScene: Scenario) {
    if (scene === nextScene) return
    setValidation('')
    setScene(nextScene)
    // Changing the purpose of a path picked on the map should not discard
    // the explicitly chosen adapter or gateway.
    const keepTarget = scene !== 'default' && (nextScene === 'lan' || prefix?.endsWith(v6 ? '/128' : '/32'))
    setDestination(nextScene === 'default' ? defaultTarget(v6) : keepTarget ? destination : '')
    if (!seed) setPath(suggestPath(data, nextScene, v6))
    setPersistent(false)
    setAdvanced(false)
    setMetric('5')
  }
  function changeDestination(value: string) {
    setDestination(value)
    const version = isV6(value) || (!value.includes('.') && v6)
    if (version !== v6) setPath(suggestPath(data, scene, version, nic))
  }
  function submit(e: FormEvent) {
    e.preventDefault()
    if (busy || existing) return
    if (!prefix) return setValidation('请填写完整的 IP 地址或网段，例如 10.20.0.8 或 10.20.0.0/16。')
    if (scene === 'host' && !prefix.endsWith(v6 ? '/128' : '/32'))
      return setValidation('这里只能指定单个 IP。要添加整个网段，请选择“访问公司内网”。')
    if (correction) return setValidation('网段应从第一个地址开始，请改用 ' + correction + '。')
    if (!nic) return setValidation('请选择已连接的网卡。')
    if (!gateway)
      return setValidation('请填写与目标同为 ' + (v6 ? 'IPv6' : 'IPv4') + ' 的网关地址，直接相连时请留空。')
    if (!direct && nic.addresses.some((ip) => ip.split('/')[0] === gateway))
      return setValidation('网关不能填写这张网卡自己的 IP。直接相连时请留空。')
    const max = persistent ? 65535 : 2147483647
    if (!metric || !Number.isInteger(body.metric) || body.metric < 0 || body.metric > max) {
      setAdvanced(true)
      return setValidation('请在高级选项中把优先级设为 0 到 ' + max + ' 之间的整数。')
    }
    if (review) save(body)
    else setReview(true)
  }

  const preview = (
    <div className="route-preview" aria-live="polite">
      <strong>
        <RouteIcon size={15} />
        生效效果
      </strong>
      {existing ? (
        <p>
          {existing.editable
            ? '已经有这条路径。可以直接修改它的优先级，或选择其他网卡或网关。'
            : 'Windows 已经在维护这条路径。如需改走其他出口，请选择另一张网卡或网关。'}
        </p>
      ) : !prefix || correction ? (
        <p>填好目的地后，这里会显示流量将从哪里走。</p>
      ) : !nic ? (
        <p>请选择一张能访问该地址的网卡。</p>
      ) : !gateway ? (
        <p>请检查网关地址，直接相连时可留空。</p>
      ) : (
        <p>
          访问 <b>{friendlyTarget(prefix)}</b> 时，
          {lessPreferred ? '如果 Windows 选中这条路径，' : ''}
          流量会通过 <b title={nic.name}>{adapterLabel(nic)}</b>
          {direct ? (
            ' 直接发往目标，不经过路由器。'
          ) : (
            <>
              {' '}
              交给 <b>{nextHop.trim()}</b> 转发。
            </>
          )}
          {lessPreferred && (
            <span className="priority-note">
              已有路径的优先级相同或更高，Windows 可能仍会使用原来的路径。
            </span>
          )}
        </p>
      )}
    </div>
  )

  return (
    <form className="route-wizard" onSubmit={submit} noValidate onChange={() => setValidation('')}>
      {review ? (
        <>
          <RouteSummary {...body} destination={prefix!} nextHop={direct ? '' : body.nextHop} nic={nic} />
          {preview}
          <ChangeWarning isDefault={isDefault} />
          <ChangeFooter
            action="add"
            elevated={data.elevated}
            busy={busy}
            disabled={!!existing}
            back={() => setReview(false)}
          />
        </>
      ) : (
        <>
          <div className="scenario-cards" role="group" aria-label="常用场景">
            {scenarios.map(({ id, icon: Icon, name, hint }) => (
              <button
                key={id}
                type="button"
                aria-label={name}
                aria-pressed={scene === id}
                onClick={() => chooseScenario(id)}
              >
                <Icon size={19} />
                <strong>{name}</strong>
                <small>{hint}</small>
                {scene === id && <Check className="scenario-check" size={15} />}
              </button>
            ))}
          </div>
          {scene === 'default' ? (
            <label className="field">
              <span>其他所有网站（默认出口）</span>
              <Select label="选择默认出口" value={destination} change={changeDestination}>
                <option value="0.0.0.0/0">IPv4 · 0.0.0.0/0</option>
                <option value="::/0">IPv6 · ::/0</option>
              </Select>
            </label>
          ) : (
            <label className="field">
              <span>要去哪个 IP 或网段</span>
              <input
                aria-label="要去哪个 IP 或网段"
                type="text"
                required
                autoComplete="off"
                spellCheck={false}
                placeholder={
                  scene === 'host' ? '例如 10.20.0.8 或 2001:db8::1' : '例如 10.20.0.0/16 或 2001:db8::/64'
                }
                value={destination}
                onChange={(e) => changeDestination(e.target.value)}
              />
              <small>
                {scene === 'host'
                  ? '直接输入一个 IP，这条规则只对该地址生效。'
                  : '可以只填一个 IP。要访问公司内网，请先连接 VPN 或公司网络。'}
              </small>
            </label>
          )}
          <div className="path-fields">
            <label className="field" title={nic?.name}>
              <span>通过哪张网卡</span>
              <Select
                label="添加到网络接口"
                value={String(nic ? interfaceIndex : 0)}
                change={(value) => {
                  if (Number(value) === interfaceIndex) return
                  const selected = adapters.find((a) => indexOf(a, v6) === Number(value))
                  setPath(
                    selected
                      ? suggestPath(data, scene, v6, selected)
                      : { v6, interfaceIndex: 0, nextHop: '' },
                  )
                }}
              >
                <option value="0">选择已连接的 {v6 ? 'IPv6' : 'IPv4'} 网卡</option>
                {adapters.map((a) => (
                  <option key={indexOf(a, v6)} value={indexOf(a, v6)}>
                    {adapterLabel(a)} · #{indexOf(a, v6)} · {a.addresses.find((ip) => isV6(ip) === v6)}
                  </option>
                ))}
              </Select>
            </label>
            <label className="field">
              <span title="负责把流量转发出去的下一站">经由网关 / 路由器</span>
              <input
                type="text"
                aria-label="经由网关 / 路由器"
                placeholder="输入网关地址，直接相连请留空"
                autoComplete="off"
                spellCheck={false}
                value={nextHop}
                onChange={(e) => setPath({ ...path, nextHop: e.target.value })}
              />
              <small>留空表示直接相连，不经过路由器。</small>
            </label>
          </div>
          {!existing && (
            <>
              <div className="wizard-settings">
                <button
                  type="button"
                  aria-expanded={advanced}
                  aria-controls="advanced"
                  onClick={() => setAdvanced(!advanced)}
                >
                  高级选项 <ChevronDown size={15} />
                </button>
                <label className="persist-switch">
                  重启电脑后保留
                  <input
                    type="checkbox"
                    checked={persistent}
                    onChange={(e) => setPersistent(e.target.checked)}
                  />
                </label>
              </div>
              <div id="advanced" hidden={!advanced}>
                <MetricField value={metric} change={setMetric} persistent={persistent} />
              </div>
            </>
          )}
          {preview}
          {validation && <Alert>{validation}</Alert>}
          <footer>
            {!data.elevated && (
              <span className="preview-permission">
                <Shield size={15} aria-hidden="true" />
                填写和预览无需授权
              </span>
            )}
            <button className="btn" type="button" onClick={close}>
              取消
            </button>
            {existing?.editable ? (
              <button type="button" className="btn primary" onClick={() => edit(existing)}>
                修改优先级
              </button>
            ) : (
              <button type="submit" className="btn primary" disabled={!!existing}>
                下一步
              </button>
            )}
          </footer>
        </>
      )}
    </form>
  )
}
