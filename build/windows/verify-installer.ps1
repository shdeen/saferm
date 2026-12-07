<#
.SYNOPSIS
Checks a signed SafeRM installer against the record that build-installers.ps1 wrote for it and against a real installation.
.DESCRIPTION
The installer must first carry a valid signature by the supplied signer with a timestamp. The script then extracts the
installer, and the uninstaller inside it, with 7-Zip into the work folder. The extracted files must be exactly the files
of the record's inventory. The extracted uninstaller must match the uninstaller's recorded SHA-256, and each extracted
plug-in that the record lists as signed must match that plug-in's recorded SHA-256. Every Portable Executable among the
extracted files must carry a valid signature, and SafeRM's programs, the uninstaller, and the signed plug-ins must be
signed by the supplied signer with a timestamp. Only then does the script install the installer silently into the work
folder. The installed files must be exactly setup's extracted files apart from plug-ins, with the same SHA-256 each. The
script stops with a nonzero exit status at the first failed check, so it never runs an installer that fails a signature
check.
.PARAMETER Installer
The signed installer.
.PARAMETER Record
The JSON record that build-installers.ps1 wrote for the installer's architecture.
.PARAMETER Signer
The expected signer of SafeRM's signatures, as the simple name of the signing certificate.
.PARAMETER WorkFolder
A new folder for the extracted files and the installation.
#>
param(
    [Parameter(Mandatory = $true)][string]$Installer,
    [Parameter(Mandatory = $true)][string]$Record,
    [Parameter(Mandatory = $true)][string]$Signer,
    [Parameter(Mandatory = $true)][string]$WorkFolder
)
$ErrorActionPreference = 'Stop'
$installerRecord = Get-Content -LiteralPath $Record -Raw | ConvertFrom-Json
$Installer = (Resolve-Path -LiteralPath $Installer).Path
$WorkFolder = (New-Item -ItemType Directory -Path $WorkFolder).FullName
$pluginPrefix = '$PLUGINSDIR\'

# Return the SHA-256 of each file in the supplied folder, by the file's path relative to that folder.
function Get-FolderDigests([string]$folder) {
    $digests = @{}
    foreach ($folderFile in Get-ChildItem -LiteralPath $folder -File -Recurse -Force) {
        $digests[[IO.Path]::GetRelativePath($folder, $folderFile.FullName)] = (Get-FileHash -Algorithm SHA256 -LiteralPath $folderFile.FullName).Hash
    }
    $digests
}

# Extract the files embedded in the supplied NSIS executable with 7-Zip into the supplied new folder and return the
# SHA-256 of each extracted file, by its path relative to that folder. The folder is created first, because 7-Zip
# creates none for an executable that embeds no files.
function Expand-EmbeddedFiles([string]$executablePath, [string]$destination) {
    New-Item -ItemType Directory -Path $destination | Out-Null
    & 7z x -bso0 -bsp0 "-o$destination" -- $executablePath
    if ($LASTEXITCODE -ne 0) { throw "7-Zip could not extract $executablePath and exited with $LASTEXITCODE" }
    Get-FolderDigests $destination
}

# Stop unless the supplied file names are exactly the expected names, ignoring order and case.
function Assert-SameNames([string[]]$fileNames, [string[]]$expectedNames, [string]$description) {
    $foundList = (@($fileNames) | Sort-Object) -join ', '
    $expectedList = (@($expectedNames) | Sort-Object) -join ', '
    if ($foundList -ne $expectedList) { throw "$description are $foundList instead of $expectedList" }
}

# Return whether the supplied file starts with the MZ header of a Portable Executable.
function Test-PortableExecutable([string]$filePath) {
    $fileStream = [IO.File]::OpenRead($filePath)
    try { $fileStream.ReadByte() -eq 0x4D -and $fileStream.ReadByte() -eq 0x5A } finally { $fileStream.Dispose() }
}

