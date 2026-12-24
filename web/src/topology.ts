import { adapterKey, getAdapter, isDefault, isV6, matches, onLink, sortRoutes } from './model.ts'
import type { Adapter, Match, Query, Route, Snapshot } from './model.ts'

export interface InterfaceNode {
  id: string
  nic?: Adapter
  index: number
  y: number
  routeIds: string[]
}

export interface HopNode {
  id: string
  interfaceId: string
  nextHop: string
  v6: boolean
  onLink: boolean
  y: number
  routeIds: string[]
}

export interface TargetNode {
  route: Route
  interfaceId: string
  hopId: string
  y: number
}

const spacing = 92

// A manual default still counts as one exit. Windows can also return a lookup
// result that wasn't present at the last refresh, so use that row verbatim.
export function graphRoutes(data: Snapshot, q: Query, expanded: boolean, match?: Match) {
  if (match) return { routes: [match.route], exits: 0, manual: 0, system: 0 }
  let exits = 0
  let manual = 0
  const rows = data.routes.filter((r) => {
    if (isDefault(r)) exits++
    else if (r.editable) manual++
    else if (!expanded) return false
    return matches(r, data.adapters, q)
  })
  return {
    routes: sortRoutes(rows, data.adapters, null),
    exits,
    manual,
    system: data.routes.length - exits - manual,
  }
}

// Keep all routes in one coordinate space. Every branch occupies a contiguous
// run of destinations, including when several interfaces share one gateway IP.
export function layout(routes: Route[], adapters: Adapter[], trace = false) {
  const groups = new Map<string, { nic?: Adapter; index: number; hops: Map<string, Route[]> }>()
  for (const route of routes) {
    const nic = getAdapter(route, adapters)
    const version = isV6(route.destination) ? 6 : 4
    const interfaceId = nic ? adapterKey(nic) : 'missing-' + version + '-' + route.interfaceIndex
    let group = groups.get(interfaceId)
    if (!group) {
      group = { nic, index: route.interfaceIndex, hops: new Map() }
      groups.set(interfaceId, group)
    }
    const hopId = interfaceId + '/' + version + '/' + (onLink(route) ? 'link' : route.nextHop)
    const branch = group.hops.get(hopId)
    if (branch) branch.push(route)
    else group.hops.set(hopId, [route])
  }

  const interfaces: InterfaceNode[] = []
  const hops: HopNode[] = []
  const targets: TargetNode[] = []
  const height = Math.max(trace ? 172 : 304, routes.length * spacing + 22)
  const firstY = (height - (routes.length - 1) * spacing) / 2
  for (const [interfaceId, group] of groups) {
    const firstHop = hops.length
    const routeIds: string[] = []
    for (const [hopId, branch] of group.hops) {
      const route = branch[0]
      const y = firstY + (targets.length + (branch.length - 1) / 2) * spacing
      hops.push({
        id: hopId,
        interfaceId,
        nextHop: route.nextHop,
        v6: isV6(route.destination),
        onLink: onLink(route),
        y,
        routeIds: branch.map((r) => r.id),
      })
      for (const target of branch) {
        routeIds.push(target.id)
        targets.push({ route: target, interfaceId, hopId, y: firstY + targets.length * spacing })
      }
    }
    interfaces.push({
      id: interfaceId,
      nic: group.nic,
      index: group.index,
      y: (hops[firstHop].y + hops[hops.length - 1].y) / 2,
      routeIds,
    })
  }
  return { interfaces, hops, targets, height }
}

// Render just the viewport plus two extra rows on either side. A shared
// gateway or adapter follows the visible part of its branch as we scroll.
export function graphWindow(graph: ReturnType<typeof layout>, scroll: number, size: number) {
  const height = Math.min(size, graph.height)
  const top = Math.max(0, Math.min(scroll, graph.height - height))
  const bottom = top + height
  const origin = graph.targets[0]?.y ?? 0
  const start = Math.max(0, Math.floor((top - origin) / spacing) - 2)
  const end = Math.min(graph.targets.length, Math.ceil((bottom - origin) / spacing) + 3)
  const targets = graph.targets.slice(start, end)
  function place<T extends InterfaceNode | HopNode>(nodes: T[]) {
    const branch = new Map<string, T>()
    let i = 0
    for (const node of nodes) {
      if (i >= end) break
      const first = graph.targets[i].y
      i += node.routeIds.length
      if (i <= start) continue
      const last = graph.targets[i - 1].y
      const withinBranch = (y: number) => Math.min(last, Math.max(first, y))
      const y = (withinBranch(top + spacing / 2) + withinBranch(bottom - spacing / 2)) / 2
      branch.set(node.id, { ...node, y })
    }
    return branch
  }
  return {
    interfaces: place(graph.interfaces),
    hops: place(graph.hops),
    targets,
    hostY: top + height / 2,
    top,
    bottom,
  }
}

export function draftFor(route: Route, adapters: Adapter[]) {
  const nic = getAdapter(route, adapters)
  return {
    interfaceIndex: nic?.up ? route.interfaceIndex : 0,
    nextHop: onLink(route) ? '' : route.nextHop,
    v6: isV6(route.destination),
  }
}
