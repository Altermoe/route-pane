# RoutePane 架构

Windows x64 进程同时托管前端资源和路由服务。用户选择桌面或浏览器入口，两者共用一次启动创建的会话。一个管理员窗口有自己的进程、服务和撤销状态。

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

[向导](../web/src/RouteWizard.tsx) 生成待确认参数。普通窗口可申请启动新的管理员进程，草稿只用于预填。管理员确认后，`/api/routes` 处理新增、修改度量或删除。`/api/undo` 尝试恢复本会话最近一次成功的操作。

[变更协调](../internal/routing/history.go) 重新核对网卡及原值，先备份再写入。若涉及[持久配置](../internal/winroute/persistent_windows.go)，会考虑 Windows 同时更新活动表的情况。部分失败时按实际状态尝试恢复，遇到外部变更会停止。详见[权限与数据边界](security.md)和[测试手册](testing.md)。

## 构建路径

[build.ps1](../build.ps1) 从锁文件安装依赖，经 TypeScript 和 [esbuild](../scripts/build-options.mjs) 生成 `web/assets/app.js`。[资源生成器](../internal/buildres/main.go) 写入图标、清单和版本信息。Go 使用 `production` 标签与 GUI 子系统生成 `bin/RoutePane.exe`。[打包脚本](../scripts/package.ps1) 再校验依赖归属、元数据和浏览器行为，生成带许可的 ZIP。
