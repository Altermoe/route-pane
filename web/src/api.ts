import type { Draft } from './model'

const key = 'routepilot-session'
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

export async function api<T>(path: string, method = 'GET', input?: unknown): Promise<T> {
  if (!token)
    throw Error(
      desktop
        ? '会话已失效，请重新启动 RoutePilot。'
        : '缺少访问凭据，请从 RoutePilot 服务窗口重新打开完整链接。',
    )
  let response: Response
  try {
    response = await fetch('/api/' + path, {
      method,
      headers: {
        Authorization: 'Bearer ' + token,
        ...(input !== undefined && { 'Content-Type': 'application/json' }),
      },
      body: JSON.stringify(input),
      signal: AbortSignal.timeout(method === 'GET' || path === 'lookup' ? 12000 : 110000),
    })
  } catch {
    if (path === 'admin') throw Error('未收到系统响应，请检查是否已打开管理员窗口。')
    throw Error(
      method === 'GET' || path === 'lookup'
        ? '无法连接本机服务，请确认 RoutePilot.exe 正在运行。'
        : '未能确认写入结果，请恢复连接并刷新路由表后再操作。',
    )
  }
  if (response.status === 204) return undefined as T
  if (desktop && response.status === 401) throw Error('会话已失效，请重新启动 RoutePilot。')
  const result = await response.json()
  if (!response.ok) throw Error(result.error || '请求失败，请刷新后重试。')
  return result
}

export function message(e: unknown) {
  return e instanceof Error ? e.message : '操作失败，请重试。'
}
