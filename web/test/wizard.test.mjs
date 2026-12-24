import test from 'node:test'
import assert from 'node:assert/strict'
import {
  defaultTarget,
  friendlyTarget,
  gatewayIP,
  networkSuggestion,
  suggestPath,
  targetPrefix,
  usableAdapters,
} from '../src/wizard.ts'

const ethernet = {
  name: 'Ethernet',
  index: 9,
  ipv6Index: 12,
  type: 6,
  up: true,
  addresses: ['192.0.2.10/24', '2001:db8::e/64'],
  gateways: ['192.0.2.1', 'fe80::1'],
}
const vpn = {
  name: 'Work',
  description: 'WireGuard Tunnel',
  index: 12,
  ipv6Index: 9,
  type: 131,
  up: true,
  addresses: ['10.0.0.42/24', '2001:db8:1::42/64'],
  gateways: [],
}
const defaultRoute = {
  destination: '0.0.0.0/0',
  nextHop: '192.0.2.254',
  metric: 5,
  interfaceMetric: 5,
  interfaceIndex: 9,
}
const data = {
  adapters: [ethernet, vpn],
  routes: [
    { ...defaultRoute, nextHop: '192.0.2.1', metric: 20 },
    { ...defaultRoute, nextHop: '10.0.0.1', interfaceIndex: 12, interfaceMetric: 20, metric: 0 },
    defaultRoute,
  ],
}

test('LAN prefers a connected VPN, while other scenarios prefer the lowest total default route', () => {
  assert.deepEqual(suggestPath(data, 'lan', false), { interfaceIndex: 12, nextHop: '10.0.0.1', v6: false })
  for (const scene of ['host', 'default']) {
    assert.deepEqual(suggestPath(data, scene, false), {
      interfaceIndex: 9,
      nextHop: '192.0.2.254',
      v6: false,
    })
  }
  assert.equal(suggestPath(data, 'lan', false, ethernet).interfaceIndex, 9)
  assert.equal(suggestPath(data, 'lan', true, ethernet).nextHop, 'fe80::1')
  assert.equal(suggestPath(data, 'lan', true, ethernet).interfaceIndex, 12)
  assert.equal(suggestPath(data, 'lan', true, vpn).nextHop, '')
  assert.equal(suggestPath(data, 'lan', true, vpn).interfaceIndex, 9)
})

test('suggestions skip disconnected and incompatible adapters and preserve on-link default routes', () => {
  const snapshot = {
    adapters: [ethernet, { ...vpn, up: false }, { ...vpn, index: 8, addresses: ['fe80::1/64'] }],
    routes: [{ ...defaultRoute, nextHop: '0.0.0.0' }],
  }
  assert.deepEqual(usableAdapters(snapshot, false), [ethernet])
  assert.deepEqual(suggestPath(snapshot, 'lan', false), { interfaceIndex: 9, nextHop: '', v6: false })
  assert.equal(suggestPath({ adapters: [], routes: [] }, 'default', true).interfaceIndex, 0)
})

test('single IPs, networks and default routes have unambiguous review text', () => {
  assert.equal(targetPrefix(' 10.20.0.7 '), '10.20.0.7/32')
  assert.equal(targetPrefix('2001:0DB8::1'), '2001:db8::1/128')
  assert.equal(friendlyTarget('10.20.0.7/32'), '10.20.0.7')
  assert.equal(friendlyTarget('2001:db8::1/128'), '2001:db8::1')
  assert.equal(friendlyTarget('10.20.0.0/16'), '10.20.x.x')
  assert.equal(friendlyTarget('10.20.0.0/17'), '10.20.0.0/17')
  assert.match(friendlyTarget(defaultTarget(true)), /IPv6 默认出口/)
  assert.match(friendlyTarget(defaultTarget(false)), /IPv4 默认出口/)
  assert.equal(networkSuggestion('10.20.11.2/16'), '10.20.0.0/16')
  assert.equal(networkSuggestion('10.20.37.3/20'), '10.20.32.0/20')
  assert.equal(networkSuggestion('10.20.32.0/20'), undefined)
})

test('invalid target input cannot reach confirmation', () => {
  for (const text of [
    '',
    'example.org',
    '10.1',
    '192.0.2.256',
    '010.0.0.1',
    '10.20.0.0/33',
    '::/129',
    '::/8/2',
    '1.2.3.4/0',
    '::1/0',
    '::1%3',
  ]) {
    assert.equal(targetPrefix(text), undefined, text)
  }
})

test('gateways stay in the selected address family and respect IPv6 scopes', () => {
  assert.equal(gatewayIP('', true, 9), '::')
  assert.equal(gatewayIP('', false, 9), '0.0.0.0')
  assert.equal(gatewayIP('fe80::1%9', true, 9), 'fe80::1')
  assert.equal(gatewayIP('fe80::1%9', true, 12), undefined)
  assert.equal(gatewayIP('fe80::1%9', false, 9), undefined)
  assert.equal(gatewayIP('192.0.2.1', true, 9), undefined)
  assert.equal(gatewayIP('foo.com', false, 9), undefined)
})
