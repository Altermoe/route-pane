import assert from 'node:assert/strict'

export async function checkTopology(page, fixture, writes) {
  const initialWrites = writes.length
  const nic = fixture.adapters[0]
  const base = { interfaceIndex: nic.index, interfaceMetric: nic.ipv4Metric, origin: 0, loopback: false }
  const managed = {
    ...base,
    id: 'gateway',
    destination: '198.51.100.0/24',
    nextHop: '192.0.2.1',
    protocol: 3,
    editable: true,
    metric: 13,
  }
  const local = {
    ...base,
    id: 'local',
    destination: '192.0.2.0/24',
    nextHop: '0.0.0.0',
    protocol: 2,
    editable: false,
    metric: 256,
  }
  fixture.routes = [managed, local]
  await page.reload()
  const button = (name) => page.getByRole('button', { name, exact: true })
  const dialog = page.getByRole('dialog')
  const toggle = page.getByRole('switch', { name: '显示系统自动路由' })
  const target = page.locator('[data-target="local"]')
  await page.locator('[data-target="gateway"]').waitFor()
  assert.equal(await toggle.isChecked(), false)
  assert.equal(await target.count(), 0)
  await toggle.click()
  await target.waitFor()
  assert.equal(await target.getByRole('button', { name: /删除路由/ }).count(), 0)
  await page.locator('.hop-node').getByText('直接相连', { exact: true }).waitFor()
  await button('查看系统路由 ' + local.destination).click()
  await dialog.getByText('此路由由系统维护，仅供查看。').waitFor()
  assert.equal(await dialog.getByRole('button', { name: /删除|修改优先级/ }).count(), 0)
  await page.keyboard.press('Escape')

  async function checkDraft(destination, hop, expectedWrites = initialWrites) {
    assert.equal(await dialog.getByLabel('要去哪个 IP 或网段').inputValue(), destination)
    assert.equal(await dialog.getByLabel('经由网关 / 路由器').inputValue(), hop)
    assert.equal(await dialog.getByLabel('添加到网络接口').inputValue(), String(nic.index))
    assert.equal(await dialog.getByLabel('重启电脑后保留').isChecked(), false)
    await button('取消').click()
    await dialog.waitFor({ state: 'detached' })
    assert.equal(writes.length, expectedWrites)
  }
  await button('从接口 ' + nic.name + ' 添加路由').click()
  await checkDraft('', '')
  const port = button('经 ' + managed.nextHop + ' 添加路由')
  await port.click()
  await checkDraft('', managed.nextHop)
  await button('从接口 ' + nic.name + ' 添加路由').dragTo(page.locator('[data-gateway="gateway"]'))
  await checkDraft('', managed.nextHop)

  // Drive the pointer through the real hit test and drop on a different branch.
  await port.hover()
  const box = await target.boundingBox()
  assert(box)
  await page.mouse.down()
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 12 })
  await page.mouse.up()
  await checkDraft(local.destination, managed.nextHop)

  await button('删除路由 ' + managed.destination).click()
  assert.equal(writes.length, initialWrites)
  await button('授权并删除').click()
  await dialog.waitFor({ state: 'detached' })
  await page.locator('[data-target="gateway"]').waitFor({ state: 'detached' })
  assert.deepEqual(writes.slice(initialWrites), [
    { method: 'DELETE', data: { id: managed.id, expectedMetric: managed.metric } },
  ])
  fixture.routes = [managed, local]
  await button('刷新').click()
  await port.click()
  await dialog.getByLabel('要去哪个 IP 或网段').fill('203.0.113.0/24')
  await button('下一步').click()
  await button('授权并添加').click()
  await dialog.waitFor({ state: 'detached' })
  await page.locator('.target-node').getByText('203.0.113.0/24', { exact: true }).waitFor()
  assert.deepEqual(writes.at(-1), {
    method: 'POST',
    data: {
      destination: '203.0.113.0/24',
      nextHop: managed.nextHop,
      interfaceIndex: nic.index,
      metric: 5,
      persistent: false,
    },
  })
  // Reusing the same gateway after saving starts a fresh draft.
  await port.click()
  await checkDraft('', managed.nextHop, initialWrites + 2)

  // Keep the route list continuous while bounding the number of mounted nodes.
  const saved = fixture.routes
  fixture.routes = [
    { ...local, id: 'exit', destination: '0.0.0.0/0', nextHop: managed.nextHop, protocol: 19 },
    ...Array.from({ length: 999 }, (_, i) => ({
      ...local,
      id: 'auto' + i,
      destination: '10.' + Math.floor(i / 256) + '.' + (i % 256) + '.0/24',
    })),
  ]
  await page.reload()
  const first = page.locator('[data-target="exit"]')
  const last = page.locator('[data-target="auto998"]')
  await first.getByText('其他所有网站（默认出口）', { exact: true }).waitFor()
  assert.equal(await page.locator('.target-node').count(), 1)
  assert.match(await toggle.innerText(), /999/)
  await toggle.click()
  const scroll = page.locator('.graph-scroll[data-route-count="1000"]')
  await scroll.waitFor()
  assert.equal(await page.locator('.topology .pagination').count(), 0)
  assert.ok((await page.locator('.target-node').count()) < 30)
  await scroll.evaluate((el) => {
    el.scrollTop = el.scrollHeight
  })
  await last.waitFor()
  for (const selector of ['.host-node', '.nic-node', '.hop-node', '[data-target="auto998"]']) {
    assert.ok(
      await scroll.evaluate((el, query) => {
        const box = el.querySelector(query).getBoundingClientRect()
        return (
          box.top > el.querySelector('.graph-titles').getBoundingClientRect().bottom &&
          box.bottom < el.getBoundingClientRect().bottom
        )
      }, selector),
      'Node outside viewport: ' + selector,
    )
  }
  await scroll.evaluate((el) => {
    el.scrollTop = 0
  })
  await first.waitFor()
  await toggle.click()
  await page.locator('.graph-scroll[data-route-count="1"]').waitFor()
  assert.equal(await page.locator('.target-node').count(), 1)
  fixture.routes = saved
  assert.equal(writes.length, initialWrites + 2)
  console.log('Mock topology checks passed.')
}
