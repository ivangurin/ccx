# Installs a ccx release for Windows into $HOME\bin and adds the directory
# to the USER Path. The release contract is the one `ccx update` speaks:
# assets ccx-windows-<arch>-<tag>.zip (tag verbatim, "v" included) with
# ccx.exe at the zip root, plus SHA256SUMS.txt with GNU two-space lines
# "<sha256>  <filename>". install.sh is the macOS twin - same contract,
# different shell and OS; both scripts stay standalone.
#
# Direct:     powershell -ExecutionPolicy Bypass -File install.ps1 [-Tag <tag>] [-Arch amd64|arm64]
# One-liner:  powershell -c "irm https://raw.githubusercontent.com/ivangurin/ccx/main/install.ps1 | iex"
#             (the one-liner runs the defaults - latest release, this
#             machine's arch; parameters need the file form)
param(
    [string] $Tag = 'latest',
    [string] $Arch = ''
)

$ErrorActionPreference = 'Stop'
# Invoke-WebRequest's progress bar makes downloads crawl on PS 5.1
$ProgressPreference = 'SilentlyContinue'

$repo = 'ivangurin/ccx'
$binDir = Join-Path $HOME 'bin'
$target = Join-Path $binDir 'ccx.exe'
$userAgent = 'ccx-install-ps1'

if ($PSVersionTable.PSVersion.Major -lt 5) {
    throw "install.ps1: PowerShell 5.1 or newer is required (this is $($PSVersionTable.PSVersion))"
}

# PS 5.1 on older Windows does not negotiate TLS 1.2 by default and GitHub
# requires it; on PowerShell 7 the setting is inert. Best effort: a locked
# down environment fails at the download with its own clear error instead.
try {
    $protocols = [Net.ServicePointManager]::SecurityProtocol
    [Net.ServicePointManager]::SecurityProtocol = $protocols -bor [Net.SecurityProtocolType]::Tls12
} catch { }

if ([string]::IsNullOrEmpty($Arch)) {
    switch ($env:PROCESSOR_ARCHITECTURE) {
        'AMD64' { $Arch = 'amd64' }
        'ARM64' { $Arch = 'arm64' }
        default {
            throw "install.ps1: no release asset for PROCESSOR_ARCHITECTURE '$env:PROCESSOR_ARCHITECTURE' (releases are built for windows amd64 and arm64; run a 64-bit PowerShell or pass -Arch)"
        }
    }
} elseif ($Arch -ne 'amd64' -and $Arch -ne 'arm64') {
    throw "install.ps1: -Arch must be amd64 or arm64 (got '$Arch')"
}
# canonical casing for the asset name, the temp file and the messages (the
# name comparisons themselves are case-insensitive either way)
$Arch = $Arch.ToLowerInvariant()

# The asset name embeds the tag, so the tag is resolved first, through the
# GitHub API (a User-Agent header is mandatory there; unauthenticated calls
# are rate-limited to 60/h per IP - retry later if this starts failing).
$apiBase = "https://api.github.com/repos/$repo/releases"
if ($Tag -eq 'latest') {
    $releaseUrl = "$apiBase/latest"
} else {
    $releaseUrl = "$apiBase/tags/$Tag"
}
try {
    $release = Invoke-RestMethod -Uri $releaseUrl -UserAgent $userAgent -UseBasicParsing
} catch {
    throw "install.ps1: could not fetch the release from the GitHub API: $($_.Exception.Message) (rate limit? -Tag wants the full tag name, leading 'v' included)"
}
$tag = $release.tag_name
if ([string]::IsNullOrEmpty($tag)) {
    throw "install.ps1: the GitHub API answer carries no tag_name"
}

# The release payload is the asset source of truth, the same shape `ccx
# update` walks: match by exact asset name, download by the payload's
# browser_download_url.
$zipName = "ccx-windows-$Arch-$tag.zip"
$zipUrl = $null
$sumsUrl = $null
foreach ($asset in $release.assets) {
    if ($asset.name -eq $zipName) {
        $zipUrl = $asset.browser_download_url
    } elseif ($asset.name -eq 'SHA256SUMS.txt') {
        $sumsUrl = $asset.browser_download_url
    }
}
if (-not $zipUrl) {
    throw "install.ps1: release $tag carries no $zipName"
}
if (-not $sumsUrl) {
    throw "install.ps1: release $tag carries no SHA256SUMS.txt"
}

