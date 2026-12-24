import test from 'node:test'
import assert from 'node:assert/strict'
import {
  adapterKey,
  adapterLabel,
  cleanQuery,
  cost,
  getAdapter,
  kind,
  matches,
  nicName,
  protocol,
  routesCSV,
  sortRoutes,
} from '../src/model.ts'

// Intentionally overlap the IPv4 and IPv6 indices of different adapters.
const adapters = [
  { index: 4, ipv6Index: 7, name: 'VPN 10' },
  { index: 7, ipv6Index: 4, name: 'VPN 2' },
]
const route = {
  id: 'v4',
  destination: '192.0.2.0/24',
  nextHop: '192.0.2.1',
  interfaceIndex: 4,
  metric: 2,
  interfaceMetric: 25,
  protocol: 3,
  origin: 0,
  loopback: false,
  editable: true,
}
const v6 = {
  ...route,
  id: 'v6',
  destination: '2001:db8::/32',
  nextHop: 'fe80::1',
  interfaceIndex: 7,
}
const gateway = {
  ...route,
  id: 'default',
  destination: '0.0.0.0/0',
  interfaceIndex: 7,
  metric: 5,
  interfaceMetric: 1,
  protocol: 19,
  origin: 2,
  editable: false,
}

test('filters by IP family and adapter, including distinct IPv6 indices', () => {
  const orphan = { ...v6, id: 'missing', interfaceIndex: 42 }
  const rows = [route, v6, gateway, orphan]
  const filter = (options) => rows.filter((r) => matches(r, adapters, { ...cleanQuery, ...options }))
  assert.deepEqual(filter({}), rows)
  assert.deepEqual(filter({ family: 'IPv4' }), [route, gateway])
  assert.deepEqual(filter({ family: 'IPv6' }), [v6, orphan])
  const nic = adapterKey(adapters[0])
  assert.deepEqual(filter({ nic }), [route, v6])
  assert.deepEqual(filter({ family: 'IPv6', nic }), [v6])
  assert.equal(getAdapter(orphan, adapters), undefined)
  assert.equal(nicName(orphan, adapters), '接口 42')
})

test('combines textual search, manual, and type filters', () => {
  const filter = (options) =>
    [route, v6, gateway].filter((r) => matches(r, adapters, { ...cleanQuery, ...options }))
  assert.deepEqual(filter({ search: '  vpn 10 ' }), [route, v6])
  assert.deepEqual(filter({ search: '#7', manual: true }), [v6])
  assert.deepEqual(filter({ search: 'FE80::' }), [v6])
  assert.deepEqual(filter({ search: 'dhcp', kind: '默认' }), [gateway])
  assert.deepEqual(filter({ kind: '默认', manual: true }), [])
  assert.equal(matches({ ...route, interfaceIndex: 42 }, adapters, { ...cleanQuery, search: '#4' }), false)
})

test('identifies virtual adapters without losing the original Windows names', () => {
  const vm = (id) => ({ ...adapters[0], name: 'VMware Network Adapter VMnet' + id })
  assert.equal(adapterLabel(vm(1)), '虚拟网卡 VMnet1')
  assert.equal(adapterLabel(vm(8)), '虚拟网卡 VMnet8')
  assert.equal(adapterLabel({ ...vm(1), name: 'WLAN 2' }), 'Wi-Fi 2')
  assert.equal(adapterLabel({ ...vm(1), name: '以太网 2' }), '有线网 2')
  assert.ok(matches(route, [vm(8)], { ...cleanQuery, search: '虚拟网卡' }))
  assert.ok(routesCSV([route], [vm(8)]).includes(vm(8).name))
  assert.deepEqual(sortRoutes([gateway, route], adapters, { key: 'protocol', asc: true }), [route, gateway])
})

