function Open-RemoteStartupLock([string]$StatePath) {
    # Separate state directories may intentionally run independent instances.
    $sha = [Security.Cryptography.SHA256]::Create()
    try {
        $pathBytes = [Text.Encoding]::UTF8.GetBytes($StatePath.ToUpperInvariant())
        $key = [BitConverter]::ToString($sha.ComputeHash($pathBytes)).Replace('-', '')
    } finally {
        $sha.Dispose()
    }
    $lock = [Threading.Mutex]::new($false, "Local\AIConnect-CodexRemote-$key")
    try {
        $owned = $lock.WaitOne(0)
    } catch [Threading.AbandonedMutexException] {
        $owned = $true
    } catch {
        $lock.Dispose()
        throw
    }
    if (!$owned) {
        $lock.Dispose()
        throw 'Another Codex Remote launcher is already preparing to start. Use that window.'
    }
    return $lock
}

function Test-RemoteLauncherConfigArgument([string]$CommandLine, [string]$Option, [string]$ConfigPath) {
    if (!$CommandLine -or !$ConfigPath) { return $false }
    $flag = [regex]::Escape($Option)
    $path = [regex]::Escape($ConfigPath)
    $value = '"' + $path + '"'
    if ($ConfigPath -notmatch '\s') { $value = '(?:' + $value + '|' + $path + ')' }
    # Match the complete launcher argument list, not substrings in arguments
    # or another configuration directory with a similar name.
    return $CommandLine -match ('^\s*(?:"[^"]+"|\S+)\s+' + $flag + '(?:\s+|=)' + $value + '\s*$')
}

function Get-RemoteCleanupPlan(
    [object[]]$Processes,
    [int]$SessionId,
    [string[]]$ServicePath,
    [string[]]$ServiceConfigs,
    [string]$BundledNpcPath,
    [string[]]$LegacyNpcPaths,
    [string]$LegacyNpcConfig
) {
    $localProcesses = @($Processes | Where-Object { $_.SessionId -eq $SessionId -and $_.ExecutablePath -and $_.CreationDate })
    $services = @{}
    foreach ($record in $localProcesses) {
        if ($record.ExecutablePath -inotin $ServicePath) { continue }
        foreach ($serviceConfig in $ServiceConfigs) {
            if (Test-RemoteLauncherConfigArgument $record.CommandLine '--config' $serviceConfig) {
                $services[[int]$record.ProcessId] = $record
                [pscustomobject]@{ Kind = 'AI-NPC'; Id = [int]$record.ProcessId; Path = $record.ExecutablePath; Start = $record.CreationDate }
                break
            }
        }
    }

    foreach ($record in $localProcesses) {
        if ($record.Name -ine 'npc.exe') { continue }
        $parent = $services[[int]$record.ParentProcessId]
        $managed = $record.ExecutablePath -ieq $BundledNpcPath -and $parent -and $record.CreationDate -ge $parent.CreationDate
        $legacy = $record.ExecutablePath -iin $LegacyNpcPaths -and (Test-RemoteLauncherConfigArgument $record.CommandLine '-config' $LegacyNpcConfig)
        if ($managed -or $legacy) {
            [pscustomobject]@{ Kind = 'NPC'; Id = [int]$record.ProcessId; Path = $record.ExecutablePath; Start = $record.CreationDate }
        }
    }
}

function Stop-RemoteLauncherProcess($Target, [int]$SessionId) {
    $process = Get-Process -Id $Target.Id -ErrorAction SilentlyContinue
    if (!$process) { return }
    try {
        # Open a process handle before verification so a reused PID cannot
        # redirect the subsequent stop to a newly created process.
        [void]$process.Handle
        if ($process.HasExited) { return }
        $started = ([datetime]$Target.Start).ToUniversalTime()
        if ($process.SessionId -ne $SessionId -or $process.Path -ine $Target.Path -or
            [Math]::Abs(($process.StartTime.ToUniversalTime() - $started).Ticks) -gt [TimeSpan]::TicksPerMillisecond) {
            return
        }
        Write-Host "Stopping previous $($Target.Kind) (PID $($Target.Id))."
        $process.Kill()
        if (!$process.WaitForExit(5000)) { throw 'Timed out waiting for exit.' }
    } catch {
        if (!$process.HasExited) { throw "Could not stop previous $($Target.Kind) (PID $($Target.Id)). Close it and retry." }
    } finally {
        $process.Dispose()
    }
}

function Clear-RemoteLauncherProcesses([string]$LauncherPath, [string]$StatePath) {
    $session = (Get-Process -Id $PID).SessionId
    $records = @(Get-CimInstance Win32_Process -Filter "SessionId = $session AND (Name = 'ai-npc.exe' OR Name = 'ai-npc.exe' OR Name = 'npc.exe')")
    $bundledNpc = Join-Path $LauncherPath 'npc.exe'
    $legacyNpcPaths = @($bundledNpc)
    if (!(Test-Path -LiteralPath $bundledNpc -PathType Leaf)) {
        $legacyNpc = Get-Command npc.exe -ErrorAction SilentlyContinue
        if ($legacyNpc -and $legacyNpc.Source) { $legacyNpcPaths += $legacyNpc.Source }
    }
    $plan = @(Get-RemoteCleanupPlan -Processes $records -SessionId $session `
        -ServicePath @((Join-Path $LauncherPath 'ai-npc.exe'), (Join-Path $LauncherPath 'ai-npc.exe')) `
        -ServiceConfigs @((Join-Path $StatePath 'config.toml'), (Join-Path $StatePath 'shared-desktop.toml')) `
        -BundledNpcPath $bundledNpc -LegacyNpcPaths $legacyNpcPaths -LegacyNpcConfig (Join-Path $StatePath 'npc.conf'))
    # Stop the owning service first, so its managed NPC cannot be restarted.
    foreach ($target in $plan) { Stop-RemoteLauncherProcess $target $session }
}
