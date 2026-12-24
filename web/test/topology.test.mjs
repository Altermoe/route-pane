import test from 'node:test'
import assert from 'node:assert/strict'
import { cleanQuery } from '../src/model.ts'
import { draftFor, graphRoutes, graphWindow, layout } from '../src/topology.ts'

const adapters = [
  { index: 3, ipv6Index: 9, up: true, name: 'Ethernet' },
  { index: 9, ipv6Index: 3, up: true, name: 'Wireless' },
]
const a = Object.freeze({ id: 'a', destination: '0.0.0.0/0', nextHop: '192.0.2.1', interfaceIndex: 3 })
const b = { ...a, id: 'b', interfaceIndex: 9 }
const c = { ...a, id: 'c', destination: '192.0.2.0/24', nextHop: '0.0.0.0' }
const d = { ...a, id: 'd', destination: '198.51.100.0/24' }
const e = { id: 'e', destination: '2001:db8::/32', nextHop: '::', interfaceIndex: 9 }
const f = { ...e, id: 'f', destination: '::/0', nextHop: 'fe80::1' }
const g = { ...b, id: 'g', destination: '203.0.113.0/24' }

test('simple view keeps both kinds of default exit and manual static routes, counting each exactly once', () => {
  const data = {
    adapters,
    routes: [{ ...a, editable: true }, c, e, f, { ...d, editable: true }],
  }
  const result = graphRoutes(data, cleanQuery, false)
  assert.deepEqual(result.routes.map((r) => r.id).sort(), ['a', 'd', 'f'])
  assert.deepEqual([result.exits, result.manual, result.system], [2, 1, 2])
  assert.deepEqual(graphRoutes(data, { ...cleanQuery, search: '2001' }, false).routes, [])
  assert.deepEqual(graphRoutes(data, { ...cleanQuery, search: '2001' }, true).routes, [e])
  assert.equal(graphRoutes(data, cleanQuery, true).routes.length, data.routes.length)
})

test('an explicit lookup draws the exact Windows result, even when filtered, hidden or new', () => {
  const data = { adapters, routes: [a, c] }
  for (const route of [c, e]) {
    const match = { route, source: '192.0.2.90', address: '192.0.2.2' }
    const { routes } = graphRoutes(data, { ...cleanQuery, manual: true }, false, match)
    assert.deepEqual(routes, [route])
    const graph = layout(routes, data.adapters, true)
    const frame = graphWindow(graph, 3000, 200)
    assert.equal(frame.top, 0)
    assert.equal(frame.hostY, frame.targets[0].y)
  }
})

test('empty and single-path views stay centered at minimum height', () => {
  assert.deepEqual(layout([], adapters), { interfaces: [], hops: [], targets: [], height: 304 })
  const { interfaces, hops, targets, height } = layout([a], adapters)
  assert.equal(height, 304)
  assert.deepEqual([interfaces[0].y, hops[0].y, targets[0].y], [152, 152, 152])
  assert.equal(interfaces[0].nic, adapters[0])
  assert.equal(targets[0].route, a)
})

test('grouping retains first appearance and shares a gateway only within the same interface', () => {
  const rows = Object.freeze([a, b, c, d, e, f, g])
  const { interfaces, hops, targets, height } = layout(rows, adapters)
  assert.deepEqual(
    interfaces.map((i) => i.routeIds),
    [
      ['a', 'd', 'c', 'e', 'f'],
      ['b', 'g'],
    ],
  )
  assert.deepEqual(
    hops.map((h) => h.routeIds),
    [['a', 'd'], ['c'], ['e'], ['f'], ['b', 'g']],
  )
  assert.deepEqual(
    targets.map((t) => t.route),
    [a, d, c, e, f, b, g],
  )
  assert.equal(new Set(hops.map((h) => h.id)).size, 5)
  assert.equal(hops[0].nextHop, hops[4].nextHop)
  assert.notEqual(hops[0].interfaceId, hops[4].interfaceId)
  assert.deepEqual(
    hops.filter((h) => h.onLink).map((h) => h.v6),
    [false, true],
  )
  for (const { interfaceId, hopId, route } of targets) {
    const hop = hops.find((h) => h.id === hopId)
    assert.equal(hop.interfaceId, interfaceId)
    assert.ok(hop.routeIds.includes(route.id))
    assert.ok(interfaces.find((i) => i.id === interfaceId).routeIds.includes(route.id))
  }
  assert.equal(height, 666)
  assert.deepEqual(
    targets.map((t) => t.y),
    [57, 149, 241, 333, 425, 517, 609],
  )
  assert.deepEqual(
    hops.map((h) => h.y),
    [103, 241, 333, 425, 563],
  )
  assert.deepEqual(
    interfaces.map((i) => i.y),
    [(103 + 425) / 2, 563],
  )
})

test('sparse views center branches and retain node IDs when the visible subset changes', () => {
  const full = layout([a, b, c, d], adapters)
  const part = layout([b, d], adapters)
  assert.deepEqual(
    part.targets.map((t) => t.y),
    [106, 198],
  )
  assert.deepEqual(
    part.interfaces.map((i) => i.nic),
    [adapters[1], adapters[0]],
  )
  for (const target of part.targets) {
    const original = full.targets.find((t) => t.route.id === target.route.id)
    assert.equal(target.interfaceId, original.interfaceId)
    assert.equal(target.hopId, original.hopId)
  }
})

test('long graphs scroll continuously while shared parents stay visible and rendering stays bounded', () => {
  const rows = Array.from({ length: 1000 }, (_, i) => ({
    ...[a, b, c, d, e, f, g][i % 7],
    id: String(i),
  }))
  const graph = layout(rows, adapters)
  const seen = new Set()
  for (let scroll = 0; scroll <= graph.height; scroll += 240) {
    const frame = graphWindow(graph, scroll, 440)
    assert.equal(frame.hostY, frame.top + 220)
    assert.ok(frame.targets.length < 14)
    for (const t of frame.targets) {
      assert.ok(frame.interfaces.has(t.interfaceId))
      assert.ok(frame.hops.has(t.hopId))
      if (t.y < frame.top || t.y > frame.bottom) continue
      seen.add(t.route.id)
      for (const parent of [frame.interfaces.get(t.interfaceId), frame.hops.get(t.hopId)]) {
        assert.ok(parent.y >= frame.top && parent.y <= frame.bottom)
      }
    }
  }
  assert.equal(seen.size, rows.length)
})

test('missing adapters keep their routes and cannot alias another address family', () => {
  const { interfaces, targets } = layout([b, e], [])
  assert.equal(interfaces.length, 2)
  assert.ok(interfaces.every((i) => !i.nic && i.index === 9))
  assert.notEqual(targets[0].interfaceId, targets[1].interfaceId)
})

test('new route drafts keep the gateway and family, but clear direct hops and unavailable interfaces', () => {
  assert.deepEqual(draftFor(a, adapters), { interfaceIndex: 3, nextHop: '192.0.2.1', v6: false })
  assert.deepEqual(draftFor(f, adapters), { interfaceIndex: 9, nextHop: 'fe80::1', v6: true })
  assert.deepEqual(draftFor(c, adapters), { interfaceIndex: 3, nextHop: '', v6: false })
  assert.deepEqual(draftFor(e, adapters), { interfaceIndex: 9, nextHop: '', v6: true })
  assert.equal(draftFor(a, []).interfaceIndex, 0)
  assert.equal(draftFor(f, [{ ...adapters[0], up: false }, adapters[1]]).interfaceIndex, 0)
})
