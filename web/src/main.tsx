import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import {
  Cable,
  Clock3,
  Download,
  LoaderCircle,
  Plus,
  RefreshCw,
  Route as RouteIcon,
  ScanSearch,
  Settings,
  Shield,
  ShieldCheck,
  Undo2,
  Workflow,
} from 'lucide-react'
import { api, initialDraft, message } from './api'
import { cleanQuery, adapterKey, matches, sortRoutes, routesCSV } from './model'
import type { ModalState, Order, Query, Snapshot, View } from './model'
import { Alert } from './Shared'
import { Stats } from './Stats'
import { RouteTable } from './RouteTable'
import { Dialogs } from './Dialogs'
import { Interfaces, Lookup } from './Network'
import { Topology } from './TopologyView'

const tabs = [
  { id: 'topology', title: '拓扑图', icon: Workflow },
  { id: 'lookup', title: '路由查询', icon: ScanSearch },
  { id: 'routes', title: '路由表', icon: RouteIcon },
  { id: 'adapters', title: '网络接口', icon: Cable },
] as const
const launchDraft = initialDraft()

function App() {
  const [view, setView] = useState<View>('topology')
  const [data, setData] = useState<Snapshot>()
  const [updateTime, setUpdateTime] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [toast, setToast] = useState('')
  const [modal, show] = useState<ModalState | null>(null)
  const pendingDraft = useRef(launchDraft)
  const [q, setQuery] = useState<Query>(cleanQuery)
  const [onlyUp, setOnlyUp] = useState(false)
  const [order, setOrder] = useState<Order | null>(null)
  const [page, setPage] = useState(1)
  const [size, setSize] = useState(10)
  const [refreshRate, setRate] = useState(30)
  const [compact, setCompact] = useState(false)
  const seq = useRef(0)
  const refresh = useCallback(async (manual = false) => {
    const id = ++seq.current
    if (manual) setLoading(true)
    try {
      const snapshot = await api<Snapshot>('snapshot')
      if (id !== seq.current) return
      snapshot.adapters.sort((a, b) => Number(b.up) - Number(a.up) || a.index - b.index)
      setData(snapshot)
      if (pendingDraft.current !== undefined) {
        show({ kind: 'add', seed: pendingDraft.current ?? undefined })
        pendingDraft.current = undefined
      }
      setUpdateTime(new Date().toLocaleTimeString('zh-CN', { hour12: false }))
      setError('')
      if (manual) setToast('已刷新路由表')
    } catch (e) {
      if (id === seq.current) setError(message(e))
    } finally {
      if (id === seq.current) setLoading(false)
    }
  }, [])
  useEffect(() => {
    void refresh()
  }, [refresh])
  useEffect(() => {
    if (!refreshRate || modal) return
    const tick = () => {
      if (!document.hidden) void refresh()
    }
    const timer = window.setInterval(tick, refreshRate * 1000)
    document.addEventListener('visibilitychange', tick)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', tick)
    }
  }, [refresh, refreshRate, modal])
  useEffect(() => {
    if (!toast) return
    const timer = window.setTimeout(() => setToast(''), 2600)
    return () => window.clearTimeout(timer)
  }, [toast])
  const rows = useMemo(
    () =>
      data && view === 'routes'
        ? sortRoutes(
            data.routes.filter((r) => matches(r, data.adapters, q)),
            data.adapters,
            order,
          )
        : [],
    [data, q, order, view],
  )
  function update(p: Partial<Query>) {
    setQuery((old) => ({ ...old, ...p }))
    setPage(1)
  }
  function navigate(next: View, activeOnly = false) {
    setOnlyUp(activeOnly)
    setView(next)
    window.scrollTo(0, 0)
  }
  function download() {
    if (!data) return
    const blob = new Blob([routesCSV(rows, data.adapters)], { type: 'text/csv;charset=utf-8' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = 'RoutePane-' + new Date().toISOString().replace(/[:.]/g, '-') + '.csv'
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 3000)
  }
  const online = !!data && !error
  const undo = data?.undo
  const AccessIcon = data?.elevated ? ShieldCheck : Shield
  return (
    <>
      <header className="topbar">
        <div className="wrap bar-inner">
          <div className="brand">
            <img alt="" src="/assets/logo.svg" width={35} height={35} />
            RoutePane
          </div>
          <nav aria-label="主导航">
            {tabs.map(({ id, title, icon: Icon }) => (
              <button key={id} aria-current={view === id ? 'page' : undefined} onClick={() => navigate(id)}>
                <Icon size={17} />
                {title}
              </button>
            ))}
          </nav>
          <div className="system">
            <span className={'connection' + (online ? ' online' : '')}>
              <i />
              {online ? '服务已连接' : loading ? '连接中' : '服务未连接'}
            </span>
            {data && (
              <button
                className="access"
                title="查看哪些操作需要管理员权限"
                aria-haspopup="dialog"
                onClick={() => show({ kind: 'access' })}
              >
                <AccessIcon size={17} aria-hidden="true" />
                {data.elevated ? '管理员模式' : '普通权限'}
              </button>
            )}
            <button
              className="icon-button"
              aria-label="显示设置"
              title="显示设置"
              disabled={!data}
              onClick={() => show({ kind: 'settings' })}
            >
              <Settings size={19} />
            </button>
          </div>
        </div>
      </header>
      <main className={'wrap' + (compact ? ' compact' : '')}>
        <div className="heading">
          <div className="heading-text">
            <h1>
              {
                { routes: '活动路由表', topology: '我的上网路径', adapters: '网络接口', lookup: '路由查询' }[
                  view
                ]
              }
            </h1>
            {updateTime && view !== 'lookup' && (
              <span className="updated">
                <Clock3 size={14} />
                更新于 {updateTime}
              </span>
            )}
          </div>
          <div className="actions">
            {undo && (
              <button
                className="btn"
                disabled={!online}
                title={'撤销' + undo.description}
                onClick={() => show({ kind: 'undo', undo })}
              >
                <Undo2 size={17} />
                撤销上一步
              </button>
            )}
            {view !== 'lookup' && (
              <button className="btn" disabled={loading} onClick={() => void refresh(true)}>
                <RefreshCw size={16} className={loading ? 'spin' : ''} />
                刷新
              </button>
            )}
            {(view === 'routes' || view === 'topology') && (
              <>
                {view === 'routes' && (
                  <button
                    className="btn"
                    title="导出符合筛选条件的全部路由为 CSV"
                    disabled={!rows.length}
                    onClick={download}
                  >
                    <Download size={17} />
                    导出
                  </button>
                )}
                <button className="btn primary" disabled={!online} onClick={() => show({ kind: 'add' })}>
                  <Plus size={18} />
                  添加路由
                </button>
              </>
            )}
          </div>
        </div>
        {error && (
          <Alert>
            {error}
            {data && ' 以下是上次读取的数据。'}
            <button className="link" onClick={() => void refresh(true)}>
              重试
            </button>
          </Alert>
        )}
        {!data && !error && (
          <div className="empty">
            <LoaderCircle size={25} className="spin" />
            正在读取 Windows 路由表…
          </div>
        )}
        {data && (
          <>
            {view === 'routes' && (
              <>
                <Stats
                  data={data}
                  selected={q.kind}
                  select={(action) =>
                    action === '接口' ? navigate('adapters', true) : update({ ...cleanQuery, kind: action })
                  }
                />
                <RouteTable
                  rows={rows}
                  adapters={data.adapters}
                  q={q}
                  update={update}
                  show={show}
                  page={page}
                  go={setPage}
                  order={order}
                  sort={(o) => {
                    setOrder(o)
                    setPage(1)
                  }}
                  size={size}
                  resize={(s) => {
                    setSize(s)
                    setPage(1)
                  }}
                />
              </>
            )}
            {(view === 'topology' || view === 'lookup') && (
              <Lookup
                data={data}
                show={show}
                notify={setToast}
                home={view === 'topology'}
                open={() => navigate('lookup')}
              />
            )}
            {view === 'topology' && <Topology data={data} show={show} notify={setToast} />}
            {view === 'adapters' && (
              <Interfaces
                key={String(onlyUp)}
                data={data}
                onlyUp={onlyUp}
                filter={(a) => {
                  update({ ...cleanQuery, nic: adapterKey(a) })
                  navigate('routes')
                }}
              />
            )}
            {modal && (
              <Dialogs
                key={modal.kind}
                state={modal}
                data={data}
                show={show}
                refreshRate={refreshRate}
                setRate={setRate}
                compact={compact}
                setCompact={setCompact}
                verify={(openTable) => {
                  show(null)
                  setData({ ...data, undo: undefined })
                  if (openTable) {
                    update(cleanQuery)
                    navigate('routes')
                  }
                  void refresh(true)
                }}
                saved={(text) => {
                  setToast(text)
                  show(null)
                  if (modal.kind === 'add' && view === 'routes') update(cleanQuery)
                  void refresh()
                }}
              />
            )}
          </>
        )}
        {toast && !modal && (
          <div className="toast">
            <Alert ok>{toast}</Alert>
          </div>
        )}
      </main>
    </>
  )
}

createRoot(document.getElementById('root')!).render(<App />)
