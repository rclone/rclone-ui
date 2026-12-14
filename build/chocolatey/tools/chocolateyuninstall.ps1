$ErrorActionPreference = 'Stop'

$key = Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\org.rclone.ui' -ErrorAction SilentlyContinue
if (-not $key) {
  Write-Warning 'Rclone UI is not installed for all users, so there is nothing to uninstall.'
  return
}
Uninstall-ChocolateyPackage -PackageName $env:ChocolateyPackageName -FileType exe -SilentArgs '/S' -File $key.UninstallString.Trim('"')