test('distinguishes default, local, multicast, and on-link routes', () => {
  const local = { ...v6, nextHop: '::', protocol: 2, editable: false }
  assert.equal(kind({ ...local, destination: '::/0' }), '默认')
  assert.equal(kind({ ...local, destination: '::1/128', loopback: true }), '本机')
  assert.equal(kind({ ...local, destination: 'ff00::/8' }), '多播')
  assert.equal(kind({ ...local, destination: '224.0.0.0/4', nextHop: '0.0.0.0' }), '多播')
  assert.equal(kind(local), '直连')
  assert.equal(kind(route), '静态')
  assert.equal(protocol({ ...route, protocol: 19 }), 'DHCP')
  assert.equal(protocol({ ...route, protocol: 16 }), 'EIGRP')
})

test('sorts IPs numerically by family, address, and mask without mutating input', () => {
  const expected = [
    '10.2.0.0/16',
    '10.10.0.0/16',
    '::/0',
    '::1/128',
    '2001:db8::/32',
    '2001:db8::/64',
    '2001:db8::f/128',
    '2001:db8::10/128',
    '2001:db8:1:2:3:4:5:6/128',
    'fe80::/64',
  ]
  const input = Object.freeze([...expected].reverse().map((destination) => ({ ...route, destination })))
  for (const asc of [true, false]) {
    const output = sortRoutes(input, adapters, { key: 'destination', asc })
    assert.deepEqual(
      output.map((r) => r.destination),
      asc ? expected : [...expected].reverse(),
    )
  }
})

test('sorts compressed IPv6 next hops and numeric interface names', () => {
  const hops = ['fe80::10', 'fe80::2', '::', 'fe80::f'].map((nextHop) => ({ ...v6, nextHop }))
  const output = sortRoutes(hops, adapters, { key: 'nextHop', asc: true })
  assert.deepEqual(
    output.map((r) => r.nextHop),
    ['::', 'fe80::2', 'fe80::f', 'fe80::10'],
  )
  assert.deepEqual(sortRoutes([route, gateway], adapters, { key: 'interface', asc: true }), [gateway, route])
})

test('default order prioritizes connected adapters without hiding other routes', () => {
  const connected = [
    { ...adapters[0], up: true },
    { ...adapters[1], up: false },
  ]
  assert.deepEqual(sortRoutes([gateway, v6, route], connected, null), [route, v6, gateway])
})

test('effective cost combines route and interface metrics without signed overflow', () => {
  const free = { ...v6, metric: 0, interfaceMetric: 0 }
  assert.equal(cost(route), 27)
  assert.equal(cost(free), 0)
  assert.equal(cost({ metric: 2147483647, interfaceMetric: 2147483647 }), 4294967294)
  const rows = [route, gateway, free]
  assert.deepEqual(sortRoutes(rows, adapters, { key: 'cost', asc: true }), [free, gateway, route])
  assert.deepEqual(sortRoutes(rows, adapters, null), [gateway, free, route])
})

test('CSV includes UTF-8 BOM, columns, CRLF records, and escaped multi-line adapter names', () => {
  const nics = [{ ...adapters[0], name: 'VPN, "内网"\r\nA' }]
  const header =
    '\uFEFF"目标网络","IP 版本","下一跳","网络接口","接口索引","路由跃点数","接口跃点数","总跃点数","路由类型","路由协议"'
  assert.equal(routesCSV([], nics), header)
  assert.equal(
    routesCSV([route], nics),
    header + '\r\n"192.0.2.0/24","IPv4","192.0.2.1","VPN, ""内网""\r\nA","4","2","25","27","静态","网络管理"',
  )
})

test('CSV prevents adapter names from being interpreted as formulas', () => {
  for (const name of ['=1+2', ' +1', '-2', '@SUM(A1)', '\tvalue', '\rvalue', '\nvalue']) {
    const text = routesCSV([v6], [{ ...adapters[0], name }])
    assert.ok(text.includes(`,"'${name}","7",`))
  }
})
