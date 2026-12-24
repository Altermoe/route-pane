import { chromium } from 'playwright-core'
import { resolve } from 'node:path'
import { mkdir } from 'node:fs/promises'
// Local documentation captures use a synthetic snapshot. No server is started.
await mkdir('docs', { recursive: true })
await mkdir('artifacts', { recursive: true })
const adapters = [
  [12, '以太网', 6, 15],
  [6, 'Wi-Fi', 71, 35],
  [18, '办公 VPN', 131, 5],
  [1, 'Loopback', 24, 75],
  [24, 'VMware Network Adapter VMnet1', 6, 25],
  [28, 'VMware Network Adapter VMnet8', 6, 25],
].map(([index, name, type, ipv4Metric], i) => ({
  index,
  ipv6Index: index,
  name,
  type,
  up: i < 5,
  description: [
    'Intel Ethernet',
    'Intel Wireless',
    'WireGuard Tunnel',
    'Loopback',
    'VMware Virtual Ethernet',
    'VMware Virtual Ethernet',
  ][i],
  mtu: 1500,
  mac: '',
  ipv4Metric,
  ipv6Metric: ipv4Metric,
  addresses: [],
  gateways: [],
}))
const routes = []
function add(i, destination, nextHop = '', metric = 256, loopback = false) {
  const a = adapters[i],
    editable = !!nextHop
  routes.push({
    id: 'r' + routes.length,
    destination,
    nextHop: nextHop || (destination.includes(':') ? '::' : '0.0.0.0'),
    interfaceIndex: a.index,
    metric,
    interfaceMetric: a.ipv4Metric,
    protocol: editable ? 3 : 2,
    origin: 0,
    loopback,
    editable,
  })
}
add(0, '0.0.0.0/0', '192.168.1.1', 0)
add(1, '::/0', 'fe80::1', 0)
add(2, '10.20.0.0/16', '10.8.0.1', 3)
add(2, '172.16.0.0/12', '10.8.0.1', 8)
add(0, '192.168.1.0/24')
add(2, '10.8.0.0/24')
add(1, '2001:db8:1::/64')
add(1, '192.168.50.0/24')
add(3, '127.0.0.0/8')
for (const [i, ip] of [
  [0, '192.168.1.21'],
  [1, '192.168.50.28'],
  [2, '10.8.0.12'],
  [3, '127.0.0.1'],
  [4, '192.168.80.1'],
  [5, '192.168.91.1'],
]) {
  adapters[i].addresses = [ip + '/24']
  adapters[i].gateways = routes
    .filter((r) => r.interfaceIndex === adapters[i].index && r.editable)
    .map((r) => r.nextHop)
    .slice(0, 1)
  add(i, ip + '/32', '', 256, true)
  if (i !== 3) add(i, 'fe80::/64')
  add(i, '224.0.0.0/4')
  add(i, 'ff00::/8')
  add(i, '255.255.255.255/32')
}
add(3, '::1/128', '', 256, true)
adapters[1].addresses.push('2001:db8:1::41/64')
routes[0].protocol = 19
routes[0].origin = 2
routes[0].editable = false
routes[1].protocol = 4
routes[1].origin = 3
routes[1].editable = false
const browser = await chromium.launch({ channel: process.env.BROWSER_CHANNEL || 'msedge', headless: true })
try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 920 }, locale: 'zh-CN' })
  await page.route('**/*', async (req) => {
    const p = new URL(req.request().url()).pathname
    if (p === '/api/lookup')
      return req.fulfill({ json: { source: '10.8.0.12', route: routes[2], address: '10.20.0.9' } })
    if (p === '/api/snapshot') return req.fulfill({ json: { adapters, routes, elevated: false } })
    if (p === '/api/retention') return req.fulfill({ json: { metric: null } })
    if (p === '/') return req.fulfill({ path: resolve('web/index.html') })
    if (p.startsWith('/assets/')) return req.fulfill({ path: resolve('web' + p) })
    await req.abort()
  })
  const shot = (name) => page.screenshot({ path: 'artifacts/' + name + '.png', fullPage: true })
  const click = (name) => page.getByRole('button', { name, exact: true }).click()
  await page.goto('http://127.0.0.1:39177/#demo')
  await page.locator('.target-node').first().waitFor()
  await shot('desktop')
  await page.screenshot({ path: 'docs/topology.png', fullPage: true })
  await shot('graph')
  await page.locator('.target-node .node-body').first().click()
  await shot('detail')
  await page.keyboard.press('Escape')
  await page.locator('.heading .primary').click()
  await page.getByLabel('要去哪个 IP 或网段').fill('10.30.0.0/16')
  await shot('add')
  await page.screenshot({ path: 'docs/add.png' })
  await click('下一步')
  await page.getByRole('button', { name: '授权并添加' }).waitFor()
  await shot('add-confirm')
  await page.getByRole('dialog').screenshot({ path: 'docs/add-confirm.png' })
  await page.keyboard.press('Escape')
  await click('路由表')
  await page.locator('.destination').first().waitFor()
  await page.screenshot({ path: 'docs/routes.png', fullPage: true })
  await page.setViewportSize({ width: 1024, height: 768 })
  await shot('small')
  await page.setViewportSize({ width: 390, height: 844 })
  await shot('mobile')
  await page.setViewportSize({ width: 1440, height: 920 })
  await page.getByRole('navigation').getByRole('button', { name: '网络接口' }).click()
  await shot('interfaces')
  await click('路由查询')
  await page.getByLabel('目标 IP 或域名').fill('10.20.0.9')
  await click('查询路由')
  await page.locator('.result').waitFor()
  await shot('lookup')
  await page.screenshot({ path: 'docs/lookup.png', fullPage: true })
  await page.setViewportSize({ width: 390, height: 844 })
  await shot('lookup-mobile')
  await click('拓扑图')
  await shot('graph-mobile')
  await page.locator('.heading .primary').click()
  await shot('add-mobile')
  await page.getByLabel('要去哪个 IP 或网段').fill('10.30.0.0/16')
  await click('下一步')
  await page.getByRole('button', { name: '授权并添加' }).waitFor()
  await shot('add-confirm-mobile')
} finally {
  await browser.close()
}
