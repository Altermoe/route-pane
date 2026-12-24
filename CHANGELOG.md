# Changelog

## Unreleased

First Windows x64 preview in preparation. No public release has been made from this tree.

- Explore IPv4 and IPv6 routes by adapter and next hop. Query an IP address or domain and switch between resolved addresses.
- Inspect the active routing table, filter by interface and export matching rows. Interface details include gateways, addresses and link status.
- Run in a standalone WebView2 window or explicitly opt into a loopback browser session. The interface is in Simplified Chinese.
- Prepare changes in a normal window. Shield buttons request Windows permission for one confirmed action, including undo. Cancelling the prompt keeps the form open with its values intact.
- Preview static route changes in a wizard. An administrator can add, adjust or remove eligible routes, request persistence and undo the last successful change in the same session. Real writes and recovery still need [VM validation](docs/testing.md).
- Use the RoutePane name for the executable, browser session storage and application data. Earlier local builds used a different folder. Existing backups are left in place and are not imported or replayed. See [troubleshooting](docs/troubleshooting.md).
- Include Windows file metadata, third-party notices and a SHA-256 checksum with the portable distribution. See [release preparation](docs/releasing.md).
