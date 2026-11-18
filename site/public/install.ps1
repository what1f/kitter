$ErrorActionPreference = 'Stop'

$Repo = 'what1f/kitter'
$InstallDir = if ($env:KITTER_INSTALL_DIR) { $env:KITTER_INSTALL_DIR } else { Join-Path $env:USERPROFILE '.local\bin' }

if (-not [Environment]::Is64BitOperatingSystem -or $env:PROCESSOR_ARCHITECTURE -ne 'AMD64') {
  throw "Unsupported Windows architecture '$env:PROCESSOR_ARCHITECTURE'. Download from https://github.com/$Repo/releases/latest"
}

$Tag = $env:KITTER_VERSION
if ([string]::IsNullOrWhiteSpace($Tag)) {
  $Response = Invoke-WebRequest -Uri "https://github.com/$Repo/releases/latest" -MaximumRedirection 0 -ErrorAction SilentlyContinue
  $Location = $Response.Headers['Location']
  if ($Location) {
    $Tag = ($Location -split '/')[-1]
  } else {
    $Release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest"
    $Tag = $Release.tag_name
  }
}

$Tag = $Tag.Trim()
if ($Tag.StartsWith('v')) {
  $Version = $Tag.Substring(1)
} else {
  $Version = $Tag
  $Tag = "v$Tag"
}

if ([string]::IsNullOrWhiteSpace($Version)) {
  throw 'Failed to resolve the latest Kitter release version.'
}

$Asset = "Kitter-$Version-cli-windows-x86_64.zip"
$Url = "https://github.com/$Repo/releases/download/$Tag/$Asset"

$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("kitter-install-" + [System.Guid]::NewGuid())
New-Item -ItemType Directory -Force -Path $TmpDir | Out-Null

try {
  Write-Host "Installing Kitter CLI $Tag (windows-x86_64)..."
  $ArchivePath = Join-Path $TmpDir $Asset
  Invoke-WebRequest -Uri $Url -OutFile $ArchivePath

  $ExtractDir = Join-Path $TmpDir 'extract'
  Expand-Archive -Path $ArchivePath -DestinationPath $ExtractDir -Force

  New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
  $TargetExe = Join-Path $InstallDir 'kitter.exe'
  Copy-Item (Join-Path $ExtractDir 'kitter.exe') $TargetExe -Force

  Write-Host "Installed: $TargetExe"
  $UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  $PathEntries = if ($UserPath) { $UserPath -split ';' | Where-Object { $_ } } else { @() }
  if ($PathEntries -notcontains $InstallDir) {
    $NewPath = (@($InstallDir) + $PathEntries) -join ';'
    [Environment]::SetEnvironmentVariable('Path', $NewPath, 'User')
    $env:Path = "$InstallDir;$env:Path"
    Write-Host "Added $InstallDir to your user PATH. Open a new terminal to run 'kitter'."
  }
} finally {
  if (Test-Path $TmpDir) {
    Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
  }
}
