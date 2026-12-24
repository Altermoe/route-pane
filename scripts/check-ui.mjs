import { chromium } from 'playwright-core'
import { spawn } from 'node:child_process'
import { createInterface } from 'node:readline'
import { once } from 'node:events'
import { readFile } from 'node:fs/promises'
import { resolve } from 'node:path'
import assert from 'node:assert/strict'
import { checkTopology } from './check-topology.mjs'

const host = spawn(resolve(process.env.ROUTEPANE_EXE || 'bin/RoutePane.exe'), ['-no-browser'], {
  windowsHide: true,
})
const lines = createInterface({ input: host.stdout })
let browser
const errors = []
try {
  let address
  for await (const line of lines) {
    if (line.startsWith('http://127.0.0.1:')) {
      address = line
      break
    }
  }
  assert(address, 'Host failed to start')
  browser = await chromium.launch({ channel: process.env.BROWSER_CHANNEL || 'msedge', headless: true })
  const page = await browser.newPage({
    viewport: { width: 1440, height: 990 },
    locale: 'zh-CN',
    serviceWorkers: 'block',
  })
  const expectedFailures = new Set()
  function rejectChange(route, status, code, error) {
    expectedFailures.add(status + ' ' + route.request().url())
    return route.fulfill({ status, json: { code, error } })
  }
  page.on('pageerror', (e) => errors.push(e.message))
  page.on('console', (m) => {
    if (m.type() !== 'error') return
    // Chromium can report the simulated API errors as failed resources.
    const status = m.text().match(/^Failed to load resource: .*(409|502)\b/)?.[1]
    if (status && expectedFailures.delete(status + ' ' + m.location().url)) return
    errors.push(m.text())
  })
  page.setDefaultTimeout(6000)
  const btn = (name) => page.getByRole('button', { name, exact: true })
  const fits = async () =>
    assert(
      await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
      'Horizontal overflow',
    )
  // No host mutations, including when the local tester already has administrator rights.
  let mock = false
  let loseNextReceipt = false
  const writes = []
  let backup
  const selected = {
    id: 'system',
    destination: '192.0.2.0/24',
    nextHop: '0.0.0.0',
    interfaceIndex: 42,
    interfaceMetric: 20,
    metric: 256,
    editable: false,
    protocol: 2,
    origin: 0,
  }
  const nic = {
    name: 'Ethernet',
    description: 'Intel Ethernet',
    gateways: ['192.0.2.1'],
    mac: '',
    index: 42,
    ipv6Index: 42,
    up: true,
    type: 6,
    addresses: ['192.0.2.21/24'],
    ipv4Metric: 20,
    ipv6Metric: 25,
  }
  const fixture = { adapters: [nic], routes: [], elevated: false }
  // Intercept every page in the context. Only static resources and the three
  // explicitly read-only APIs below may ever reach the real process.
  await page.context().route('**/*', async (request) => {
    const req = request.request()
    const uri = new URL(req.url()).pathname
    if (req.method() === 'GET' && !uri.startsWith('/api/')) return request.continue()
    if (
      !mock &&
      (((uri === '/api/snapshot' || uri === '/api/retention') && req.method() === 'GET') ||
        (uri === '/api/lookup' && req.method() === 'POST'))
    )
      return request.continue()
    if (mock && uri === '/api/snapshot') return request.fulfill({ json: fixture })
    if (mock && uri === '/api/retention') {
      const row = fixture.routes.find((r) => r.id === new URL(req.url()).searchParams.get('id'))
      return request.fulfill({ json: { metric: row?.persistent ? row.metric : null } })
    }
    if (mock && uri === '/api/undo') {
      assert.equal(req.method(), 'POST')
      assert.equal(req.postDataJSON().id, fixture.undo.id)
      fixture.routes = backup
      delete fixture.undo
      return request.fulfill({ status: 204, body: '' })
    }
    if (mock && uri === '/api/lookup') {
      const { address } = req.postDataJSON()
      const domain = address === 'corp.example'
      const ip = domain ? '192.0.2.9' : address
      const route = ip === '192.0.2.9' ? selected : fixture.routes.find((r) => r.destination === ip + '/32')
      return request.fulfill({
        json: {
          address: ip,
          addresses: domain ? ['192.0.2.9', '198.51.100.8'] : undefined,
          source: '192.0.2.21',
          route,
        },
      })
    }
    if (mock && uri === '/api/routes') {
      const data = req.postDataJSON()
      writes.push({ method: req.method(), data })
      backup = structuredClone(fixture.routes)
      fixture.undo = { id: 'change' + writes.length, description: req.method() + ' / #42' }
      if (req.method() === 'POST')
        fixture.routes.push({
          ...data,
          destination: data.destination.includes('/') ? data.destination : data.destination + '/32',
          id: 'testRoute',
          protocol: 3,
          origin: 0,
          editable: true,
          interfaceMetric: 20,
        })
      if (req.method() === 'PATCH') fixture.routes.find((r) => r.id === data.id).metric = data.metric
      if (req.method() === 'DELETE') fixture.routes = fixture.routes.filter((r) => r.id !== data.id)
      if (loseNextReceipt) {
        loseNextReceipt = false
        delete fixture.undo
        return rejectChange(
          request,
          502,
          'result_unknown',
          '未能确认写入结果，请先刷新路由表并核对备份，避免重复提交。',
        )
      }
      return request.fulfill({ status: 204, body: '' })
    }
    errors.push('Unexpected request to ' + uri)
    return request.abort()
  })
  const firstRead = page.waitForResponse((r) => r.url().endsWith('/api/snapshot'))
  await page.goto(address)
  const live = await (await firstRead).json()
  assert(live.routes?.length > 0, live.error)
  assert.equal(await page.title(), 'RoutePane · Windows 路由管理')
  assert.equal(await page.locator('.brand').innerText(), 'RoutePane')
  assert.equal(new URL(page.url()).hash, '')
  const simple = live.routes.filter((r) => r.editable || r.destination.endsWith('/0'))
  console.log(
    'Read',
    live.routes.length,
    'routes and',
    live.adapters.length,
    'adapters.',
    simple.length,
    'paths on home page.',
  )
  await page.getByRole('switch', { name: '显示系统自动路由' }).waitFor()
  if (simple.length) await page.locator('.graph-scroll[data-route-count="' + simple.length + '"]').waitFor()
  assert.equal(await page.locator('.pagination').count(), 0)
  await fits()
  await btn('路由表').click()
  await page.locator('tbody tr').first().waitFor()
  await page.locator('.detail-link').first().click()
  await page.getByRole('dialog').waitFor()
  await page.keyboard.press('Escape')
  await btn('添加路由').click()
  await page.getByLabel('要去哪个 IP 或网段').waitFor()
  await page.keyboard.press('Escape')
  await btn('IPv6').click()
  if (live.routes.some((r) => r.destination.includes(':'))) {
    await page.locator('tbody .IPv6').first().waitFor()
    assert.equal(await page.locator('tbody .IPv4').count(), 0)
  }
  await btn('全部').click()
  await page.locator('.search input').fill('no-matching-address')
  await btn('清空筛选条件').click()
  await btn('筛选').click()
  await btn('默认').click()
  await btn('完成').click()
  await page.locator('.applied button').click()
  const dl = page.waitForEvent('download')
  await btn('导出').click()
  const download = await dl
  assert.match(download.suggestedFilename(), /^RoutePane-.*\.csv$/)
  const csv = await readFile(await download.path(), 'utf8')
  assert.equal(csv.split('\r\n').length, live.routes.length + 1)
  await page.setViewportSize({ width: 1024, height: 768 })
  await fits()
  await page.setViewportSize({ width: 390, height: 844 })
  await fits()
  await btn('网络接口').click()
  await page.locator('.adapter').first().waitFor()
  await fits()
  await page.setViewportSize({ width: 1366, height: 900 })
  await page.locator('.adapter .link').first().click()
  assert(await page.locator('.controls select').inputValue())
  await btn('路由查询').click()
  await page.getByLabel('目标 IP 或域名').fill('127.0.0.1')
  await btn('查询路由').click()
  await page.locator('.result').waitFor()
  await page.locator('.trace .target-node.lit').getByText('127.0.0.1', { exact: true }).waitFor()
  await page.getByLabel('目标 IP 或域名').fill('localhost')
  await btn('查询路由').click()
  await page.locator('.result').getByText('localhost', { exact: true }).waitFor()
  await btn('显示设置').click()
  await page.getByLabel('自动刷新').selectOption('0')
  await btn('完成').click()
  console.log('Read-only UI checks passed.')
  mock = true
  page.on('popup', () => errors.push('Unexpected popup from RoutePane'))
  const dialog = page.getByRole('dialog')
  const destination = page.getByLabel('要去哪个 IP 或网段')
  // Hold one synthetic submission open, then decline it. Retrying must submit
  // exactly the same change in this window, with no restart or extra request.
  async function cancelAndRetry(name, method, verify, path = '/api/routes') {
    const url = new URL(path, address).href
    const before = structuredClone(fixture)
    const confirm = btn(name)
    await dialog.locator('.permission-note .lucide-shield').waitFor()
    await confirm.locator('.lucide-shield').waitFor()
    assert.match(await dialog.locator('.permission-note').innerText(), /Windows/)
    const release = Promise.withResolvers()
    await page.route(
      url,
      async (route) => {
        await release.promise
        await rejectChange(route, 409, 'elevation_cancelled', '已取消 Windows 授权，未更改路由。')
      },
      { times: 1 },
    )
    const [first] = await Promise.all([page.waitForRequest(url), confirm.click()])
    try {
      assert.equal(first.method(), method)
      await btn('正在处理…').waitFor()
      assert(await btn('正在处理…').isDisabled())
      assert(await btn('关闭').isDisabled())
      await page.keyboard.press('Escape')
      assert(await dialog.isVisible())
    } finally {
      release.resolve()
    }
    await dialog.getByRole('status').filter({ hasText: '已取消 Windows 授权' }).waitFor()
    assert.deepEqual(fixture, before)
    assert(await confirm.isEnabled())
    await verify?.()
    const [retry] = await Promise.all([page.waitForRequest(url), confirm.click()])
    assert.equal(retry.method(), method)
    assert.deepEqual(retry.postDataJSON(), first.postDataJSON())
    await dialog.waitFor({ state: 'detached' })
    await btn('普通权限').waitFor()
    // Edge may open its own internal pages in this context.
    const session = new URL(address).origin
    assert.equal(
      page
        .context()
        .pages()
        .filter((p) => new URL(p.url()).origin === session).length,
      1,
    )
  }
  fixture.routes = [
    { ...selected, id: 'default', destination: '0.0.0.0/0', nextHop: '192.0.2.1', protocol: 19 },
  ]
  // A startup draft only pre-fills the wizard, even in a normal session.
  const seed = { interfaceIndex: 42, nextHop: '192.0.2.1', v6: false, destination: '203.0.113.0/24' }
  await page.goto(address + '.' + Buffer.from(JSON.stringify(seed)).toString('base64url'))
  await page.reload()
  assert.equal(await destination.inputValue(), seed.destination)
  assert.equal(new URL(page.url()).hash, '')
  await btn('取消').click()
  await page.reload()
  await btn('普通权限').click()
  assert.match(await dialog.innerText(), /Windows/)
  assert.match(await dialog.innerText(), /管理员/)
  await btn('知道了').click()
  await btn('添加路由').click()
  await destination.fill('bad-ip')
  await btn('下一步').click()
  await dialog.getByRole('alert').waitFor()
  await btn('取消').click()
  await btn('经 192.0.2.1 添加路由').click()
  assert.equal(await destination.inputValue(), '')
  assert.equal(await page.getByLabel('添加到网络接口').inputValue(), '42')
  assert.equal(await page.getByLabel('经由网关 / 路由器').inputValue(), '192.0.2.1')
  await btn('调整默认出口').click()
  assert.equal(await page.getByLabel('选择默认出口').inputValue(), '0.0.0.0/0')
  await btn('指定单个 IP').click()
  await destination.fill('198.51.100.8')
  await page.locator('.route-preview').getByText('198.51.100.8').waitFor()
  assert.equal(await page.getByRole('spinbutton').count(), 0)
  await btn('高级选项').click()
  await page.getByRole('spinbutton').fill('7')
  await page.getByLabel('重启电脑后保留').check()
  await btn('下一步').click()
  await dialog.getByText('198.51.100.8/32', { exact: true }).waitFor()
  assert.equal(writes.length, 0)
  await page.setViewportSize({ width: 390, height: 844 })
  await fits()
  assert(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth), 'Dialog overflow')
  await cancelAndRetry('授权并添加', 'POST', async () => {
    await btn('返回修改').click()
    assert.equal(await destination.inputValue(), '198.51.100.8')
    assert.equal(await page.getByLabel('经由网关 / 路由器').inputValue(), '192.0.2.1')
    assert.equal(await page.getByRole('spinbutton').inputValue(), '7')
    assert(await page.getByLabel('重启电脑后保留').isChecked())
    await btn('下一步').click()
  })
  await page.setViewportSize({ width: 1366, height: 900 })
  await btn('撤销上一步').waitFor()
  await btn('路由表').click()
  const details = page.locator('tbody tr').filter({ hasText: '198.51.100.8' }).locator('.detail-link')
  await details.click()
  await page.getByText('重启后保留。', { exact: true }).waitFor()
  await btn('修改优先级').click()
  await page.getByRole('spinbutton').fill('17')
  assert.equal(writes.length, 1)
  await cancelAndRetry('授权并保存', 'PATCH', async () => {
    assert.equal(await page.getByRole('spinbutton').inputValue(), '17')
  })
  await page.locator('td .cost').filter({ hasText: /^37$/ }).waitFor()
  await details.click()
  await btn('删除').click()
  assert.equal(writes.length, 2)
  await cancelAndRetry('授权并删除', 'DELETE')
  assert.deepEqual(writes, [
    {
      method: 'POST',
      data: {
        destination: '198.51.100.8',
        nextHop: '192.0.2.1',
        interfaceIndex: 42,
        metric: 7,
        persistent: true,
      },
    },
    { method: 'PATCH', data: { id: 'testRoute', expectedMetric: 7, metric: 17 } },
    { method: 'DELETE', data: { id: 'testRoute', expectedMetric: 17 } },
  ])
  await details.waitFor({ state: 'detached' })
  await page.reload()
  await btn('撤销上一步').click()
  await dialog.getByText(fixture.undo.description).waitFor()
  await cancelAndRetry('授权并撤销', 'POST', undefined, '/api/undo')
  await btn('路由表').click()
  await details.waitFor()
  assert.equal(await btn('撤销上一步').count(), 0)
  await btn('拓扑图').click()
  await page.getByLabel('目标 IP 或域名').fill('corp.example')
  await btn('查询路由').click()
  await page.locator('.result').getByText('192.0.2.9').waitFor()
  assert.match(await page.locator('.result').innerText(), /直接到达/)
  for (const node of ['nic-node', 'hop-node', 'target-node'])
    await page.locator('.trace .' + node + '.lit').waitFor()
  assert.ok((await page.locator('.trace .wires path.lit').count()) >= 3)
  assert.notEqual(
    await page
      .locator('.trace .wires path.lit')
      .first()
      .evaluate((el) => getComputedStyle(el).animationName),
    'none',
  )
  await page.getByLabel('已解析的 IP').selectOption('198.51.100.8')
  await page.locator('.result').getByText('192.0.2.1', { exact: true }).waitFor()
  await page.setViewportSize({ width: 390, height: 800 })
  await fits()
  await page.setViewportSize({ width: 1366, height: 900 })
  assert.deepEqual(errors, [])
  console.log('Mock on-demand authorization, cancellation and retry checks passed.')
  await checkTopology(page, fixture, writes)

  // Windows applied the change but the receipt was lost. Only a fresh
  // snapshot can reveal the new route. Neither retry nor old undo is safe.
  fixture.routes = [selected]
  fixture.undo = { id: 'old', description: '修改优先级 · #42' }
  await page.reload()
  await btn('撤销上一步').waitFor()
  await btn('添加路由').click()
  await destination.fill('198.51.100.8')
  await btn('下一步').click()
  const beforeLoss = writes.length
  loseNextReceipt = true
  await btn('授权并添加').click()
  await dialog.getByRole('heading', { name: '请核对路由' }).waitFor()
  await dialog.getByRole('alert').filter({ hasText: '未能确认写入结果' }).waitFor()
  assert.equal(await dialog.locator('form, .confirm-change').count(), 0)
  await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/api/snapshot')),
    btn('刷新并查看路由表').click(),
  ])
  await dialog.waitFor({ state: 'detached' })
  await details.waitFor()
  assert.equal(await btn('撤销上一步').count(), 0)
  assert.equal(writes.length, beforeLoss + 1)
  console.log('Mock uncertain write and refresh checks passed.')

  fixture.elevated = true
  await page.reload()
  await btn('管理员模式').click()
  await btn('知道了').click()
  await btn('添加路由').click()
  await destination.fill('203.0.113.64/26')
  await btn('下一步').click()
  await btn('确认添加').waitFor()
  assert.equal(await btn('授权并添加').count(), 0)
  await page.keyboard.press('Escape')
  assert.deepEqual(errors, [])
} catch (e) {
  console.error(errors)
  throw e
} finally {
  if (browser) await browser.close()
  if (host.exitCode === null) {
    const exited = once(host, 'exit')
    host.kill()
    await exited
  }
}
