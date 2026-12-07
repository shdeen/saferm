<#
.SYNOPSIS
Removes the Microsoft Edge WebView2 Runtime from a disposable Windows machine, for all users or for the user who runs the script.
.DESCRIPTION
Run it only on a machine you can discard, and close every program that uses the runtime first, because Windows can't delete files that a running program holds open. Microsoft's uninstaller runs first. Windows 11 refuses it for the runtime installed for all users, so the script then deletes the runtime's program folder and registrations.
.PARAMETER Scope
Machine removes the runtime installed for all users; run the script as SYSTEM for it. User removes the runtime installed for the user who runs the script.
#>
param(
    [Parameter(Mandatory = $true)][ValidateSet('Machine', 'User')][string]$Scope
)
$ErrorActionPreference = 'Stop'
$runtimeClientId = '{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}'
if ($Scope -eq 'Machine') {
    # The registration for all users is in the 32-bit registry view.
    $microsoftKey = 'HKLM:\SOFTWARE\WOW6432Node\Microsoft'
    $runtimeFolder = Join-Path ${env:ProgramFiles(x86)} 'Microsoft\EdgeWebView'
    $uninstallScope = '--system-level'
} else {
    $microsoftKey = 'HKCU:\Software\Microsoft'
    $runtimeFolder = Join-Path $env:LOCALAPPDATA 'Microsoft\EdgeWebView'
    $uninstallScope = '--user-level'
}
$applicationFolder = Join-Path $runtimeFolder 'Application'
if (Test-Path -LiteralPath $applicationFolder) {
    $uninstaller = Get-ChildItem -Path (Join-Path $applicationFolder '*\Installer\setup.exe') | Select-Object -First 1
    if ($uninstaller) {
        $uninstallation = Start-Process -FilePath $uninstaller.FullName -ArgumentList '--uninstall', '--msedgewebview', $uninstallScope, '--force-uninstall' -Wait -PassThru
        Write-Output "Microsoft's uninstaller exited with $($uninstallation.ExitCode)."
    }
}
if (Test-Path -LiteralPath $runtimeFolder) {
    Remove-Item -LiteralPath $runtimeFolder -Recurse -Force
    Write-Output "Deleted $runtimeFolder"
}
$registrationKeys = @(
    "$microsoftKey\EdgeUpdate\Clients\$runtimeClientId",
    "$microsoftKey\EdgeUpdate\ClientState\$runtimeClientId",
    "$microsoftKey\EdgeUpdate\ClientStateMedium\$runtimeClientId",
    "$microsoftKey\Windows\CurrentVersion\Uninstall\Microsoft EdgeWebView"
)
foreach ($registrationKey in $registrationKeys) {
    if (Test-Path -LiteralPath $registrationKey) {
        Remove-Item -LiteralPath $registrationKey -Recurse
        Write-Output "Deleted $registrationKey"
    }
}
