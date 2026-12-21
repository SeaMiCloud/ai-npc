[CmdletBinding()]
param(
    [string]$ProjectPath,
    [string]$StateDirectory = (Join-Path $env:LOCALAPPDATA 'AILever\CodexRemote'),
    [int]$WebPort = 59900,
    [switch]$LocalOnly,
    [switch]$NoBrowser,
    [switch]$Login,
    [switch]$SharedDesktop,
    [string]$AppServerConnectUrl,
    [string]$AppServerThreadId,
    [string]$LauncherDirectory = $PSScriptRoot,
    [int]$LauncherParentId,
    [ValidateSet('status', 'start')][string]$ApplicationAction
)

$ErrorActionPreference = 'Stop'
if ($LauncherParentId) {
    $parent = Get-Process -Id $LauncherParentId -ErrorAction SilentlyContinue
    if ($parent -and !$parent.WaitForExit(5000)) { throw 'AI-NPC launcher did not release its executable.' }
}

. (Join-Path $PSScriptRoot 'Launcher-Processes.ps1')

function New-AccessToken {
    $random = [Security.Cryptography.RandomNumberGenerator]::Create()
    try {
        $bytes = New-Object byte[] 32
        $random.GetBytes($bytes)
        return [BitConverter]::ToString($bytes).Replace('-', '').ToLowerInvariant()
    } finally {
        $random.Dispose()
    }
}

function ConvertTo-TomlString([string]$Value) {
    ConvertTo-Json -InputObject $Value -Compress
}

function Find-CodexCli {
    $command = Get-Command codex.exe,codex.cmd -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($command) { return $command.Source }

    # Explorer does not inherit the Codex desktop process's private PATH.
    $packages = Get-AppxPackage -Name OpenAI.Codex -ErrorAction SilentlyContinue |
        Where-Object { $_.PackageFamilyName -eq 'OpenAI.Codex_2p2nqsd0c76g0' -and $_.InstallLocation } |
        Sort-Object Version -Descending
    foreach ($package in $packages) {
        $binary = Join-Path $package.InstallLocation 'app\resources\codex.exe'
        if (Test-Path -LiteralPath $binary -PathType Leaf) { return $binary }
    }
}

function Send-AppServerMessage($Socket, $Message, $CancellationToken) {
    $encoded = [Text.Encoding]::UTF8.GetBytes((ConvertTo-Json -InputObject $Message -Depth 8 -Compress))
    $segment = [ArraySegment[byte]]::new($encoded)
    [void]$Socket.SendAsync($segment, [Net.WebSockets.WebSocketMessageType]::Text, $true, $CancellationToken).GetAwaiter().GetResult()
}

function Invoke-AppServerRead($Socket, [int]$Id, [string]$Method, [hashtable]$Params) {
    $deadline = [Threading.CancellationTokenSource]::new([TimeSpan]::FromSeconds(12))
    $buffer = [byte[]]::new(8192)
    try {
        Send-AppServerMessage $Socket @{ jsonrpc = '2.0'; id = $Id; method = $Method; params = $Params } $deadline.Token
        while ($true) {
            $frame = [IO.MemoryStream]::new()
            try {
                do {
                    $part = $Socket.ReceiveAsync([ArraySegment[byte]]::new($buffer), $deadline.Token).GetAwaiter().GetResult()
                    if ($part.MessageType -ne [Net.WebSockets.WebSocketMessageType]::Text) {
                        throw 'App Server closed the connection or sent a non-text message.'
                    }
                    $frame.Write($buffer, 0, $part.Count)
                    if ($frame.Length -gt 2MB) { throw 'App Server response exceeds the setup limit.' }
                } until ($part.EndOfMessage)
                $reply = ConvertFrom-Json -InputObject ([Text.Encoding]::UTF8.GetString($frame.ToArray()))
            } finally {
                $frame.Dispose()
            }
            if ($reply.id -eq $Id -and !$reply.method) {
                if ($reply.error) { throw "App Server $Method failed: $($reply.error.message)" }
                return $reply.result
            }
        }
    } finally {
        $deadline.Dispose()
    }
}

