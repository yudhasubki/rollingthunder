$ErrorActionPreference = 'Stop'

[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Repo = if ($env:ROLLINGTHUNDER_REPO) { $env:ROLLINGTHUNDER_REPO } else { 'yudhasubki/rollingthunder' }
$RequestedVersion = $env:ROLLINGTHUNDER_VERSION
$Interactive = $env:ROLLINGTHUNDER_INTERACTIVE -eq '1'

function Write-Info {
	param([string]$Message)
	Write-Host "[rollingthunder] $Message"
}

function Resolve-LatestTag {
	param([string]$Repository)
	$apiUrl = "https://api.github.com/repos/$Repository/releases/latest"
	$headers = @{ 'User-Agent' = 'rollingthunder-installer' }
	$release = Invoke-RestMethod -Uri $apiUrl -Headers $headers -UseBasicParsing
	if (-not $release.tag_name) {
		throw "No published GitHub release found for $Repository."
	}
	return [string]$release.tag_name
}

if (-not [Environment]::Is64BitOperatingSystem) {
	throw 'Rolling Thunder requires 64-bit Windows (amd64).'
}

$Tag = if ([string]::IsNullOrWhiteSpace($RequestedVersion)) {
	Resolve-LatestTag -Repository $Repo
} else {
	if ($RequestedVersion.StartsWith('v')) { $RequestedVersion } else { "v$RequestedVersion" }
}

$Version = $Tag.TrimStart('v')
$Asset = "rollingthunder_${Version}_windows_amd64_installer.exe"
$BaseUrl = "https://github.com/$Repo/releases/download/$Tag"

$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("rollingthunder-install-" + [System.Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $TempDir -Force | Out-Null

try {
	$InstallerPath = Join-Path $TempDir $Asset
	$ChecksumsPath = Join-Path $TempDir 'SHA256SUMS'

	Write-Info "Downloading Rolling Thunder $Tag (windows/amd64)..."
	Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile $InstallerPath -UseBasicParsing
	Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS" -OutFile $ChecksumsPath -UseBasicParsing

	$ExpectedHash = $null
	foreach ($line in (Get-Content -Path $ChecksumsPath)) {
		if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
			if ($Matches[2] -eq $Asset) {
				$ExpectedHash = $Matches[1].ToLowerInvariant()
				break
			}
		}
	}

	if (-not $ExpectedHash) {
		throw "Checksum entry for $Asset was not found in SHA256SUMS."
	}

	$ActualHash = (Get-FileHash -Path $InstallerPath -Algorithm SHA256).Hash.ToLowerInvariant()
	if ($ActualHash -ne $ExpectedHash) {
		throw "SHA256 mismatch for $Asset (expected $ExpectedHash, got $ActualHash)."
	}
	Write-Info "Verified SHA256 checksum for $Asset"

	if ($Interactive) {
		Write-Info 'Launching Rolling Thunder installer...'
		$process = Start-Process -FilePath $InstallerPath -Wait -PassThru
	} else {
		Write-Info 'Installing Rolling Thunder silently (set ROLLINGTHUNDER_INTERACTIVE=1 for wizard)...'
		$process = Start-Process -FilePath $InstallerPath -ArgumentList '/S' -Wait -PassThru
	}

	if ($process.ExitCode -ne 0) {
		throw "Installer exited with code $($process.ExitCode)."
	}

	Write-Info "Done! Rolling Thunder $Tag is installed. Launch it from the Start Menu or Desktop shortcut."
} finally {
	if (Test-Path -Path $TempDir) {
		Remove-Item -Path $TempDir -Recurse -Force -ErrorAction SilentlyContinue
	}
}
