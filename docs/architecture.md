# RoutePane 架构

Windows x64 进程同时托管前端资源和路由服务。用户选择桌面或浏览器入口，两者共用一次启动创建的会话。普通会话在原窗口中保存单步撤销状态，按需启动一次性管理员辅助进程。

```text
React / TypeScript
    ├─ 桌面　WebView2 → Wails 进程内资源中间件
    └─ 浏览器　HTTP → 127.0.0.1
                         ↓
                 host.Session.Handler
                         ↓
                   routing.Service
                  ↙               ↘
           adapters.System      winroute.Table
           网卡、权限、地址        活动路由、选路、持久配置
```

## 从一个目标到一条路径

1. [启动入口](../main_windows.go) 从 EXE 读取打包后的页面、脚本、样式和图标，创建服务并选择入口。[桌面窗口](../desktop_windows.go) 接管 WebView2 的本地资源请求。两种入口的前端均通过 [api.ts](../web/src/api.ts) 请求相对路径。
2. [会话处理器](../internal/host/handler.go) 校验来源、凭据和字段。`GET /api/snapshot` 读取当前接口和活动表，[路由服务](../internal/routing/service.go) 关联接口、度量和可编辑状态。打开对应手动路由的详情时，`GET /api/retention` 单独读取持久配置。
3. `POST /api/lookup` 进入[查询服务](../internal/routing/lookup.go)。IP 直接参与选路。域名交给系统解析器，保留解析顺序和可切换地址。[Windows 适配层](../internal/winroute/table_windows.go) 调用 `GetBestRoute2` 取得命中路由和源地址。查询和快照采样时刻可能不同。
4. [前端入口](../web/src/main.tsx) 管理快照、筛选和刷新。[拓扑计算](../web/src/topology.ts) 与 [SVG 视图](../web/src/TopologyView.tsx) 组合出口和目标，按可视区域绘制。路由表和 CSV 使用自己的筛选结果。

## 从预览到写入

[向导](../web/src/RouteWizard.tsx) 生成待确认参数。打开、填写、预览、返回都在原窗口完成。[共用确认区](../web/src/ChangeFooter.tsx) 显示权限说明、具体动作和撤销范围。最终提交才调用 `/api/routes` 或 `/api/undo`。同一会话已有操作在处理时拒绝新的提交。

1. 普通进程检查输入、接口、活动路由和持久配置。无变化或校验失败就结束。撤销只接受本会话最近一次成功更改的 ID，由 Go 服务从内存构造反向更改。
2. [授权通信](../internal/elevation/pipe_windows.go) 通过 Windows 请求以管理员权限启动同一 EXE。命令行只传随机管道标识。双方核对身份后，辅助进程接收一条路由的键、接口标识及前后状态。它不启动窗口和浏览器服务。
3. [辅助进程](../internal/routing/elevation.go) 重新校验参数、网卡和两份配置，执行一次操作后回传结果并退出。普通进程收到成功回执后才更新撤销记录。取消授权保留原表单和上次撤销记录。结果不明时停止重试并提示核对。
4. 如果调用方本身已是管理员，窗口会标明权限。用户确认后在当前进程执行同样的备份和更改流程。

[变更协调](../internal/routing/history.go) 重新核对网卡及原值，先备份再写入。若涉及[持久配置](../internal/winroute/persistent_windows.go)，会考虑 Windows 同时更新活动表的情况。部分失败时按实际状态尝试恢复，遇到外部变更会停止。详见[权限与数据边界](security.md)和[测试手册](testing.md)。

## 构建路径

[build.ps1](../build.ps1) 从锁文件安装依赖，经 TypeScript 和 [esbuild](../scripts/build-options.mjs) 生成 `web/assets/app.js`。[资源生成器](../internal/buildres/main.go) 写入图标、清单和版本信息。Go 使用 `production` 标签与 GUI 子系统生成 `bin/RoutePane.exe`。[打包脚本](../scripts/package.ps1) 再校验依赖归属、元数据和浏览器行为，生成带许可的 ZIP。
