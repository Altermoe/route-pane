# 开源准备与发布检查

目标为 Windows x64 绿色版。首个预览标签建议使用 `v0.1.0-beta.1`。本地开发包、GitHub 草稿和公开 Release 分开管理。前端包保留 `private: true`，产品版本由 Git 标签提供。

## 首次公开前

- [x] 确认 RoutePane 名称、[MIT 许可证](../LICENSE)、署名、双语入口、[第三方声明](../THIRD_PARTY_NOTICES.md)和贡献说明。
- [x] 配置社区模板、最小权限的 Windows CI、标签构建与草稿工作流。脚本不执行 Git 提交、创建标签或推送。
- [ ] **选择公开身份和历史。** 检查 `git log --all --format='%h %an <%ae> %cn <%ce>'` 和未来提交使用的邮箱。保留原始开发历史时，旧提交中的邮箱会一同公开。若不希望公开，可从审阅过的无历史源码快照在独立目录建立公开仓库，先设置公开身份，再首次提交。保留原仓库作为私有开发记录。
- [ ] 复核将要公开的全部文件和截图，只收录模拟数据。排除凭据、签名材料、备份、导出、缓存和构建产物。若保留历史也检查旧提交。不要直接压缩整个工作目录。
- [ ] 在托管平台确认仓库归属和可见性，配置私密漏洞报告、敏感信息扫描和推送保护。按实际权限核对 [SECURITY.md](../SECURITY.md) 和问题模板中的反馈入口。配置分支及标签保护，限制发布权限。参考 [GitHub 私密报告说明](https://docs.github.com/en/code-security/how-tos/report-and-fix-vulnerabilities/report-privately)和 [Actions 安全实践](https://docs.github.com/en/actions/reference/security/secure-use)。
- [ ] 按[测试手册](testing.md)对候选构建执行 P0 隔离实测。公开说明覆盖范围、失败和未测项，保留写入预览提示。不得将模拟结果写成真实管理员验收。

## 本地验证

在 Windows x64 普通权限 PowerShell 7 中运行，需 Go 1.26+、Node.js 24+、npm 和 Edge。使用 Chrome 时设置 `$env:BROWSER_CHANNEL = 'chrome'`。桌面检查还需要交互式会话与 WebView2。

```powershell
.\scripts\package.ps1
.\scripts\check-desktop.ps1 -RequireContent
Get-FileHash .\dist\RoutePane-dev-windows-amd64.zip -Algorithm SHA256
Get-Content .\dist\RoutePane-dev-windows-amd64.zip.sha256
```

[打包脚本](../scripts/package.ps1) 调用 [build.ps1](../build.ps1) 全量构建并运行单元测试，再执行 Go 模块与静态检查、相对文档链接检查、实际依赖和内嵌 JS 核对、EXE 属性检查及浏览器端到端测试。输出 ZIP 仅含 `RoutePane.exe`、`LICENSE`、`THIRD_PARTY_NOTICES.md` 和双语 `README.txt`。摘要文件在 ZIP 旁，用于检查文件一致性。当前脚本没有代码签名步骤。

开发构建产品版本以 `v0.0.0-dev` 开头。有本地提交时附短提交号，有未提交变更时再附 `.dirty`。开发 ZIP 可用于测试，不作为某个发布标签的产物。

## 从标签到草稿

1. 核对[更新记录](../CHANGELOG.md)、README、[包内说明](portable.txt)及测试状态。依赖更新后检查第三方许可正文和内置代码的独立归属。版本检查脚本只能发现清单、版本及前端产物的差异。
2. 从已审阅的提交准备干净工作树。标签格式为 `vX.Y.Z`，可加 `-alpha.N`、`-beta.N` 或 `-rc.N`。各段为 0 到 65535 的十进制整数，不含多余前导零。完整标签写入 ProductVersion，Windows 四段数字为 X.Y.Z.N，正式版的 N 为 0。区分预览与正式版请使用完整标签。
3. 已存在指向当前 HEAD 的标签时，可运行 `.\scripts\package.ps1 -ReleaseTag v0.1.0-beta.1`。应从干净检出开始。标签不匹配、工作区有改动、依赖声明不符或验证失败都会中止。对照 EXE 属性的 Comments、`go version -m bin/RoutePane.exe` 和目标提交。
4. 经维护者决定推送版本标签后，[发布工作流](../.github/workflows/release.yml) 复用[只读 CI](../.github/workflows/ci.yml)。独立任务核对摘要，仅使用已有标签[创建草稿](https://cli.github.com/manual/gh_release_create)。预览标签设置为预发布。分支和 PR 只生成 CI 构件。
5. 人工核对草稿中的版本、安装说明、限制、签名状态和变更记录。下载并解压候选 ZIP，重新计算 SHA-256，复核许可文件并在隔离环境测试实际待发的 EXE。未通过时保留草稿，修复后换用新标签。最终发布需由维护者主动执行。
