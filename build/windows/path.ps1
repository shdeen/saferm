<#
.SYNOPSIS
Updates the SafeRM installation directory in the current user's PATH in the registry.
.PARAMETER Action
Add places the directory at the end of PATH once. Remove drops all matching directories.
.PARAMETER InstallDirectory
The directory to match, ignoring case and trailing backslashes.
#>
param(
    [Parameter(Mandatory = $true)][ValidateSet('Add', 'Remove')][string]$Action,
    [Parameter(Mandatory = $true)][string]$InstallDirectory
)
$ErrorActionPreference = 'Stop'
$environmentKey = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
try {
    # Retain unexpanded variables and avoid NSIS's fixed string length limit.
    $userPath = [string]$environmentKey.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
    $pathDirectories = @($userPath.Split(';') | Where-Object { $_ -and $_.TrimEnd('\') -ine $InstallDirectory.TrimEnd('\') })
    if ($Action -eq 'Add') { $pathDirectories += $InstallDirectory }
    $environmentKey.SetValue('Path', ($pathDirectories -join ';'), [Microsoft.Win32.RegistryValueKind]::ExpandString)
} finally {
    $environmentKey.Dispose()
}
