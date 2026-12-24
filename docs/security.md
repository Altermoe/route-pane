# 权限与数据边界

疑似越权、意外写入或信息泄露请按[私密报告流程](../SECURITY.md)处理。本文记录当前代码中的控制措施和限制，真实管理员行为仍需[隔离验收](testing.md)。

## 会话与授权

| 边界 | 已有控制 | 需要留意 |
| --- | --- | --- |
| [桌面窗口](../desktop_windows.go) | WebView2 请求由进程内处理器接收，普通和管理员进程分别使用 `WebView2\user` 与 `WebView2\admin` | 用户数据目录位于 `%LOCALAPPDATA%\RoutePane`，关闭窗口不会主动清空 WebView2 缓存 |
| [浏览器入口](../main_windows.go) | 显式选择后绑定 IPv4 回环地址，以随机凭据建立会话。前端把链接片段移入当前标签页的会话存储，并清除地址栏片段 | 完整链接和浏览器数据应保密。关闭标签页不会结束服务。分享或投屏前请停止服务并隐藏控制台 |
| [会话 API](../internal/host/handler.go) | 固定 Host，校验 API 请求来源和 Bearer 凭据。限制静态资源清单，JSON 请求体上限 8 KiB，拒绝未知字段和多余 JSON | 同一台机器上的其他高权限进程仍可能访问进程数据。不要将回环服务转发给其他设备 |
| [启动权限](../internal/buildres/main.go) | 清单使用 [asInvoker](https://learn.microsoft.com/en-us/windows/win32/sbscs/application-manifests)，按进程令牌显示权限。通常只有最终提交才按次申请 UAC | 从已提权的终端启动或选择以管理员身份运行会继承管理员权限。兼容参数 `-add` 只预填界面，手工传入的草稿编码可逆 |
| [单次辅助进程](../internal/elevation/pipe_windows.go) | 仅通过 `runas` 启动同一 EXE。随机命名的[本机管道](https://learn.microsoft.com/en-us/windows/win32/ipc/named-pipe-security-and-access-rights)限定首个实例及管理员客户端。普通进程比对启动句柄对应的 PID，辅助进程禁用身份模拟并核对 Windows 会话和服务端镜像路径 | 管道名是唯一的辅助模式参数。进程无法通过身份核对时停止操作。路径核对无法防御已被篡改的程序或已控制普通进程的恶意软件 |
| [单次请求](../internal/routing/elevation.go) | 辅助进程复核提权状态、参数、网卡身份、活动和持久值。每次只处理一条静态路由，操作结束即退出 | 更改或撤销均需独立确认。发出后失去回执时状态未知，已授权的操作可能仍在进行。请先核对系统状态 |

## 网络与文件

- IP 选路读取本机状态。域名查询会调用系统解析器，可能产生 DNS 流量。应用不会用查询结果发起连通性测试。
- [持久配置处理](../internal/winroute/persistent_windows.go) 通过系统目录下的 Windows PowerShell 与 NetTCPIP 读取配置，持久改动还会调用 netsh。活动路由通过 IP Helper 管理。无法核实原配置时停止写入。
- [变更备份](../internal/routing/history.go) 在管理员账户的 `%LOCALAPPDATA%\RoutePane\Backups` 生成 JSON，包含路径、接口标识、原值和计划值。记录在执行前创建，可能对应未成功的尝试。备份和导出的 CSV 都是明文，请限制访问和分享范围。
- 单步撤销依赖原会话的内存和当前系统状态。界面只提交撤销 ID。收到成功回执才记录本次更改，无法确认写入结果时清除旧撤销记录。回读或恢复结果不确定时，请先[核实两处配置](testing.md#只读核对)。程序不提供历史文件重放，也不会根据网络连通性自动撤销。
- 当前版本没有 MCP 服务、远程管理接口或后台维护规则。后续设计见[只读 MCP 提案](mcp-plan.md)。