# Stop unless the supplied file carries a valid signature, and, when the file is SafeRM's own, unless the supplied signer
# made that signature and it is timestamped.
function Assert-Signature([string]$filePath, [bool]$isSafeRM) {
    $signature = Get-AuthenticodeSignature -LiteralPath $filePath
    if ($signature.Status -ne 'Valid') { throw "The signature of $filePath is $($signature.Status): $($signature.StatusMessage)" }
    if (-not $isSafeRM) { return }
    $signerName = $signature.SignerCertificate.GetNameInfo([Security.Cryptography.X509Certificates.X509NameType]::SimpleName, $false)
    if ($signerName -ne $Signer) { throw "$filePath is signed by $signerName instead of $Signer" }
    if ($null -eq $signature.TimeStamperCertificate) { throw "The signature of $filePath has no timestamp" }
}

Assert-Signature $Installer $true
$setupDigests = Expand-EmbeddedFiles $Installer (Join-Path $WorkFolder 'setup')
Assert-SameNames $setupDigests.Keys $installerRecord.SetupFiles "The files that setup embeds"
$uninstallerDigest = $setupDigests[$installerRecord.UninstallerName]
if ($uninstallerDigest -ne $installerRecord.UninstallerDigest) {
    throw "The embedded uninstaller has the SHA-256 $uninstallerDigest instead of the signed $($installerRecord.UninstallerDigest)"
}
$uninstallerDigests = Expand-EmbeddedFiles (Join-Path $WorkFolder 'setup' $installerRecord.UninstallerName) (Join-Path $WorkFolder 'uninstaller')
Assert-SameNames $uninstallerDigests.Keys $installerRecord.UninstallerFiles "The files that the uninstaller embeds"

$extractedFiles = @()
foreach ($extraction in @(@{ Folder = 'setup'; Digests = $setupDigests }, @{ Folder = 'uninstaller'; Digests = $uninstallerDigests })) {
    foreach ($embeddedPath in $extraction.Digests.Keys) {
        $pluginName = if ($embeddedPath.StartsWith($pluginPrefix)) { $embeddedPath.Substring($pluginPrefix.Length) }
        $signedPlugin = $pluginName -and $installerRecord.SignedPlugins.PSObject.Properties[$pluginName]
        if ($signedPlugin -and $extraction.Digests[$embeddedPath] -ne $installerRecord.SignedPlugins.$pluginName) {
            throw "The embedded $pluginName has the SHA-256 $($extraction.Digests[$embeddedPath]) instead of the signed $($installerRecord.SignedPlugins.$pluginName)"
        }
        # A plug-in that was not signed for SafeRM keeps the signature of its own publisher.
        $extractedFiles += [pscustomobject]@{ Path = Join-Path $WorkFolder $extraction.Folder $embeddedPath; IsSafeRM = -not $pluginName -or [bool]$signedPlugin }
    }
}
foreach ($extractedFile in $extractedFiles) {
    if (Test-PortableExecutable $extractedFile.Path) { Assert-Signature $extractedFile.Path $extractedFile.IsSafeRM }
}

$installationFolder = Join-Path $WorkFolder 'installation'
# Setup reads /D= as the rest of its command line, so the folder is not quoted.
$setupProcess = Start-Process -FilePath $Installer -ArgumentList "/S /D=$installationFolder" -Wait -PassThru
if ($setupProcess.ExitCode -ne 0) { throw "Setup exited with $($setupProcess.ExitCode)" }
$installedDigests = Get-FolderDigests $installationFolder
$installableFiles = @($setupDigests.Keys | Where-Object { -not $_.StartsWith($pluginPrefix) })
Assert-SameNames $installedDigests.Keys $installableFiles "The installed files"
foreach ($installedPath in $installableFiles) {
    if ($installedDigests[$installedPath] -ne $setupDigests[$installedPath]) {
        throw "The installed $installedPath has the SHA-256 $($installedDigests[$installedPath]) instead of the embedded $($setupDigests[$installedPath])"
    }
}
Write-Host "$Installer embeds the inventoried files and the signed uninstaller and plug-ins, installs the same files, and every program in it is signed"