function Select-AppServerThread([string]$Endpoint, [string]$ThreadId, [string]$DirectoryFilter) {
    $address = [Uri]$Endpoint
    if (!$address.IsAbsoluteUri -or !$address.IsLoopback -or $address.Scheme -notin 'ws','wss' -or
        $address.UserInfo -or $address.Query -or $address.Fragment) {
        throw 'Enter a local App Server WebSocket address, such as ws://127.0.0.1:27691.'
    }
    $socket = [Net.WebSockets.ClientWebSocket]::new()
    $handshake = [Threading.CancellationTokenSource]::new([TimeSpan]::FromSeconds(5))
    try {
        try {
            [void]$socket.ConnectAsync($address, $handshake.Token).GetAwaiter().GetResult()
        } catch {
            throw "Cannot connect to the App Server at $Endpoint. Start it and keep its window open."
        }
        [void](Invoke-AppServerRead $socket 1 'initialize' @{ clientInfo = @{ name = 'ai_connect_setup'; version = '1.0' } })
        $initialized = [Threading.CancellationTokenSource]::new([TimeSpan]::FromSeconds(5))
        try {
            Send-AppServerMessage $socket @{ jsonrpc = '2.0'; method = 'initialized' } $initialized.Token
        } finally {
            $initialized.Dispose()
        }

        if (!$ThreadId) {
            $listRequest = @{ limit = 12; sortKey = 'updated_at'; modelProviders = @() }
            if ($DirectoryFilter) { $listRequest.cwd = $DirectoryFilter }
            $recent = Invoke-AppServerRead $socket 2 'thread/list' $listRequest
            $available = @($recent.data | Where-Object { $_.id -and $_.cwd })
            if ($available.Count -eq 0) {
                throw 'No sessions are listed by this App Server. Open the conversation on the connected Codex desktop and retry.'
            }
            Write-Host 'Recent Codex sessions'
            for ($index = 0; $index -lt $available.Count; $index++) {
                $entry = $available[$index]
                $label = if ($entry.name) { $entry.name } elseif ($entry.preview) { $entry.preview } else { $entry.id }
                $label = ($label -replace '[\x00-\x1f\x7f]+', ' ').Trim()
                if ($label.Length -gt 90) { $label = $label.Substring(0, 87) + '...' }
                Write-Host ('{0}. {1} [{2}]' -f ($index + 1), $label, $entry.cwd)
            }
            $choice = 0
            $answer = Read-Host 'Enter a session number'
            if (![int]::TryParse($answer, [ref]$choice) -or $choice -lt 1 -or $choice -gt $available.Count) {
                throw 'Choose a number from the session list.'
            }
            $ThreadId = $available[$choice - 1].id
        }

        $selected = Invoke-AppServerRead $socket 3 'thread/read' @{ threadId = $ThreadId; includeTurns = $false }
        if ($selected.thread.id -ne $ThreadId -or !$selected.thread.cwd) {
            throw 'The App Server did not return the selected session and its working directory.'
        }
        return $selected.thread
    } finally {
        $socket.Dispose()
        $handshake.Dispose()
    }
}
function Get-DesktopCodexProcesses {
    $currentSession = (Get-Process -Id $PID).SessionId
    Get-Process -Name ChatGPT,Codex -ErrorAction SilentlyContinue | Where-Object {
        $_.SessionId -eq $currentSession -and $_.Path -match '[\\/]OpenAI\.Codex_[^\\/]+[\\/]app[\\/](?:ChatGPT|Codex)\.exe$'
    }
}

function Wait-ForDesktopCodexExit {
    if (!@(Get-DesktopCodexProcesses).Count) { return }
    if ($ApplicationAction) { throw 'Finish your current Codex task and quit the desktop app before switching its connection.' }
    Write-Host 'Finish your work and quit Codex from its menu or system tray. AI-NPC will continue automatically. Close this window or press Ctrl+C to cancel.' -ForegroundColor Yellow
    do { Start-Sleep -Seconds 1 } while (@(Get-DesktopCodexProcesses).Count)
}

