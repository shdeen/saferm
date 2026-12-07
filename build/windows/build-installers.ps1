<#
.SYNOPSIS
Builds SafeRM's signed Windows installers for AMD64 and ARM64 from signed executables.
.DESCRIPTION
The script first compiles each installer to inventory, from the compiler's verbose output, the files that setup and the
uninstaller embed. It signs a staged copy of each NSIS plug-in among them that lacks a trusted signature. It then
compiles each installer again with those copies, and the compiler signs the uninstaller through sign.ps1 before it
embeds the uninstaller. The installers go to the output folder. The record folder receives the compiler output, the
staged plug-ins in its plugins folder, and, for each architecture, a JSON record of the inventory, the uninstaller's
SHA-256, and the SHA-256 of each signed staged plug-in, both as sign.ps1 recorded them after signing. sign.ps1 takes
its settings from the environment, apart from SIGNING_RECORD, which this script sets.
.PARAMETER Version
The release version, MAJOR.MINOR.PATCH.
.PARAMETER ExecutablesRoot
The folder that holds an amd64 and an arm64 folder, each with signed saferm-app.exe, saferm-notify.exe, and saferm.exe.
.PARAMETER OutputFolder
A new folder for the installers.
.PARAMETER RecordFolder
A new folder for the records.
#>
param(
    [Parameter(Mandatory = $true)][string]$Version,
    [Parameter(Mandatory = $true)][string]$ExecutablesRoot,
    [Parameter(Mandatory = $true)][string]$OutputFolder,
    [Parameter(Mandatory = $true)][string]$RecordFolder
)
$ErrorActionPreference = 'Stop'
$installerScript = Join-Path $PSScriptRoot 'installer.nsi'
$signingScript = Join-Path $PSScriptRoot 'sign.ps1'
$architectures = @('amd64', 'arm64')
# The compiler runs the uninstaller signing command in the installer script's folder, so the record paths that the
# command receives must be absolute.
$OutputFolder = (New-Item -ItemType Directory -Path $OutputFolder).FullName
$RecordFolder = (New-Item -ItemType Directory -Path $RecordFolder).FullName
$pluginFolder = (New-Item -ItemType Directory -Path (Join-Path $RecordFolder 'plugins')).FullName
$pluginRecord = Join-Path $RecordFolder 'plugins.txt'

