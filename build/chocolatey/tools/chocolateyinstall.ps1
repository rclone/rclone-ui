$ErrorActionPreference = 'Stop'

$version = '@VERSION@'
$uninstall = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall'

# Rclone UI 3 has its own uninstall entry and folder, so 4 installs next to it.
$v3 = Get-ItemProperty "$uninstall\Rclone UI" -ErrorAction SilentlyContinue
if ($v3) {
  Uninstall-ChocolateyPackage -PackageName $env:ChocolateyPackageName -FileType exe -SilentArgs '/S' -File $v3.UninstallString.Trim('"')
}

$installed = Get-ItemProperty "$uninstall\org.rclone.ui" -ErrorAction SilentlyContinue
if ($installed -and [version]($installed.DisplayVersion -replace '[-+].*') -gt [version]($version -replace '[-+].*')) {
  Write-Warning "Rclone UI $($installed.DisplayVersion) is newer than this package, so it stays as it is."
  return
}

$packageArgs = @{
  packageName    = $env:ChocolateyPackageName
  fileType       = 'exe'
  url64bit       = "https://github.com/rclone/rclone-ui/releases/download/v$version/Rclone-UI-windows-x64-setup.exe"
  checksum64     = '@SHA256_X64@'
  checksumType64 = 'sha256'
  silentArgs     = '/S /AllUsers'
  validExitCodes = @(0)
}
if ((Get-CimInstance Win32_Processor | Select-Object -First 1).Architecture -eq 12) {
  $packageArgs.url64bit = "https://github.com/rclone/rclone-ui/releases/download/v$version/Rclone-UI-windows-arm64-setup.exe"
  $packageArgs.checksum64 = '@SHA256_ARM64@'
}
# /UPDATE keeps the shortcuts as the user left them and skips WinFsp, as the app's own updates do.
if ($installed) {
  $packageArgs.silentArgs += ' /UPDATE'
}
Install-ChocolateyPackage @packageArgs