function Test-DesktopAppServerConnection([int]$Port, [int[]]$DesktopIds) {
    if (!$DesktopIds.Count) { return $false }
    foreach ($line in (& "$env:SystemRoot\System32\netstat.exe" -ano -p TCP)) {
        if ($line -match ('^\s*TCP\s+\S+\s+127\.0\.0\.1:' + $Port + '\s+ESTABLISHED\s+(\d+)\s*$')) {
            if ([int]$Matches[1] -in $DesktopIds) { return $true }
        }
    }
    return $false
}

function Test-SharedAppServer([Uri]$Address) {
    $socket = [Net.WebSockets.ClientWebSocket]::new()
    $timeout = [Threading.CancellationTokenSource]::new([TimeSpan]::FromSeconds(1))
    try {
        [void]$socket.ConnectAsync($Address, $timeout.Token).GetAwaiter().GetResult()
        [void](Invoke-AppServerRead $socket 1 'initialize' @{ clientInfo = @{ name = 'ai_connect_launcher'; version = '1.0' } })
        return $true
    } catch {
        return $false
    } finally {
        $socket.Dispose()
        $timeout.Dispose()
    }
}

function Get-SharedAddress([string]$Endpoint) {
    $address = [Uri]$Endpoint
    if (!$address.IsAbsoluteUri -or $address.Scheme -ne 'ws' -or $address.Host -ne '127.0.0.1' -or
        $address.Port -le 0 -or $address.UserInfo -or $address.Query -or $address.Fragment -or
        $address.AbsolutePath -ne '/') {
        throw 'Automatic desktop startup requires an address like ws://127.0.0.1:27691.'
    }
    return $address
}

function Find-DesktopCodexInstall {
    $installed = Get-AppxPackage -Name OpenAI.Codex -ErrorAction SilentlyContinue |
        Where-Object { $_.PackageFamilyName -eq 'OpenAI.Codex_2p2nqsd0c76g0' -and $_.InstallLocation } |
        Sort-Object Version -Descending | Select-Object -First 1
    if (!$installed) { return }
    $desktop = @('app\ChatGPT.exe', 'app\Codex.exe') | ForEach-Object { Join-Path $installed.InstallLocation $_ } |
        Where-Object { Test-Path -LiteralPath $_ -PathType Leaf } | Select-Object -First 1
    $server = Join-Path $installed.InstallLocation 'app\resources\codex.exe'
    if ($desktop -and (Test-Path -LiteralPath $server -PathType Leaf)) {
        [pscustomobject]@{ Desktop = $desktop; Server = $server }
    }
}

function Get-ApplicationStatus([Uri]$Address) {
    $binary = Find-DesktopCodexInstall
    $desktop = @(Get-DesktopCodexProcesses)
    @{
        installed = [bool]$binary
        executable = if ($binary) { $binary.Desktop } else { '' }
        desktop_running = $desktop.Count -gt 0
        desktop_connected = Test-DesktopAppServerConnection $Address.Port $desktop.Id
        connected = Test-SharedAppServer $Address
    }
}

