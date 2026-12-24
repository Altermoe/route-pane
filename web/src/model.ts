export interface Adapter {
  index: number
  ipv6Index: number
  name: string
  description: string
  type: number
  up: boolean
  addresses: string[]
  gateways: string[]
  mac: string
  mtu: number
  speed: number
  ipv4Metric: number
  ipv6Metric: number
}

export interface Route {
  id: string
  destination: string
  nextHop: string
  interfaceIndex: number
  metric: number
  interfaceMetric: number
  protocol: number
  origin: number
  loopback: boolean
  editable: boolean
}

export interface Snapshot {
  routes: Route[]
  adapters: Adapter[]
  elevated: boolean
  undo?: { id: string; description: string }
}
export interface Match {
  route: Route
  source: string
  address: string
  addresses?: string[]
}
export type View = 'routes' | 'topology' | 'adapters' | 'lookup'
export type Mode = 'detail' | 'edit' | 'delete'
export interface Draft {
  interfaceIndex: number
  nextHop: string
  v6: boolean
  destination?: string
}
export type ModalState =
  | { kind: Mode; route: Route }
  | { kind: 'add'; seed?: Draft }
  | { kind: 'undo'; undo: NonNullable<Snapshot['undo']> }
  | { kind: 'verify'; message: string }
  | { kind: 'access' | 'settings' }
export type Family = '全部' | 'IPv4' | 'IPv6'
export type SortKey = 'destination' | 'nextHop' | 'interface' | 'cost' | 'protocol'
export type Order = { key: SortKey; asc: boolean }
export type Query = { search: string; family: Family; nic: string; kind: string; manual: boolean }
export const cleanQuery: Query = { search: '', family: '全部', nic: '', kind: '', manual: false }
export const routeTypes = ['默认', '静态', '直连', '本机', '多播', '动态']
export const isV6 = (address: string) => address.includes(':')
export const family = (r: Route) => (isV6(r.destination) ? 'IPv6' : 'IPv4')
export const onLink = (r: Route) => r.nextHop === '0.0.0.0' || r.nextHop === '::'
export const isDefault = (r: Route) => r.destination === '0.0.0.0/0' || r.destination === '::/0'
export const cost = (r: Route) => r.metric + r.interfaceMetric
export const adapterKey = (a: Adapter) => a.index + '-' + a.ipv6Index
export const indexOf = (a: Adapter, v6: boolean) => (v6 ? a.ipv6Index : a.index)
export const getAdapter = (r: Route, adapters: Adapter[]) =>
  adapters.find((a) => indexOf(a, isV6(r.destination)) === r.interfaceIndex)
export const nicName = (r: Route, adapters: Adapter[]) =>
  getAdapter(r, adapters)?.name || '接口 ' + r.interfaceIndex
// Preserve the identifying part of virtual adapters. Keep the full OS name
// available to details, CSV, and text search.
export function adapterLabel(a: Adapter): string {
  const name = a.name.trim()
  const vmnet = (name + ' ' + (a.description ?? '')).match(/\bVMnet(\d+)\b/i)
  if (vmnet) return '虚拟网卡 VMnet' + vmnet[1]
  const bridge = name.match(/^vEthernet\s*\((.+)\)$/i)
  if (bridge) return '虚拟网卡 ' + bridge[1]
  if (a.type === 24) return '本机回环'
  if (/^(WLAN|无线网络连接|Wi-Fi)( \d+)?$/i.test(name)) return name.replace(/^WLAN|无线网络连接/i, 'Wi-Fi')
  if (/^(Ethernet|以太网)( \d+)?$/i.test(name)) return name.replace(/^Ethernet|以太网/i, '有线网')
  return name || '网卡 #' + a.index
}
export function kind(r: Route): string {
  if (isDefault(r)) return '默认'
  if (r.editable) return '静态'
  if (r.loopback) return '本机'
  if (/^(22[4-9]|23[0-9])\.|^ff/i.test(r.destination)) return '多播'
  return onLink(r) ? '直连' : '动态'
}
export function protocol(r: Route): string {
  const protocols: Record<number, string> = {
    1: '其他',
    2: '本地',
    3: '网络管理',
    4: 'ICMP',
    8: 'RIP',
    13: 'OSPF',
    14: 'BGP',
    16: 'EIGRP',
    17: 'DVMRP',
    18: 'RPL',
    19: 'DHCP',
    10002: '自动静态',
    10006: '静态',
    10007: '静态',
  }
  return protocols[r.protocol] ?? '协议 ' + r.protocol
}

