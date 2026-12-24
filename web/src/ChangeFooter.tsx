import { LoaderCircle, Shield, ShieldCheck } from 'lucide-react'

const actions = {
  add: { authorize: '授权并添加', confirm: '确认添加' },
  edit: { authorize: '授权并保存', confirm: '保存修改' },
  delete: { authorize: '授权并删除', confirm: '确认删除' },
  undo: { authorize: '授权并撤销', confirm: '确认撤销' },
}

interface Props {
  action: keyof typeof actions
  elevated: boolean
  busy: boolean
  disabled?: boolean
  back: () => void
}

// Only final submissions request Windows permission. Keep previews and navigation separate.
export function ChangeFooter({ action, elevated, busy, disabled, back }: Props) {
  const Icon = elevated ? ShieldCheck : Shield
  const label = elevated ? actions[action].confirm : actions[action].authorize
  const explanation = elevated
    ? '确认后将直接执行，不会再次请求授权。'
    : '授权只对本次操作有效，取消后路由不变。'
  const progress = elevated ? '正在处理，请勿关闭窗口。' : '请留意 Windows 的授权提示，完成前请勿关闭窗口。'
  return (
    <>
      <div className="permission-note" id="permission-note">
        <Icon size={19} aria-hidden="true" />
        <div>
          <strong>{elevated ? '当前已具备管理员权限' : '需要 Windows 管理员权限'}</strong>
          <span role="status">{busy ? progress : explanation}</span>
          <span>
            {action === 'undo'
              ? '撤销前会自动备份，撤销后不能重做。'
              : '更改前会自动备份，可在本窗口撤销最近一次更改。'}
          </span>
        </div>
      </div>
      <footer>
        <button className="btn" type="button" disabled={busy} onClick={back}>
          {action === 'add' ? '返回修改' : '取消'}
        </button>
        <button
          className={'btn confirm-change ' + (action === 'delete' ? 'danger' : 'primary')}
          type="submit"
          aria-describedby="permission-note"
          disabled={busy || disabled}
        >
          {busy ? (
            <LoaderCircle className="spin" size={17} aria-hidden="true" />
          ) : (
            <Icon size={17} aria-hidden="true" />
          )}
          {busy ? '正在处理…' : label}
        </button>
      </footer>
    </>
  )
}
