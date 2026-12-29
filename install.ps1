# Installs invo, the involayer.com command line tool, on Windows.
#   irm https://involayer.com/install.ps1 | iex
# Options: $env:INVO_VERSION = 'v1.0.0' (default: latest), $env:INVO_INSTALL_DIR
# Source: https://github.com/orhib/involayer-cli
& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

  $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
  $file = "invo-windows-$arch.exe"
  $repo = 'https://github.com/orhib/involayer-cli/releases'
  $url = if ($env:INVO_VERSION) { "$repo/download/$env:INVO_VERSION" } else { "$repo/latest/download" }
  $dir = if ($env:INVO_INSTALL_DIR) { $env:INVO_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\invo' }

  $tmp = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
  New-Item -ItemType Directory -Path $tmp | Out-Null
  try {
    Invoke-WebRequest "$url/$file" -OutFile "$tmp\$file" -UseBasicParsing
    Invoke-WebRequest "$url/checksums.txt" -OutFile "$tmp\checksums.txt" -UseBasicParsing
    $line = Get-Content "$tmp\checksums.txt" | Where-Object { ($_ -split '\s+')[1] -eq $file }
    $have = (Get-FileHash "$tmp\$file" -Algorithm SHA256).Hash
    if (-not $line -or ($line -split '\s+')[0] -ne $have) { throw 'The download is damaged (wrong checksum). Nothing was installed.' }
    New-Item -ItemType Directory -Path $dir -Force | Out-Null
    Move-Item "$tmp\$file" "$dir\invo.exe" -Force
  } finally {
    Remove-Item $tmp -Recurse -Force
  }

  Write-Host "Installed $(& "$dir\invo.exe" version) in $dir"
  $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  if (($userPath -split ';') -notcontains $dir) {
    [Environment]::SetEnvironmentVariable('Path', (@($userPath, $dir) | Where-Object { $_ }) -join ';', 'User')
  }
  if (($env:Path -split ';') -notcontains $dir) { $env:Path += ";$dir" }
  Write-Host 'Try it: invo validate invoice.xml'
}