export function matches(r: Route, adapters: Adapter[], q: Query) {
  if (q.family !== '全部' && family(r) !== q.family) return false
  if ((q.kind && kind(r) !== q.kind) || (q.manual && !r.editable)) return false
  const nic = getAdapter(r, adapters)
  if (q.nic && (!nic || adapterKey(nic) !== q.nic)) return false
  const term = q.search.toLowerCase().trim()
  if (/^#\d+$/.test(term)) return r.interfaceIndex === Number(term.slice(1))
  return (
    !term ||
    [
      r.destination,
      r.nextHop,
      nic?.name,
      nic?.description,
      nic && adapterLabel(nic),
      '#' + r.interfaceIndex,
      protocol(r),
      kind(r),
      onLink(r) ? '直接相连' : '',
    ].some((s) => s?.toLowerCase().includes(term))
  )
}

// Compare IPv6 hextets after expanding the compressed zero run.
function parts(ip: string) {
  const [addr, mask] = ip.split('/')
  if (!isV6(addr)) return [...addr.split('.').map(Number), Number(mask ?? 32)]
  const [left, right] = addr.split('::').map((s) => (s ? s.split(':').map((x) => parseInt(x, 16)) : []))
  const groups = right ? [...left, ...Array(8 - left.length - right.length).fill(0), ...right] : left
  return [...groups, Number(mask ?? 128)]
}

function compareIP(a: string, b: string) {
  if (isV6(a) !== isV6(b)) return isV6(a) ? 1 : -1
  const aa = parts(a),
    bb = parts(b)
  for (let i = 0; i < aa.length; i++) if (aa[i] !== bb[i]) return aa[i] - bb[i]
  return 0
}
function rank(r: Route, adapters: Adapter[]) {
  const group = ['默认', '静态', '动态', '直连', '本机', '多播'].indexOf(kind(r))
  return group + (getAdapter(r, adapters)?.up ? 0 : 6)
}
export function sortRoutes(routes: Route[], adapters: Adapter[], order: Order | null) {
  return routes.slice().sort((a, b) => {
    if (order) {
      let d: number
      switch (order.key) {
        case 'cost':
          d = cost(a) - cost(b)
          break
        case 'protocol':
          d = a.protocol - b.protocol || a.origin - b.origin
          break
        case 'interface':
          d = nicName(a, adapters).localeCompare(nicName(b, adapters), 'zh-CN', { numeric: true })
          break
        default:
          d = compareIP(a[order.key], b[order.key])
      }
      if (d) return order.asc ? d : -d
    }
    return (
      rank(a, adapters) - rank(b, adapters) ||
      cost(a) - cost(b) ||
      compareIP(a.destination, b.destination) ||
      a.interfaceIndex - b.interfaceIndex
    )
  })
}

function csvCell(value: string | number) {
  const s = String(value)
  const prefix = /^[\s]*[=+@-]|^[\t\r\n]/.test(s) ? "'" : ''
  return '"' + prefix + s.replaceAll('"', '""') + '"'
}
export function routesCSV(rows: Route[], adapters: Adapter[]) {
  const header = [
    '目标网络',
    'IP 版本',
    '下一跳',
    '网络接口',
    '接口索引',
    '路由跃点数',
    '接口跃点数',
    '总跃点数',
    '路由类型',
    '路由协议',
  ]
  const data = rows.map((r) => [
    r.destination,
    family(r),
    r.nextHop,
    nicName(r, adapters),
    r.interfaceIndex,
    r.metric,
    r.interfaceMetric,
    cost(r),
    kind(r),
    protocol(r),
  ])
  return '\uFEFF' + [header, ...data].map((row) => row.map(csvCell).join(',')).join('\r\n')
}
