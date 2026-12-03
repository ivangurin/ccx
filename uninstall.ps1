# Removes the ccx binaries installed by install.ps1 from $HOME\bin:
# ccx.exe and the ccx.exe.old that `ccx update` renames aside before
# swapping in a new image. Everything else is deliberately left in place -
# only the binaries go away, the same scope as uninstall.sh (the macOS
# twin). The data note at the end of the run names what stays behind.
#
# Direct:     powershell -ExecutionPolicy Bypass -File uninstall.ps1
# One-liner:  powershell -c "irm https://raw.githubusercontent.com/ivangurin/ccx/main/uninstall.ps1 | iex"

$ErrorActionPreference = 'Stop'

$binDir = Join-Path $HOME 'bin'
$target = Join-Path $binDir 'ccx.exe'
$aside = "$target.old"

if (-not (Test-Path -LiteralPath $target -PathType Leaf) -and
    -not (Test-Path -LiteralPath $aside -PathType Leaf)) {
    Write-Host "ccx is not installed at $target"
    return
}

# Stop the daemon before deleting its binary: a running image stays locked
# (windows cannot delete a running executable), and an orphaned daemon
# would keep serving with no way to manage it. Best effort only - a stopped
# or non-default-port daemon (CCX_PORT) must not block the removal. stderr
# of a native command under $ErrorActionPreference Stop would turn the
# probe itself into a terminating error - hence the temporary Continue.
if (Test-Path -LiteralPath $target -PathType Leaf) {
    $eap = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try { & $target stop 2>$null | Out-Null } catch { }
    finally { $ErrorActionPreference = $eap }
}

# `ccx stop` returns at listener-close; the daemon process may still
# drain in-flight SSE for up to ~30s while holding the image lock - the
# delete retries through that window (bounded: 17 attempts, 2s apart -
# the same drain-sized window install.ps1's copy uses: 16 attempts would
# land the last try at t=30s, exactly the drain boundary).
if (Test-Path -LiteralPath $target -PathType Leaf) {
    $removed = $false
    $removeErr = $null
    for ($attempt = 1; $attempt -le 17; $attempt++) {
        try {
            Remove-Item -LiteralPath $target -Force
            $removed = $true
            break
        } catch {
            $removeErr = $_.Exception.Message
            if ($attempt -lt 17) { Start-Sleep -Seconds 2 }
        }
    }
    if (-not $removed) {
        throw "uninstall.ps1: could not remove $target (a daemon still holding the image? run 'ccx stop' and retry): $removeErr"
    }
    Write-Host "Removed $target"
}

# ccx.exe.old is the rename-aside target of `ccx update`, which removes it
# best effort itself - a leftover only means an interrupted update. Remove
# it, but never let a locked leftover fail the whole uninstall.
if (Test-Path -LiteralPath $aside -PathType Leaf) {
    try {
        Remove-Item -LiteralPath $aside -Force
        Write-Host "Removed $aside"
    } catch {
        Write-Host "note: could not remove $aside ($($_.Exception.Message)) - delete it by hand later"
    }
}

# $HOME\bin goes away only when this uninstall emptied it: other tools may
# keep their binaries there, and their PATH entry must survive.
$dirRemoved = $false
if ((Test-Path -LiteralPath $binDir -PathType Container) -and
    -not (Get-ChildItem -LiteralPath $binDir -Force)) {
    try {
        Remove-Item -LiteralPath $binDir -Force
        $dirRemoved = $true
        Write-Host "Removed $binDir"
    } catch {
        Write-Host "note: could not remove $binDir ($($_.Exception.Message)) - it is empty; delete it by hand"
    }
} elseif (Test-Path -LiteralPath $binDir -PathType Container) {
    Write-Host "note: $binDir still holds other files - the directory and its PATH entry were kept"
}

