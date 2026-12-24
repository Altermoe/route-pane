# Contributing to RoutePane

English and Chinese are welcome. Please read the [code of conduct](CODE_OF_CONDUCT.md). Use [private reporting](SECURITY.md) for security issues. For a new feature, describe the problem, what Windows should do and what the user should see. Check the [roadmap](docs/roadmap.md) for related work.

## Set up

Use Windows x64, PowerShell 7, Go 1.26+, Node.js 24+ and npm. Install WebView2 for the desktop and Edge for browser tests. Open an ordinary terminal in your working copy. No administrator rights are needed.

```powershell
.\build.ps1
.\bin\RoutePane.exe
```

Close the app before rebuilding. Use `.\build.ps1 -SkipInstall` after the initial installation if the lockfile is unchanged. Run the frontend build before testing the root Go package because it embeds `web/assets/app.js`. The [architecture notes](docs/architecture.md) describe the boundaries between the UI, host and Windows.

## Make a small change

Design new features for first-time users. Follow the [interface guidelines](AGENTS.md). Let people preview the effect before requesting access. Use the shared shield and action label for the final step, preserve input on cancellation and show how to check an uncertain result.

1. Create a branch and add a regression test for the behavior. Keep unrelated formatting changes out of the diff. Use `gofmt` for Go and the pinned Prettier configuration for frontend files.
2. Use documentation addresses and simulated adapters. Never rely on the reviewer's machine having a particular route. Use the existing table and interface test doubles to cover success, cancellation, partial failure and undo. Keep OS writes and real elevation out of automated tests.
3. Keep the [Chinese manual](README.zh-CN.md) and [English overview](README.md) accurate. To update screenshots, run `npm.cmd run preview` after the UI build and inspect the resulting `docs/*.png`. This uses mock data.
4. Commit relevant lockfiles with dependency changes. Review [third-party notices](THIRD_PARTY_NOTICES.md) against the new code and licenses. Check your Git author email before contributing to a public repository.

## Verify and submit

```powershell
.\scripts\package.ps1
.\scripts\check-desktop.ps1 -RequireContent
```

The first command performs a clean npm install, build, tests, static checks, documentation and notice checks, browser E2E and local ZIP packaging. Use `$env:BROWSER_CHANNEL = 'chrome'` for an installed Chrome instead of Edge. The second needs an interactive desktop. For a quick iteration run `npm.cmd test` or `go test -tags production ./...` after building. See the [test matrix](docs/testing.md) for exact coverage.

Describe the change and which checks you ran, skipped or could only simulate. For UI changes include a mock screenshot where useful. For changes affecting permissions, writes or backups, describe failure behavior and recovery. Real write testing belongs in an isolated, recoverable VM. Keep private logs and network exports out of commits and review comments.

Contributions are accepted under the project's [MIT License](LICENSE). Include permission and attribution details for any new third-party material.
