# RoutePane

**Which network will Windows use for this address?** Enter a domain or IP to see the source address, network adapter, next hop and matching route. RoutePane also lets you inspect the full routing table and manage static routes.

[简体中文使用手册](README.zh-CN.md) · [Build from source](#build-from-source) · [Troubleshooting](docs/troubleshooting.md) · [Roadmap](docs/roadmap.md)

**Windows x64 · Simplified Chinese interface · Source preview · [MIT](LICENSE)**

![RoutePane showing the route to a private address through an office VPN, using sample data](docs/lookup.png)

## Try a lookup

1. [Build RoutePane](#build-from-source) and open `bin\RoutePane.exe` as a normal user. The desktop app uses the [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/). It opens its own window without a local TCP listener.
2. Open **路由查询** (route lookup), enter `127.0.0.1` and click **查询路由**. This checks the local loopback route without changing anything.
3. Try a destination you care about. For example, with an existing VPN connected, check which interface Windows selects for an internal IP. Domain names use the system resolver. Switch between resolved addresses to compare their routes.

The diagram shows the decision on this computer. RoutePane uses `GetBestRoute2` without probing the destination. An application proxy, further hops or a remote firewall can affect connectivity. RoutePane cannot create a VPN, join two LANs or configure a remote router.

## Explore the network

![Default gateways and manually configured routes grouped by adapter, using sample data](docs/topology.png)

- **拓扑图** groups default and static routes by adapter. Expand system routes, select an adapter to filter or click a destination to inspect it.
- **路由表** lists active IPv4 and IPv6 routes. Compare route and interface metrics, filter by gateway or adapter, and export all matching rows to CSV.
- **网络接口** shows addresses, gateways, link status, speed and MTU. Check the [full guide](README.zh-CN.md) for more screenshots and controls.

## Changing a route

> **Preview feature.** Real UAC transitions, administrator writes, recovery after loss of connectivity and reboot persistence still need [isolated Windows testing](docs/testing.md). Changing a default route can disconnect a remote session immediately. Use a recoverable test machine with local console access.

Open **添加路由** (add a route) and review the proposed path in the same window. Viewing, editing a draft and previewing a change need no elevation. The final shield button names the action. In a normal session, Windows asks for permission to add, change, delete or undo one route. Cancelling leaves your form intact. On approval a short-lived helper checks and applies the change, then exits. The main window keeps its original permissions.

Persistence is optional on creation. Changes to an existing persistent route also affect its saved configuration. If you explicitly launch RoutePane with administrator rights, confirming a change applies it directly.

Before a write, RoutePane saves the affected route and its intended values under `%LOCALAPPDATA%\RoutePane\Backups` for the administrator account. A backup alone cannot confirm success. **撤销上一步** can undo the last successful change in the original session if the state still matches. Closing the app leaves applied changes in place. If the outcome is uncertain, refresh and check both route stores before doing anything else.

## Build from source

Use Windows x64, PowerShell 7, Go 1.26+ and Node.js 24+ with npm. The first build downloads dependencies. The build script installs from the lockfile, checks TypeScript, builds the UI, generates Windows resources, runs frontend and Go tests and produces a single GUI executable.

```powershell
.\build.ps1
.\bin\RoutePane.exe
```

For another build with the same dependencies, run `.\build.ps1 -SkipInstall`. The executable embeds the UI. Rebuild it after editing the frontend. End users need no Go, Node.js or Wails CLI.

**Browser mode** is available with `.\bin\RoutePane.exe -port 0`. This opens a private session on `127.0.0.1`. Keep the entire link private. Press Ctrl+C in the service console to stop the session. Closing the browser tab leaves the service running.

## Contribute

[Development and tests](CONTRIBUTING.md) · [Architecture](docs/architecture.md) · [Release checks](docs/releasing.md) · [Changelog](CHANGELOG.md) · [Code of conduct](CODE_OF_CONDUCT.md)

Questions and reports are welcome in English or Chinese. [Use sample data](SUPPORT.md) and keep session URLs, backups and real network exports private. Report suspected security problems through [private disclosure](SECURITY.md).

RoutePane is distributed under the [MIT License](LICENSE). See [third-party notices](THIRD_PARTY_NOTICES.md) for the components included in the executable.
