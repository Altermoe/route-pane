# Security policy · 安全报告

**请勿在公开 Issue、PR、日志或截图中披露漏洞细节。** 请在托管此项目的 GitHub 仓库中打开 **Security → Report a vulnerability**。若入口尚未开启，请用问题表单仅询问私密联系方式，正文可写「请提供安全问题的私密报告渠道」，其余必填项填「不适用」。获得私密渠道后再提供细节。

## Private reports

On the project's GitHub repository, use **Security → Report a vulnerability** when available. Follow [GitHub's private reporting steps](https://docs.github.com/en/code-security/how-tos/report-and-fix-vulnerabilities/report-privately). If the option is unavailable, open a general question asking for a private contact. Keep the subject, issue body and attachments free of incident details. Wait for a private channel before sharing anything sensitive.

Include the affected version or source revision, Windows version, desktop or browser mode, privilege level, impact and a minimal reproduction with invented data. Indicate whether a change reached the active or persistent store, or say that the outcome is unknown. There is no need to demonstrate a real network outage.

Never send session links, tokens, raw backup JSON, CSV exports, unredacted network details or signing material. If a session URL was exposed, stop that session immediately. Browser mode requires stopping the service in its console. Check the current Windows routing state before retrying any interrupted change.

## Scope and support

During the preview, fixes target the current development branch. There is no maintained stable release or promised backport schedule. Examples include an unexpected elevation, an unconfirmed change, access to another session's data or disclosure of private network details. For ordinary usage questions, see [support](SUPPORT.md).

Maintainers should acknowledge reports privately, reproduce with synthetic data or a disposable VM, coordinate a fix with the reporter and publish mitigation guidance once it is safe. See [security boundaries](docs/security.md) and [release checks](docs/releasing.md).
