import { useEffect, useRef, useState } from 'react'
import { Copy, Info, LoaderCircle, Pencil, ShieldCheck, Trash2, X } from 'lucide-react'
import { api, message } from './api'
import type { Draft, ModalState, Snapshot } from './model'
import { getAdapter, isDefault } from './model'
import { BackupNote, MetricField, RouteSummary, RouteWizard } from './RouteWizard'
import { Alert, Details, Select } from './Shared'

const labels = {
  detail: '路由详情',
  settings: '显示设置',
  add: '添加路由',
  edit: '修改优先级',
  undo: '撤销最近一次更改',
  delete: '删除路由',
  access: '访问权限',
}
interface Props {
  state: ModalState
  data: Snapshot
  show: (s: ModalState | null) => void
  saved: (s: string) => void
  notify: (s: string) => void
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
  notify,
  refreshRate,
  setRate,
  compact,
  setCompact,
}: Props) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState('')
  const [review, setReview] = useState(false)
  const mode = state.kind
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
    if (!busy) show(null)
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
    if (error) dialog.current?.querySelector('[role=alert]')?.scrollIntoView({ block: 'nearest' })
  }, [error])
  async function run(fn: () => Promise<void>) {
    setError('')
    setBusy(true)
    try {
      await fn()
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy(false)
    }
  }
  const cancel = (
    <button type="button" className="btn" disabled={busy} onClick={close}>
      取消
    </button>
  )
  const progress = busy && <LoaderCircle className="spin" size={17} />
  const openAdmin = (add = false, seed?: Draft) =>
    void run(async () => {
      await api('admin', 'POST', { confirm: true, add, seed })
      notify('已启动管理员服务，请切换到新窗口。')
      show(null)
    })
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
                data.elevated ? (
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
                  <button className="btn primary" onClick={() => openAdmin()} disabled={busy}>
                    {progress || <ShieldCheck size={17} />}
                    以管理员身份重启并继续
                  </button>
                )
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
              <ShieldCheck size={23} />
              {data.elevated ? '管理员模式' : '当前为只读模式'}
            </div>
            <p>
              {data.elevated
                ? '可以添加路由、修改手动路由的优先级或删除手动路由。系统维护的路由仅供查看。'
                : '当前可查看、查询和导出路由。添加、修改或删除路由需要 Windows 管理员权限。'}
            </p>
            {!data.elevated && (
              <p>
                Windows 授权后会打开独立的管理员窗口，当前窗口保持只读。
                {state.add &&
                  (state.seed
                    ? '已选路径会带到新窗口，请核对后再确认添加。'
                    : '新窗口会直接打开添加向导，确认前不会更改网络。')}
              </p>
            )}
            {data.elevated && (
              <p>
                每次更改前都会在本机备份。可在本次管理员会话中撤销最近一次更改。 在文件资源管理器中打开{' '}
                <code className="backup-folder">%LOCALAPPDATA%\RoutePilot\Backups</code> 可以查看备份记录。
              </p>
            )}
            <footer>
              {data.elevated ? (
                <button className="btn primary" onClick={close}>
                  知道了
                </button>
              ) : (
                <>
                  {cancel}
                  <button
                    className="btn primary"
                    disabled={busy}
                    onClick={() => openAdmin(!!state.add, state.seed)}
                  >
                    {progress || <ShieldCheck size={17} />}以管理员身份重启并继续
                  </button>
                </>
              )}
            </footer>
          </div>
        )}
        {mode === 'undo' && (
          <>
            {data.undo ? (
              <>
                <p>即将撤销以下操作，恢复这条路由上次更改前的设置。</p>
                <div className="undo-description">{data.undo.description}</div>
                <p className="hint caution">
                  <Info size={17} />
                  恢复后立即生效，可能影响当前连接。其他路由保持不变。
                </p>
              </>
            ) : (
              <p>本次管理员会话中没有可撤销的更改。</p>
            )}
            <footer>
              {cancel}
              <button
                type="button"
                className="btn primary"
                disabled={busy || !data.undo || !data.elevated}
                onClick={() =>
                  void run(async () => {
                    if (!data.undo || !data.elevated) return
                    await api('undo', 'POST', { id: data.undo.id })
                    saved('已撤销最近一次更改')
                  })
                }
              >
                {progress}确认撤销
              </button>
            </footer>
          </>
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
              setError('')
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
              if (busy || !data.elevated || !r.editable) return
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
              <MetricField value={metric} change={setMetric} persistent={typeof retention === 'number'} />
            )}
            {mode === 'delete' && <p>确定删除这条路由吗？依赖它的设备或网站可能无法访问。</p>}
            <BackupNote isDefault={isDefault(r)} existing />
            <footer>
              {cancel}
              <button
                className={'btn ' + (mode === 'delete' ? 'danger' : 'primary')}
                type="submit"
                disabled={
                  busy || !r.editable || !data.elevated || (mode === 'edit' && Number(metric) === r.metric)
                }
              >
                {progress}
                {mode === 'delete' ? '确认删除' : '保存修改'}
              </button>
            </footer>
          </form>
        )}
        {error && <Alert>{error}</Alert>}
      </div>
    </dialog>
  )
}
