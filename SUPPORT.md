# Getting help · 获取帮助

Read the [Chinese guide](README.zh-CN.md) or [troubleshooting notes](docs/troubleshooting.md) first. For an unexpected result, choose **Bug report** in Issues. For a new use case, choose **Feature request**. **Question** is for setup and usage. English and Chinese are welcome. Report suspected vulnerabilities [privately](SECURITY.md).

如果电脑无法联网，请优先使用本机控制台。保留当前管理员窗口，先核对上一次操作和当前路由，避免反复提交。请参阅[恢复步骤](docs/troubleshooting.md)。社区无法代替你的网络管理员确认真实的公司网段、网关或 VPN 策略。

## Share a minimal example

- Include the build version or commit, Windows version, mode and privilege level. Describe what you expected, what happened and whether another program or VPN changed the network.
- Use example addresses such as `192.0.2.10`, `198.51.100.0/24` and `2001:db8::/32`. Preserve prefix lengths, overlaps and metric relationships when replacing addresses. Rename interfaces to names like `Adapter A` and `VPN B`.
- Remove internal domains, gateway addresses, MAC addresses, adapter identifiers, VPN names and personal paths. Never upload real route exports, backups, browser session URLs or tokens. For screenshots, prefer the [sample data generator](scripts/preview.mjs).

请使用模拟数据复现。不要在反馈中贴出公司域名、真实地址、网卡标识、会话链接、CSV 或备份 JSON。若只是想了解工具能做什么，请选择 **Question**，无需提供实际网络配置。
