[CmdletBinding()]
param(
    [string]$Exe = (Join-Path $PSScriptRoot '..\bin\RoutePane.exe'),
    [switch]$RequireContent
)
$ErrorActionPreference = 'Stop'

if (-not ('RoutePane.WindowCheck' -as [type])) {
    Add-Type -Namespace RoutePane -Name WindowCheck -MemberDefinition @'
        [System.Runtime.InteropServices.DllImport("user32.dll")]
        public static extern bool IsWindowVisible(System.IntPtr hwnd);
        [System.Runtime.InteropServices.DllImport("user32.dll")]
        public static extern uint GetWindowThreadProcessId(System.IntPtr hwnd, out uint processId);
'@
}

function Test-RoutePaneWindow($Process, [IntPtr]$Handle) {
    if ($Handle -eq [IntPtr]::Zero -or $Process.HasExited) { return $false }
    [uint32]$owner = 0
    [void][RoutePane.WindowCheck]::GetWindowThreadProcessId($Handle, [ref]$owner)
    return $owner -eq $Process.Id -and [RoutePane.WindowCheck]::IsWindowVisible($Handle)
}

function Find-RoutePaneText($Root, [string]$Name) {
    $condition = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, $Name)
    return $Root.FindFirst([Windows.Automation.TreeScope]::Descendants, $condition)
}

function Wait-RoutePaneControl($Root, [string]$Name) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        $element = Find-RoutePaneText $Root $Name
        if ($element -and $element.Current.IsEnabled) { return $element }
        Start-Sleep -Milliseconds 150
    } while ($timer.Elapsed.TotalSeconds -lt 8)
    throw "Missing or disabled RoutePane control [$Name]."
}

function Test-RoutePaneLookup($Root) {
    $invoke = [Windows.Automation.InvokePattern]::Pattern
    (Wait-RoutePaneControl $Root '路由查询').GetCurrentPattern($invoke).Invoke()
    $null = Wait-RoutePaneControl $Root '访问这个地址会走哪条路？'
    $inputBox = Wait-RoutePaneControl $Root '目标 IP 或域名'
    $inputBox.GetCurrentPattern([Windows.Automation.ValuePattern]::Pattern).SetValue('127.0.0.1')
    (Wait-RoutePaneControl $Root '查询路由').GetCurrentPattern($invoke).Invoke()
    $null = Wait-RoutePaneControl $Root '路由详情'
    $null = Wait-RoutePaneControl $Root '127.0.0.1'
    Write-Host 'WebView2 loopback route lookup passed.'
}

function Test-RoutePaneDraft($Root) {
    # Stop on the first screen. This exercise never submits a route request.
    $invoke = [Windows.Automation.InvokePattern]::Pattern
    (Wait-RoutePaneControl $Root '添加路由').GetCurrentPattern($invoke).Invoke()
    $null = Wait-RoutePaneControl $Root '要去哪个 IP 或网段'
    $null = Wait-RoutePaneControl $Root '下一步'
    (Wait-RoutePaneControl $Root '取消').GetCurrentPattern($invoke).Invoke()
    Write-Host 'WebView2 opened and dismissed a draft in the original window.'
}

# Launch directly, without shell elevation or a console. Never locate an existing app by name.
$path = (Get-Item -LiteralPath $Exe).FullName
$image = [IO.File]::ReadAllBytes($path)
$pe = [BitConverter]::ToInt32($image, 0x3c)
if ([BitConverter]::ToUInt16($image, $pe + 0x5c) -ne 2) {
    throw 'Expected a Windows GUI executable. Build with build.ps1.'
}
$start = [Diagnostics.ProcessStartInfo]::new($path)
$start.UseShellExecute = $false
$start.CreateNoWindow = $true
$checkPassed = $false
$app = [Diagnostics.Process]::Start($start)
try {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        if ($app.HasExited) { throw "RoutePane exited before showing its window (code $($app.ExitCode))." }
        $app.Refresh()
        $handle = $app.MainWindowHandle
        if ((Test-RoutePaneWindow $app $handle) -and $app.MainWindowTitle -match 'RoutePane') { break }
        if ($timer.Elapsed.TotalSeconds -ge 20) { throw 'No visible RoutePane main window with the expected title.' }
        Start-Sleep -Milliseconds 200
    } while ($true)
    Write-Host "Visible window for PID $($app.Id) [$($app.MainWindowTitle)]"

    # Use only controls in this process. No global keystrokes or clipboard access.
    $rendered = $false
    $connected = $false
    $disconnected = $false
    $detail = 'WebView2 did not expose both the page and connection status to UI Automation.'
    try {
        Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
        $timer.Restart()
        do {
            if (-not (Test-RoutePaneWindow $app $handle)) { break }
            $root = [Windows.Automation.AutomationElement]::FromHandle($handle)
            $rendered = (Find-RoutePaneText $root '我的上网路径') -or (Find-RoutePaneText $root '路由表')
            $connected = $null -ne (Find-RoutePaneText $root '服务已连接')
            if ($rendered -and $connected) { break }
            $disconnected = $null -ne (Find-RoutePaneText $root '服务未连接')
            if ($disconnected) { break }
            Start-Sleep -Milliseconds 300
        } while ($timer.Elapsed.TotalSeconds -lt 10)
    } catch {
        $detail = $_.Exception.Message
    }
    if (-not (Test-RoutePaneWindow $app $handle)) { throw 'RoutePane closed unexpectedly.' }
    if ($disconnected) { throw 'RoutePane could not load the routing snapshot.' }
    if ($rendered -and $connected) {
        Write-Host 'UI Automation found the React page and confirmed the routing snapshot loaded.'
        if ($RequireContent) {
            Test-RoutePaneDraft $root
            Test-RoutePaneLookup $root
            if (Get-NetTCPConnection -State Listen | Where-Object { $_.OwningProcess -eq $app.Id }) {
                throw 'Desktop process is listening on a TCP port.'
            }
            Write-Host 'No TCP listener in the RoutePane process.'
        }
    } elseif ($RequireContent) {
        throw $detail
    } else {
        Write-Warning "Content check incomplete. $detail"
    }
    $checkPassed = $true
} finally {
    try {
        if ($app.HasExited) {
            if ($checkPassed) { throw 'RoutePane exited before its window could be closed.' }
        } else {
            $app.Refresh()
            if ((Test-RoutePaneWindow $app $app.MainWindowHandle) -and $app.CloseMainWindow() -and $app.WaitForExit(10000)) {
                if ($checkPassed -and $app.ExitCode -ne 0) { throw "RoutePane exited with code $($app.ExitCode)." }
                Write-Host 'Window closed and RoutePane exited normally.'
            } else {
                if (-not $app.HasExited) {
                    $app.Kill()
                    [void]$app.WaitForExit(5000)
                }
                if ($checkPassed) { throw 'RoutePane did not exit normally after closing its main window.' }
            }
        }
    } finally {
        $app.Dispose()
    }
}
