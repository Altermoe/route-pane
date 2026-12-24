import { cost, getAdapter, indexOf, isV6, onLink } from './model.ts'
import type { Adapter, Draft, Snapshot } from './model.ts'

export type Scenario = 'lan' | 'host' | 'default'

export function usableAdapters(data: Snapshot, v6: boolean) {
  return data.adapters.filter(
    (a) => a.up && indexOf(a, v6) && a.addresses.some((address) => isV6(address) === v6),
  )
}

export const defaultTarget = (v6: boolean) => (v6 ? '::/0' : '0.0.0.0/0')

// Only suggest gateways already advertised or used on this exact adapter.
export function suggestPath(data: Snapshot, scene: Scenario, v6: boolean, preferred?: Adapter): Draft {
  const options = usableAdapters(data, v6)
  const defaults = data.routes
    .filter((r) => r.destination === defaultTarget(v6) && getAdapter(r, options))
    .sort((a, b) => cost(a) - cost(b))
  const vpn = options.find((a) =>
    /vpn|wireguard|wintun|tailscale|zerotier/i.test(a.name + ' ' + a.description),
  )
  const gateway = (a: Adapter) => a.gateways?.find((ip) => isV6(ip) === v6)
  const nic =
    (preferred && options.includes(preferred) ? preferred : undefined) ??
    (scene === 'lan' ? vpn : undefined) ??
    (defaults.length ? getAdapter(defaults[0], options) : undefined) ??
    options.find(gateway) ??
    options.find((a) => a.type !== 24 && !/vmware|virtualbox|hyper-v/i.test(a.name + ' ' + a.description))
  if (!nic) return { v6, interfaceIndex: 0, nextHop: '' }
  const interfaceIndex = indexOf(nic, v6)
  const route = defaults.find((r) => r.interfaceIndex === interfaceIndex)
  const nextHop = route ? (onLink(route) ? '' : route.nextHop) : (gateway(nic) ?? '')
  return { v6, interfaceIndex, nextHop }
}

// Reuse the browser's IP parser for comparisons. Restrict its input to
// IP literals and exclude the abbreviated or octal forms allowed by URL.
function canonicalIP(ip: string) {
  if (!/^[0-9a-f:.]+$/i.test(ip)) return
  try {
    if (isV6(ip)) return new URL('http://[' + ip + ']').hostname.slice(1, -1)
    if (/^\d+\.\d+\.\d+\.\d+$/.test(ip) && new URL('http://' + ip).hostname === ip) return ip
  } catch {
    return
  }
}

export function targetPrefix(text: string) {
  const [value, mask, extra] = text.trim().split('/')
  const ip = canonicalIP(value)
  const max = isV6(value) ? 128 : 32
  if (!ip || extra !== undefined) return
  if (mask !== undefined && (!/^(0|[1-9]\d*)$/.test(mask) || Number(mask) > max)) return
  if (mask === '0' && ip !== '::' && ip !== '0.0.0.0') return
  return ip + '/' + (mask ?? max)
}

export function friendlyTarget(prefix: string) {
  const [address, mask] = prefix.split('/')
  if (mask === '0') return '其他所有网站（' + (isV6(address) ? 'IPv6' : 'IPv4') + ' 默认出口）'
  if (Number(mask) === (isV6(address) ? 128 : 32)) return address
  if (!isV6(address) && ['8', '16', '24'].includes(mask)) {
    return address
      .split('.')
      .map((octet, i) => (i < Number(mask) / 8 ? octet : 'x'))
      .join('.')
  }
  return prefix
}

// Windows expects the first address in a network. Keep the user's input
// intact and suggest the correction for common IPv4 subnet mistakes.
export function networkSuggestion(prefix: string) {
  const [address, mask] = prefix.split('/')
  if (isV6(address)) return
  const network = address
    .split('.')
    .map((octet, i) => {
      const size = 2 ** Math.min(8, Math.max(0, (i + 1) * 8 - Number(mask)))
      return Math.floor(Number(octet) / size) * size
    })
    .join('.')
  if (address !== network) return network + '/' + mask
}

export function gatewayIP(hop: string, v6: boolean, index: number) {
  if (!hop.trim()) return v6 ? '::' : '0.0.0.0'
  const [value, zone, extra] = hop.trim().split('%')
  if (extra !== undefined || (zone !== undefined && (!v6 || zone !== String(index)))) return
  return isV6(value) === v6 ? canonicalIP(value) : undefined
}
