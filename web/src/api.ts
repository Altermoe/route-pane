import type { Draft } from './model'

const key = 'routepane-session'
const desktop = window.location.hostname === 'wails.localhost'
const [fragment, add] = window.location.hash.slice(1).split('.')
if (fragment) {
  sessionStorage.setItem(key, fragment)
  history.replaceState(null, '', '/')
}
const token = sessionStorage.getItem(key)

export function initialDraft(): Draft | null | undefined {
  if (!add) return undefined
  if (add === 'new') return null
  try {
    const seed = JSON.parse(atob(add.replaceAll('-', '+').replaceAll('_', '/')))
    if (
      typeof seed?.v6 === 'boolean' &&
      Number.isInteger(seed.interfaceIndex) &&
      typeof seed?.nextHop === 'string' &&
      (seed.destination === undefined || typeof seed.destination === 'string')
    )
      return seed as Draft
  } catch {
    // Opening the wizard is optional and must never break access to the UI.
  }
  return null
}

export class ElevationCancelled extends Error {}
export class ResultUnknown extends Error {
  constructor(detail = '未能确认写入结果，请先刷新路由表并核对备份，避免重复提交。') {
    super(detail)
  }
}

export async function api<T>(path: string, method = 'GET', input?: unknown): Promise<T> {
  if (!token)
    throw Error(
      desktop
        ? '会话已失效，请重新启动 RoutePane。'
        : '缺少访问凭据，请从 RoutePane 服务窗口重新打开完整链接。',
    )
  const reading = method === 'GET' || path === 'lookup'
  let response: Response
  let result
  try {
    response = await fetch('/api/' + path, {
      method,
      headers: {
        Authorization: 'Bearer ' + token,
        ...(input !== undefined && { 'Content-Type': 'application/json' }),
      },
      body: JSON.stringify(input),
      // Leave time to review the Windows prompt or enter administrator credentials.
      signal: AbortSignal.timeout(reading ? 12000 : 5 * 60 * 1000),
    })
    if (response.status === 204) return undefined as T
    result = await response.json()
  } catch {
    if (!reading) throw new ResultUnknown()
    throw Error('无法连接本机服务，请确认 RoutePane.exe 正在运行。')
  }
  if (desktop && response.status === 401) throw Error('会话已失效，请重新启动 RoutePane。')
  // Only 204 confirms a write. A missing or malformed receipt is unsafe to retry.
  if (!reading) {
    if (response.ok || typeof result?.error !== 'string' || !result.error) throw new ResultUnknown()
    if (response.status === 502 || result.code === 'result_unknown') throw new ResultUnknown(result.error)
  }
  if (response.status === 409 && result.code === 'elevation_cancelled') {
    throw new ElevationCancelled(result.error || '已取消 Windows 授权，未更改路由。')
  }
  if (!response.ok) throw Error(result.error || '请求失败，请刷新后重试。')
  return result
}

export function message(e: unknown) {
  return e instanceof Error ? e.message : '操作失败，请重试。'
}
