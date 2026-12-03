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
# delete retries through that window (bounded: 15 attempts, 2s apart -
# the same drain-sized window install.ps1's copy uses).
if (Test-Path -LiteralPath $target -PathType Leaf) {
    $removed = $false
    $removeErr = $null
    for ($attempt = 1; $attempt -le 15; $attempt++) {
        try {
            Remove-Item -LiteralPath $target -Force
            $removed = $true
            break
        } catch {
            $removeErr = $_.Exception.Message
            if ($attempt -lt 15) { Start-Sleep -Seconds 2 }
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
# install.ps1 wrote) and only when the entry is actually present: the .NET
# User-scope API rewrites the whole value, so an absent entry must not
# cost a rewrite.
if ($dirRemoved) {
    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $stripped = $false
    if ($userPath) {
        $kept = @()
        foreach ($entry in $userPath.Split(';')) {
            if ($entry.Trim().TrimEnd('\') -ieq $binDir.TrimEnd('\')) {
                $stripped = $true
                continue
            }
            $kept += $entry
        }
        if ($stripped) {
            [Environment]::SetEnvironmentVariable('Path', ($kept -join ';'), 'User')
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
