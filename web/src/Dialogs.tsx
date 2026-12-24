import { useEffect, useRef, useState } from 'react'
import { Copy, Info, Pencil, RefreshCw, Shield, ShieldCheck, Trash2, X } from 'lucide-react'
import { api, ElevationCancelled, message, ResultUnknown } from './api'
import { ChangeFooter } from './ChangeFooter'
import type { ModalState, Snapshot } from './model'
import { getAdapter, isDefault } from './model'
import { ChangeWarning, MetricField, RouteSummary, RouteWizard } from './RouteWizard'
import { Alert, Details, Select } from './Shared'

const labels = {
  detail: '路由详情',
  settings: '显示设置',
  add: '添加路由',
  edit: '修改优先级',
  undo: '撤销最近一次更改',
  delete: '删除路由',
  access: '访问权限',
  verify: '请核对路由',
}
interface Props {
  state: ModalState
  data: Snapshot
  show: (s: ModalState | null) => void
  saved: (s: string) => void
  verify: (openTable: boolean) => void
  refreshRate: number
  setRate: (n: number) => void
  compact: boolean
  setCompact: (b: boolean) => void
}

export function Dialogs({
  state,
  data,
  show,
  saved,
  verify,
  refreshRate,
  setRate,
  compact,
  setCompact,
}: Props) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState<Error>()
  const [review, setReview] = useState(false)
  const mode = state.kind
  const AccessIcon = data.elevated ? ShieldCheck : Shield
  const r = 'route' in state ? state.route : null
  const [retention, setRetention] = useState<number | null | 'unavailable'>()
  useEffect(() => {
    if (!r?.editable) return
    let current = true
    api<{ metric: number | null }>('retention?id=' + encodeURIComponent(r.id))
      .then((info) => {
        if (current) setRetention(info.metric)
      })
      .catch(() => {
        if (current) setRetention('unavailable')
      })
    return () => {
      current = false
    }
  }, [r])
  const retained = r?.editable && (
    <p className="retention" role="status">
      {retention === undefined
        ? '正在检查重启后是否保留…'
        : retention === 'unavailable'
          ? '暂时无法确认重启后是否保留。写入前会再次检查。'
          : retention === null
            ? '仅在本次开机期间有效，重启后不保留。'
            : '重启后保留' + (retention !== r.metric ? '，重启后的优先级为 ' + retention : '') + '。'}
    </p>
  )
  const [metric, setMetric] = useState(String(r?.metric ?? 5))
  const close = () => {
    if (busy) return
    if (mode === 'verify') verify(false)
    else show(null)
  }
  useEffect(() => {
    const d = dialog.current!
    d.showModal()
    return () => d.close()
  }, [])
  useEffect(() => {
    const d = dialog.current!
    d.scrollTop = 0
    if (review) d.querySelector<HTMLElement>('#dialog-title')?.focus()
    else
      d.querySelector<HTMLInputElement>('input[type=text],input[type=number]:not([hidden] *)')?.focus({
        preventScroll: true,
      })
  }, [review])
  useEffect(() => {
    if (error) dialog.current?.querySelector('.notice')?.scrollIntoView({ block: 'nearest' })
  }, [error])
  async function run(fn: () => Promise<void>) {
    if (busy) return
    setError(undefined)
    setBusy(true)
    try {
      await fn()
    } catch (e) {
      if (e instanceof ResultUnknown) show({ kind: 'verify', message: e.message })
      else setError(e instanceof Error ? e : new Error(message(e)))
    } finally {
      setBusy(false)
    }
  }
  return (
    <dialog
      className={mode === 'add' ? 'wizard-dialog' : undefined}
      ref={dialog}
      aria-labelledby="dialog-title"
      onCancel={(e) => {
        e.preventDefault()
        close()
      }}
      onClick={(e) => {
        if (e.target === dialog.current) close()
      }}
    >
      <div className="dialog-content">
        <div className="dialog-header">
          <h2 id="dialog-title" tabIndex={-1}>
            {review ? '确认添加路由' : labels[mode]}
          </h2>
          <button className="icon-button" aria-label="关闭" disabled={busy} onClick={close}>
            <X size={20} />
          </button>
        </div>
        {state.kind === 'verify' && (
          <>
            <Alert>{state.message}</Alert>
            <p>请先核对目标地址、网卡和优先级。备份记录保存在授权的管理员账户下。</p>
            <code className="backup-folder">%LOCALAPPDATA%\RoutePane\Backups</code>
            <footer>
              <button className="btn primary" onClick={() => verify(true)}>
                <RefreshCw size={16} aria-hidden="true" />
                刷新并查看路由表
              </button>
            </footer>
          </>
        )}
        {mode === 'detail' && r && (
          <>
            <Details r={r} adapters={data.adapters} />
            {retained}
            {!r.editable && (
              <p className="hint">
                <Info size={17} />
                此路由由系统维护，仅供查看。
              </p>
            )}
            <footer>
              <button
                className="btn"
                onClick={() =>
                  void run(async () => {
                    await navigator.clipboard.writeText(r.destination)
                    setCopied(true)
                  })
                }
              >
                <Copy size={16} />
                {copied ? '已复制' : '复制目标'}
              </button>
              {r.editable ? (
                <>
                  <button className="btn danger-text" onClick={() => show({ kind: 'delete', route: r })}>
                    <Trash2 size={16} />
                    删除
                  </button>
                  <button className="btn primary" onClick={() => show({ kind: 'edit', route: r })}>
                    <Pencil size={16} />
                    修改优先级
                  </button>
                </>
              ) : (
                <button className="btn primary" onClick={close}>
                  关闭
                </button>
              )}
            </footer>
          </>
        )}
        {state.kind === 'access' && (
          <div>
            <div className="permission">
              <AccessIcon size={23} aria-hidden="true" />
              {data.elevated ? '当前已具备管理员权限' : '仅在更改路由时申请管理员权限'}
            </div>
            <p>
              {data.elevated
                ? '你已使用管理员权限启动 RoutePane。确认更改后会直接执行。如需每次单独授权，请退出后双击应用图标启动。'
                : '查看、查询、导出和填写表单都无需授权。添加、修改、删除或撤销时，点击带盾牌的确认按钮，Windows 会请你授权。'}
            </p>
            {!data.elevated && (
              <p>授权只用于这次操作，当前窗口仍以普通权限运行。取消授权不会更改路由，已填内容会保留。</p>
            )}
            <p>系统维护的路由仅供查看。最近一次更改可在本窗口撤销，退出应用后无法撤销。</p>
            <p>
              每次更改前都会自动备份。要查看备份，请使用授权的管理员账户，在文件资源管理器中打开
              <code className="backup-folder">%LOCALAPPDATA%\RoutePane\Backups</code>
            </p>
            <footer>
              <button className="btn primary" onClick={close}>
                知道了
              </button>
            </footer>
          </div>
        )}
        {state.kind === 'undo' && (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void run(async () => {
                await api('undo', 'POST', { id: state.undo.id })
                saved('已撤销最近一次更改')
              })
            }}
          >
            <p>撤销以下操作，恢复这条路由原来的设置。</p>
            <div className="undo-description">{state.undo.description}</div>
            <p className="hint caution">
              <Info size={17} />
              恢复后立即生效，可能影响当前连接。其他路由保持不变。
            </p>
            <ChangeFooter action="undo" elevated={data.elevated} busy={busy} back={close} />
          </form>
        )}
        {mode === 'settings' && (
          <>
            <div className="setting">
              <span>自动刷新</span>
              <Select label="自动刷新" value={String(refreshRate)} change={(v) => setRate(Number(v))}>
                <option value="0">关闭</option>
                {[10, 30, 60].map((n) => (
                  <option value={n} key={n}>
                    每 {n} 秒
                  </option>
                ))}
              </Select>
            </div>
            <label className="setting">
              <span>紧凑表格</span>
              <input type="checkbox" checked={compact} onChange={(e) => setCompact(e.target.checked)} />
            </label>
            <p className="muted">设置在当前会话内生效。页面隐藏或正在查看弹窗时暂停自动刷新。</p>
            <footer>
              <button className="btn primary" onClick={close}>
                完成
              </button>
            </footer>
          </>
        )}
        {state.kind === 'add' && (
          <RouteWizard
            data={data}
            seed={state.seed}
            busy={busy}
            close={close}
            review={review}
            setReview={(value) => {
              setError(undefined)
              setReview(value)
            }}
            edit={(route) => show({ kind: 'edit', route })}
            save={(body) =>
              void run(async () => {
                await api('routes', 'POST', body)
                saved('已添加路由 ' + body.destination)
              })
            }
          />
        )}
        {r && (mode === 'edit' || mode === 'delete') && (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              if (!r.editable || (mode === 'edit' && Number(metric) === r.metric)) return
              void run(async () => {
                const key = { id: r.id, expectedMetric: r.metric }
                if (mode === 'edit') {
                  await api('routes', 'PATCH', { ...key, metric: Number(metric) })
                  saved('已更新路由优先级')
                } else {
                  await api('routes', 'DELETE', key)
                  saved('已删除路由 ' + r.destination)
                }
              })
            }}
          >
            <RouteSummary {...r} nic={getAdapter(r, data.adapters)} />
            {retained}
            {mode === 'edit' && (
              <MetricField
                value={metric}
                change={setMetric}
                disabled={busy}
                persistent={typeof retention === 'number'}
              />
            )}
            {mode === 'delete' && <p>确定删除这条路由吗？依赖它的设备或网站可能无法访问。</p>}
            <ChangeWarning isDefault={isDefault(r)} warnPersistent={retention !== null} />
            <ChangeFooter
              action={mode}
              elevated={data.elevated}
              busy={busy}
              disabled={!r.editable || (mode === 'edit' && Number(metric) === r.metric)}
              back={close}
            />
          </form>
        )}
        {error instanceof ElevationCancelled ? (
          <div role="status" className="notice cancelled">
            <Info size={17} aria-hidden="true" />
            {error.message} 可在此重试。
          </div>
        ) : (
          error && <Alert>{error.message}</Alert>
        )}
      </div>
    </dialog>
  )
}