# Return, from the supplied compiler output, the files that setup embeds, the files that the uninstaller embeds, the name
# of the uninstaller among setup's files, and the folder from which the compiler took its default plug-ins. The path of
# an embedded plug-in starts with $PLUGINSDIR\.
function Read-Inventory([string]$logPath) {
    $inventory = [ordered]@{ SetupFiles = @(); UninstallerFiles = @(); UninstallerName = $null; DefaultPluginFolder = $null }
    $isUninstallerCode = $false
    foreach ($line in Get-Content -LiteralPath $logPath) {
        if ($line -match '^Processing default plugins: "(.+)\\\*\.dll"$') {
            $inventory.DefaultPluginFolder = $Matches[1]
        } elseif ($line -match '^(Section|Function): "([^"]*)"') {
            # The uninstaller's code is the section named Uninstall and every section or function whose name starts
            # with un.
            $isUninstallerCode = $Matches[2] -eq 'Uninstall' -or $Matches[2] -like 'un.*'
        } elseif ($line -match '^File: "([^"]+)"(->"\$PLUGINSDIR\\([^"]+)")?') {
            $embeddedPath = if ($Matches[3]) { '$PLUGINSDIR\' + $Matches[3] } else { $Matches[1] }
            if ($isUninstallerCode) { $inventory.UninstallerFiles += $embeddedPath } else { $inventory.SetupFiles += $embeddedPath }
        } elseif ($line -match '^WriteUninstaller: "\$INSTDIR\\([^"]+)"') {
            $inventory.UninstallerName = $Matches[1]
            $inventory.SetupFiles += $Matches[1]
        }
    }
    [pscustomobject]$inventory
}

# Compile the installer from the executables in the supplied build directory for the supplied architecture, with the
# supplied extra defines and the compiler's verbose output saved in the supplied log file, and return the inventory.
function Invoke-Compiler([string]$buildDirectory, [string]$architecture, [string[]]$extraDefines, [string]$logPath) {
    $compilerArguments = @('-V4', "/DBUILD_DIR=$buildDirectory", "/DTARGET_ARCH=$architecture", "/DPRODUCT_VERSION=$Version") + $extraDefines + @($installerScript)
    & makensis @compilerArguments *> $logPath
    if ($LASTEXITCODE -ne 0) {
        Get-Content -LiteralPath $logPath | Select-Object -Last 40 | Write-Host
        throw "makensis failed for $architecture with $LASTEXITCODE"
    }
    Read-Inventory $logPath
}

# Return the SHA-256 digests in the supplied signing record of sign.ps1, by the file name of each signed file.
function Read-SigningRecord([string]$recordPath) {
    $digests = [ordered]@{}
    if (Test-Path -LiteralPath $recordPath) {
        foreach ($recordLine in Get-Content -LiteralPath $recordPath) {
            $digest, $signedPath = $recordLine -split ' ', 2
            $digests[(Split-Path -Leaf $signedPath)] = $digest
        }
    }
    $digests
}

$buildDirectories = @{}
$pluginNames = @()
$defaultPluginFolder = $null
foreach ($architecture in $architectures) {
    $buildDirectories[$architecture] = (Resolve-Path -LiteralPath (Join-Path $ExecutablesRoot $architecture)).Path
    $inventory = Invoke-Compiler $buildDirectories[$architecture] $architecture @() (Join-Path $RecordFolder "$architecture-inventory-compiler.log")
    $defaultPluginFolder = $inventory.DefaultPluginFolder
    foreach ($embeddedPath in $inventory.SetupFiles + $inventory.UninstallerFiles) {
        $pluginName = $embeddedPath -replace '^\$PLUGINSDIR\\', ''
        if ($pluginName -ne $embeddedPath -and $pluginNames -notcontains $pluginName) { $pluginNames += $pluginName }
    }
}

$env:SIGNING_RECORD = $pluginRecord
foreach ($pluginName in $pluginNames) {
    $pluginSource = Join-Path $defaultPluginFolder $pluginName
    $signature = Get-AuthenticodeSignature -LiteralPath $pluginSource
    if ($signature.Status -eq 'Valid') {
        Write-Host "Keeping the trusted signature of $pluginName, by $($signature.SignerCertificate.Subject)"
        continue
    }
    $stagedPlugin = Join-Path $pluginFolder $pluginName
    Copy-Item -LiteralPath $pluginSource -Destination $stagedPlugin
    & $signingScript $stagedPlugin
    Write-Host "Signed a staged copy of $pluginName"
}
$signedPlugins = Read-SigningRecord $pluginRecord

foreach ($architecture in $architectures) {
    $uninstallerRecord = Join-Path $RecordFolder "$architecture-uninstaller.txt"
    $env:SIGNING_RECORD = $uninstallerRecord
    # The compiler runs the uninstaller signing command through cmd.exe, which keeps the quotation marks of a command that
    # does not start with one, so a script path that contains a space stays whole.
    $signingDefines = @("/DSIGNED_PLUGIN_DIR=$pluginFolder", "/DUNINSTALLER_SIGNING_COMMAND=pwsh -NoProfile -NonInteractive -File `"$signingScript`"")
    $inventory = Invoke-Compiler $buildDirectories[$architecture] $architecture $signingDefines (Join-Path $RecordFolder "$architecture-compiler.log")
    $uninstallerDigests = @((Read-SigningRecord $uninstallerRecord).Values)
    if ($uninstallerDigests.Count -ne 1) { throw "The compiler signed $($uninstallerDigests.Count) uninstallers for $architecture instead of one" }
    [ordered]@{
        SetupFiles = $inventory.SetupFiles
        UninstallerFiles = $inventory.UninstallerFiles
        UninstallerName = $inventory.UninstallerName
        UninstallerDigest = $uninstallerDigests[0]
        SignedPlugins = $signedPlugins
    } | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $RecordFolder "$architecture-record.json")
    Copy-Item -LiteralPath (Join-Path $buildDirectories[$architecture] "saferm-app-windows-$architecture-setup.exe") -Destination $OutputFolder
    $uninstallerContents = if ($inventory.UninstallerFiles) { $inventory.UninstallerFiles -join ', ' } else { 'no files' }
    Write-Host "Built the $architecture installer, which embeds $($inventory.SetupFiles -join ', '), with an uninstaller that embeds $uninstallerContents"
}