function Start-SharedDesktop([string]$Endpoint, [string]$StatePath) {
    $address = Get-SharedAddress $Endpoint
    $binary = Find-DesktopCodexInstall
    if (!$binary) { throw 'The Windows Codex desktop app or App Server could not be found.' }
    $desktopExe = $binary.Desktop
    $serverExe = $binary.Server

    # Repeat the check just before opening Codex, in case it was reopened
    # while the launcher was cleaning up or promoting the update.
    Wait-ForDesktopCodexExit

    if (!(Test-SharedAppServer $address)) {
        $serverOut = Join-Path $StatePath 'codex-app-server.log'
        $serverErr = Join-Path $StatePath 'codex-app-server-error.log'
        $serverProcess = Start-Process -FilePath $serverExe -ArgumentList @('app-server', '--listen', $Endpoint) `
            -WorkingDirectory $StatePath -WindowStyle Hidden -PassThru `
            -RedirectStandardOutput $serverOut -RedirectStandardError $serverErr
        $ready = $false
        $deadline = (Get-Date).AddSeconds(20)
        while (!$serverProcess.HasExited -and (Get-Date) -lt $deadline) {
            if (Test-SharedAppServer $address) { $ready = $true; break }
            Start-Sleep -Milliseconds 250
        }
        if (!$ready) { throw "The shared App Server could not start at $Endpoint. See $serverErr." }
    }

    Write-Host "Opening Codex at $Endpoint"
    $previousUrl = [Environment]::GetEnvironmentVariable('CODEX_APP_SERVER_WS_URL', 'Process')
    $previousForceCli = [Environment]::GetEnvironmentVariable('CODEX_APP_SERVER_FORCE_CLI', 'Process')
    try {
        $env:CODEX_APP_SERVER_WS_URL = $Endpoint
        [Environment]::SetEnvironmentVariable('CODEX_APP_SERVER_FORCE_CLI', $null, 'Process')
        Start-Process -FilePath $desktopExe
    } finally {
        [Environment]::SetEnvironmentVariable('CODEX_APP_SERVER_WS_URL', $previousUrl, 'Process')
        [Environment]::SetEnvironmentVariable('CODEX_APP_SERVER_FORCE_CLI', $previousForceCli, 'Process')
    }
    $deadline = (Get-Date).AddSeconds(30)
    do {
        $runningDesktop = @(Get-DesktopCodexProcesses)
        if (Test-DesktopAppServerConnection $address.Port $runningDesktop.Id) { return }
        Start-Sleep -Milliseconds 350
    } while ((Get-Date) -lt $deadline)
    throw "Codex desktop did not connect to $Endpoint. Review the Codex window, then run this launcher again."
}
if ($ApplicationAction) {
    [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
    $address = Get-SharedAddress $AppServerConnectUrl
    if ($ApplicationAction -eq 'start') {
        $state = (Resolve-Path -LiteralPath $StateDirectory).Path
        $appLock = Open-RemoteStartupLock $state
        try {
            $status = Get-ApplicationStatus $address
            if (!$status.desktop_connected) { Start-SharedDesktop $AppServerConnectUrl $state }
        } finally {
            $appLock.ReleaseMutex()
            $appLock.Dispose()
        }
    }
    Get-ApplicationStatus $address | ConvertTo-Json -Compress
    exit 0
}

$attachRequested = [bool]($AppServerConnectUrl -or $AppServerThreadId)
if ($attachRequested -and (!$AppServerConnectUrl -or $Login)) {
    throw 'Provide -AppServerConnectUrl to configure a shared App Server.'
}
if ($SharedDesktop -and ($Login -or $ProjectPath -or $attachRequested)) {
    throw 'Run the shared desktop mode without manual setup arguments.'
}
if ($Login) {
    $codexCli = Find-CodexCli
    if (!$codexCli) { throw 'No Codex CLI was found.' }
    & $codexCli login
    exit $LASTEXITCODE
}

$service = Join-Path $LauncherDirectory 'ai-npc.exe'
$pendingUpdate = Join-Path $LauncherDirectory 'ai-npc.update.exe'
if (!(Test-Path -LiteralPath $service -PathType Leaf) -and !(Test-Path -LiteralPath $pendingUpdate -PathType Leaf)) {
    throw "ai-npc.exe is missing from $LauncherDirectory. See README.md for build instructions."
}

New-Item -ItemType Directory -Path $StateDirectory -Force | Out-Null
$configPort = $WebPort
if ($configPort -lt 1 -or $configPort -gt 65535) {
    throw 'WebPort must be between 1 and 65535.'
}
$state = (Resolve-Path -LiteralPath $StateDirectory).Path
$startupLock = Open-RemoteStartupLock $state
$startupLockOwned = $true
$launcherService = $null
try {
    $config = Join-Path $state 'config.toml'
    $hasConfig = Test-Path -LiteralPath $config -PathType Leaf
    $dynamicSharedSetup = $SharedDesktop -or ($AppServerConnectUrl -and !$AppServerThreadId)
    $launchDesktop = [bool]$SharedDesktop
    if ($SharedDesktop) {
        $sharedSetting = '(?m)^\s*app_server_connect_url\s*=\s*("[^"\r\n]+")\s*(?:#.*)?$'
        $dynamicSetting = '(?m)^\s*app_server_dynamic_threads\s*=\s*true\s*(?:#.*)?$'
        $AppServerConnectUrl = 'ws://127.0.0.1:27691'
        if ($hasConfig) {
            $oldConfig = [IO.File]::ReadAllText($config)
            $match = [regex]::Match($oldConfig, $sharedSetting)
            if ($match.Success) { $AppServerConnectUrl = ConvertFrom-Json -InputObject $match.Groups[1].Value }
            if (!$match.Success -or $oldConfig -notmatch $dynamicSetting) {
                $config = Join-Path $state 'shared-desktop.toml'
                $hasConfig = Test-Path -LiteralPath $config -PathType Leaf
            }
        }
        if ($hasConfig) {
            $selectedConfig = [IO.File]::ReadAllText($config)
            $match = [regex]::Match($selectedConfig, $sharedSetting)
            if (!$match.Success -or $selectedConfig -notmatch $dynamicSetting) {
                throw "Select a dynamic shared App Server configuration in $config."
            }
            $AppServerConnectUrl = ConvertFrom-Json -InputObject $match.Groups[1].Value
            $blocks = [regex]::Matches($selectedConfig, '(?ms)^\s*\[projects\.agent\.options\][^\r\n]*\r?\n(?<options>.*?)(?=^\s*\[|\z)')
            foreach ($block in $blocks) {
                $options = $block.Groups['options'].Value
                if (![regex]::IsMatch($options, $sharedSetting)) { continue }
                $launchDesktop = $options -notmatch '(?m)^\s*app_server_auto_start\s*=\s*false\s*(?:#.*)?$'
                break
            }
        }
        $attachRequested = $true
    }
    if ($hasConfig -and !$SharedDesktop -and ($ProjectPath -or $attachRequested)) {
        throw "This launcher already has a project configured. Edit $config or omit the setup arguments."
    }
    $reuseDesktop = $launchDesktop -and (Get-ApplicationStatus (Get-SharedAddress $AppServerConnectUrl)).desktop_connected
    if ($launchDesktop -and !$reuseDesktop) { Wait-ForDesktopCodexExit }
    Clear-RemoteLauncherProcesses $LauncherDirectory $state
    if (Test-Path -LiteralPath $pendingUpdate -PathType Leaf) {
        $runningService = @(Get-Process -Name ai-npc -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $service })
        if ($runningService.Count) {
            throw 'This executable is still in use by another configuration. That instance was not stopped. Close it before applying the update.'
        }
        Move-Item -LiteralPath $pendingUpdate -Destination $service -Force -ErrorAction Stop
    }
    if ($launchDesktop -and !$reuseDesktop) { Start-SharedDesktop $AppServerConnectUrl $state }
    $configUsesCli = $hasConfig -and [IO.File]::ReadAllText($config).Contains('${CODEX_REMOTE_CLI}')
    if ($configUsesCli -or (!$hasConfig -and !$attachRequested)) {
        $codexCli = Find-CodexCli
        if (!$codexCli) { throw 'No Codex CLI was found. Install Codex or update the installed Codex desktop app.' }
        $env:CODEX_REMOTE_CLI = $codexCli
    }
    if (!$hasConfig) {
        $dataDir = ConvertTo-TomlString (Join-Path $state 'data')
        if ($dynamicSharedSetup) {
            $target = ConvertTo-TomlString $AppServerConnectUrl
            $agentOptions = "app_server_connect_url = $target`napp_server_dynamic_threads = true"
        } else {
            if ($attachRequested -and !$ProjectPath) {
                $sharedThread = Select-AppServerThread $AppServerConnectUrl $AppServerThreadId $ProjectPath
                $ProjectPath = $sharedThread.cwd
            }
            if (!$ProjectPath) { $ProjectPath = (Read-Host 'Enter the project folder that Codex should open').Trim().Trim('"') }
            if (!(Test-Path -LiteralPath $ProjectPath -PathType Container)) { throw "Project folder not found: $ProjectPath" }
            $workDir = ConvertTo-TomlString (Resolve-Path -LiteralPath $ProjectPath).Path
            if ($attachRequested) {
                $target = ConvertTo-TomlString $AppServerConnectUrl
                $thread = ConvertTo-TomlString $AppServerThreadId
                $agentOptions = "app_server_connect_url = $target`napp_server_thread_id = $thread"
            } else {
                $agentOptions = 'cmd = ["${CODEX_REMOTE_CLI}"]' + "`n" + 'mode = "suggest"'
            }
            $agentOptions = "work_dir = $workDir`n$agentOptions"
        }
        $settings = @"
data_dir = $dataDir
language = "zh"

[management]
enabled = true
listen_host = "127.0.0.1"
port = $configPort
token = "$(New-AccessToken)"

[bridge]
enabled = true
listen_host = "127.0.0.1"
port = 9810
token = "$(New-AccessToken)"

[[projects]]
name = "codex"
[projects.agent]
type = "codex"
[projects.agent.options]
backend = "app_server"
$agentOptions
"@
        [IO.File]::WriteAllText($config, $settings, [Text.UTF8Encoding]::new($false))
    }
    else {
        $existingConfig = [IO.File]::ReadAllText($config)
        $managementBlock = [regex]::Match($existingConfig, '(?ms)(^\[management\]\s*$.*?)(?=^\[|\z)')
        if ($managementBlock.Success) {
            $updatedManagement = [regex]::Replace($managementBlock.Groups[1].Value, '(?m)^port\s*=\s*\d+\s*$', "port = $configPort")
            if ($updatedManagement -ne $managementBlock.Groups[1].Value) {
                $existingConfig = $existingConfig.Remove($managementBlock.Index, $managementBlock.Length).Insert($managementBlock.Index, $updatedManagement)
                [IO.File]::WriteAllText($config, $existingConfig, [Text.UTF8Encoding]::new($false))
            }
        }
    }

    # Only the built-in client runs. Keep LocalOnly enforced in the service.
    $env:AI_CONNECT_NPC_LOCAL_ONLY = if ($LocalOnly) { '1' } else { '' }
    $env:AI_CONNECT_NPC_LEGACY = ''

    $url = "http://127.0.0.1:$configPort"
    $serviceLog = Join-Path $state 'ai-npc.log'
    $serviceErrorLog = Join-Path $state 'ai-npc-error.log'
    $managementToken = [regex]::Match([IO.File]::ReadAllText($config), '(?ms)^\[management\]\s*$(?:(?!^\[).)*?^token\s*=\s*"([a-f0-9]{64})"\s*$')
    if (!$managementToken.Success) { throw "The management token in $config is missing or invalid." }
    $loginToken = $managementToken.Groups[1].Value
    $launcherService = Start-Process -FilePath $service -ArgumentList ('--config "' + $config + '"') -WorkingDirectory $state -WindowStyle Hidden -PassThru -RedirectStandardOutput $serviceLog -RedirectStandardError $serviceErrorLog
    $ready = $false
    $deadline = (Get-Date).AddSeconds(25)
    while (!(($launcherService.HasExited)) -and (Get-Date) -lt $deadline) {
        try {
            $health = Invoke-WebRequest -UseBasicParsing -Uri "$url/api/v1/status" -Headers @{ Authorization = "Bearer $loginToken" } -TimeoutSec 2
            if ($health.StatusCode -eq 200) { $ready = $true; break }
        } catch {
            Start-Sleep -Milliseconds 350
        }
    }
    if (!$ready) { throw "AI-NPC failed to start. See $serviceErrorLog and $serviceLog." }
    Write-Host "AI-NPC  $url"
    if (!$NoBrowser) {
        Write-Host "Web login token  $loginToken"
        Start-Process "$url/chat/codex"
    }
    $startupLock.ReleaseMutex()
    $startupLockOwned = $false
    $launcherService.WaitForExit()
    if ($launcherService.ExitCode -ne 0) { throw "AI-NPC exited with code $($launcherService.ExitCode). See $serviceErrorLog." }
} finally {
    try {
        if ($launcherService -and !$launcherService.HasExited) { Stop-Process -InputObject $launcherService }
    } finally {
        if ($startupLockOwned) { $startupLock.ReleaseMutex() }
        $startupLock.Dispose()
    }
}