# Everything lands in a temp dir first; the finally removes it on every
# path, so a failed download or verify leaves nothing behind and nothing
# installed - $HOME\bin\ccx.exe (and the daemon) are only touched by the
# stop+copy at the very end, after every check above has passed.
$work = Join-Path ([IO.Path]::GetTempPath()) ("ccx-install-" + [IO.Path]::GetRandomFileName())
New-Item -ItemType Directory -Path $work -Force | Out-Null
try {
    $sumsPath = Join-Path $work 'SHA256SUMS.txt'
    Invoke-WebRequest -Uri $sumsUrl -OutFile $sumsPath -UserAgent $userAgent -UseBasicParsing

    $zipPath = Join-Path $work $zipName
    Write-Host "Downloading ccx $tag (windows $Arch) ..."
    Invoke-WebRequest -Uri $zipUrl -OutFile $zipPath -UserAgent $userAgent -UseBasicParsing

    # SHA256SUMS.txt is sha256sum's "<sha256>  <filename>" (two spaces).
    # Get-FileHash prints uppercase hex, sha256sum lowercase; -eq on
    # strings compares case-insensitively, so both spell the same digest.
    # A line without the two-space shape is skipped - the same safe abort
    # the Go updater's parser makes: a garbage sums file then fails on the
    # missing asset line below, never on a half-parsed one.
    $expected = $null
    foreach ($line in Get-Content -LiteralPath $sumsPath) {
        $sep = $line.IndexOf('  ')
        if ($sep -lt 0) { continue }
        $name = $line.Substring($sep + 2).TrimEnd("`r", "`n")
        if ($name -eq $zipName) {
            $expected = $line.Substring(0, $sep).Trim()
            break
        }
    }
    if (-not $expected) {
        throw "install.ps1: SHA256SUMS.txt carries no line for $zipName"
    }
    $actual = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash
    if ($actual -ne $expected) {
        throw "install.ps1: sha256 mismatch for ${zipName}: SHA256SUMS.txt says $expected, download hashes $actual"
    }

    $extractDir = Join-Path $work 'extracted'
    Expand-Archive -LiteralPath $zipPath -DestinationPath $extractDir -Force
    $extracted = Join-Path $extractDir 'ccx.exe'
    if (-not (Test-Path -LiteralPath $extracted -PathType Leaf)) {
        throw "install.ps1: $zipName carries no ccx.exe at the zip root"
    }

    if (-not (Test-Path -LiteralPath $binDir -PathType Container)) {
        New-Item -ItemType Directory -Path $binDir -Force | Out-Null
    }

    # A live daemon holds its image open (windows locks running
    # executables), so it is stopped just before the copy - HERE, after
    # every download and check above has passed, so a failed download or
    # verify leaves the daemon running on the old binary. Best effort
    # only: a stopped or non-default-port daemon (CCX_PORT) must not block
    # the install. stderr of a native command under $ErrorActionPreference
    # Stop would turn the probe itself into a terminating error - hence
    # the temporary Continue.
    $stopRan = $false
    if (Test-Path -LiteralPath $target -PathType Leaf) {
        $eap = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        try { & $target stop 2>$null | Out-Null } catch { }
        finally { $ErrorActionPreference = $eap }
        $stopRan = $true
    }

    # `ccx stop` returns at listener-close; the daemon process may still
    # drain in-flight SSE for up to ~30s while holding the image lock - the
    # copy retries through that window (bounded: 5 attempts, 2s apart).
    $copied = $false
    $copyErr = $null
    for ($attempt = 1; $attempt -le 5; $attempt++) {
        try {
            Copy-Item -LiteralPath $extracted -Destination $target -Force
            $copied = $true
            break
        } catch {
            $copyErr = $_.Exception.Message
            if ($attempt -lt 5) { Start-Sleep -Seconds 2 }
        }
    }
    if (-not $copied) {
        $msg = "install.ps1: could not place $target after 5 attempts (an AV scanner or a non-default-port daemon may hold the image): $copyErr"
        if ($stopRan) {
            $msg += " - the daemon is stopped - run: ccx use <provider> to bring it back"
        }
        throw $msg
    }
} finally {
    Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
}

# USER scope only - a per-user install must not touch the machine Path.
# The .NET User-scope API reads %VAR% entries expanded and writes them back
# literally, so the value is rewritten only when the entry is missing; an
# idempotent re-run never rewrites it at all. A failure here is AFTER the
# daemon stop, so the hint rides it too ($stopRan survives the try block
# above - try/finally is not a scope boundary in PowerShell).
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
$onPath = $false
if ($userPath) {
    foreach ($entry in $userPath.Split(';')) {
        if ($entry.Trim().TrimEnd('\') -ieq $binDir.TrimEnd('\')) {
            $onPath = $true
            break
        }
    }
}
if (-not $onPath) {
    try {
        if ($userPath) {
            [Environment]::SetEnvironmentVariable('Path', "$userPath;$binDir", 'User')
        } else {
            [Environment]::SetEnvironmentVariable('Path', $binDir, 'User')
        }
    } catch {
        $msg = "install.ps1: could not update the user PATH: $($_.Exception.Message)"
        if ($stopRan) {
            $msg += " - the daemon is stopped - run: ccx use <provider> to bring it back"
        }
        throw $msg
    }
    Write-Host "Added $binDir to the user PATH"
}

Write-Host "Installed $target ($tag)"
Write-Host "Restart your terminal, then run: ccx version"