# The PATH strip rides the dir removal (USER scope only - the scope
# install.ps1 wrote) and only when the entry is actually present - an
# absent entry must not cost a rewrite. The same raw-registry mechanics
# as install.ps1: the value is read RAW (DoNotExpandEnvironmentNames)
# and written back with its kind preserved, because the .NET User-scope
# API rewrites the EXPANDED text and would flatten %VAR% references
# other tools keep in the Path. An entry counts as the binDir entry
# when its RAW or its EXPANDED form matches (an expandable
# %USERPROFILE%\bin entry resolves to binDir); only an expandable
# value's entries expand for readers, so the per-entry expansion runs
# solely under that kind - the same semantics the .NET read applies.
if ($dirRemoved) {
    $rawPath = $null
    $pathKind = [Microsoft.Win32.RegistryValueKind]::String
    try {
        $roKey = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $false)
        if ($null -ne $roKey) {
            $rawPath = $roKey.GetValue('Path', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
            if ($null -ne $rawPath) {
                $pathKind = $roKey.GetValueKind('Path')
            }
            $roKey.Close()
        }
    } catch {
        throw "uninstall.ps1: could not read the user PATH: $($_.Exception.Message)"
    }
    $expandedPath = $null
    try { $expandedPath = [Environment]::GetEnvironmentVariable('Path', 'User') } catch { }
    $onPath = $false
    foreach ($entry in "$rawPath;$expandedPath".Split(';')) {
        if ($entry.Trim().TrimEnd('\') -ieq $binDir.TrimEnd('\')) {
            $onPath = $true
            break
        }
    }
    if ($onPath -and $rawPath) {
        $kept = @()
        $stripped = $false
        foreach ($entry in $rawPath.Split(';')) {
            $isBinDir = $entry.Trim().TrimEnd('\') -ieq $binDir.TrimEnd('\')
            if (-not $isBinDir -and $pathKind -eq [Microsoft.Win32.RegistryValueKind]::ExpandString) {
                $isBinDir = [Environment]::ExpandEnvironmentVariables($entry).Trim().TrimEnd('\') -ieq $binDir.TrimEnd('\')
            }
            if ($isBinDir) {
                $stripped = $true
                continue
            }
            $kept += $entry
        }
        if ($stripped) {
            $newPath = ($kept -join ';')
            $writeKind = [Microsoft.Win32.RegistryValueKind]::String
            if ($pathKind -eq [Microsoft.Win32.RegistryValueKind]::ExpandString -or "$rawPath" -like '*%*') {
                $writeKind = [Microsoft.Win32.RegistryValueKind]::ExpandString
            }
            try {
                $envKey = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
                if ($null -eq $envKey) {
                    $envKey = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
                }
                if ($null -eq $envKey) {
                    throw 'the HKCU Environment key is not writable'
                }
                try {
                    if ($newPath) {
                        # one SetValue writes the whole value - a failure
                        # leaves the old Path in place, never half-written
                        $envKey.SetValue('Path', $newPath, $writeKind)
                    } else {
                        # stripping the last entry empties the value -
                        # delete it, the .NET API's own empty-string
                        # semantics on its writes
                        $envKey.DeleteValue('Path', $false)
                    }
                } finally {
                    $envKey.Close()
                }
            } catch {
                throw "uninstall.ps1: could not update the user PATH: $($_.Exception.Message)"
            }
            # the raw registry write skips the .NET API's settings-change
            # broadcast - send WM_SETTINGCHANGE by hand, best effort
            # (HWND_BROADCAST, lParam 'Environment', SMTO_ABORTIFHUNG, 5s)
            try {
                if (-not ('ccxUninstall.NativeMethods' -as [type])) {
                    Add-Type -Namespace ccxUninstall -Name NativeMethods -MemberDefinition @'
[DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Unicode, EntryPoint = "SendMessageTimeoutW")]
public static extern IntPtr SendMessageTimeout(IntPtr hWnd, uint Msg, UIntPtr wParam, string lParam, uint fuFlags, uint uTimeout, out UIntPtr lpdwResult);
'@
                }
                $broadcastResult = [UIntPtr]::Zero
                [ccxUninstall.NativeMethods]::SendMessageTimeout([IntPtr]0xFFFF, 0x1A, [UIntPtr]::Zero, 'Environment', 2, 5000, [ref]$broadcastResult) | Out-Null
            } catch { }
            Write-Host "Removed $binDir from the user PATH"
        }
    }
}

Write-Host ""
Write-Host "Data note:"
Write-Host "  - If ccx currently manages your Claude Code settings.json, its env block"
Write-Host "    still points at ccx. Run 'ccx restore' to undo that first: the binary is"
Write-Host "    gone with this uninstall, so re-install (install.ps1), run 'ccx restore',"
Write-Host "    then uninstall again."
Write-Host "  - %USERPROFILE%\.ccx (providers, credentials, state, logs) is kept and must"
Write-Host "    be deleted manually."
