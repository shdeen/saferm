<#
.SYNOPSIS
Signs a file with SignTool and Microsoft Artifact Signing, verifies the signature and its timestamp, and records the
signed file's SHA-256.
.DESCRIPTION
The environment supplies the settings. SIGNTOOL_PATH names SignTool, ARTIFACT_SIGNING_DLIB the Artifact Signing DLL for
SignTool's architecture, ARTIFACT_SIGNING_METADATA the DLL's metadata file, TIMESTAMP_URL the timestamp server, and
SIGNING_RECORD the file that receives a line with the signed file's SHA-256, a space, and its path. The script stops
with a nonzero exit status when a setting is missing or when signing or verification fails.
.PARAMETER FilePath
The file to sign.
#>
param([Parameter(Mandatory = $true)][string]$FilePath)
$ErrorActionPreference = 'Stop'
foreach ($settingName in @('SIGNTOOL_PATH', 'ARTIFACT_SIGNING_DLIB', 'ARTIFACT_SIGNING_METADATA', 'TIMESTAMP_URL', 'SIGNING_RECORD')) {
    if (-not [Environment]::GetEnvironmentVariable($settingName)) { throw "The environment does not set $settingName" }
}
& $env:SIGNTOOL_PATH sign /v /fd SHA256 /tr $env:TIMESTAMP_URL /td SHA256 /dlib $env:ARTIFACT_SIGNING_DLIB /dmdf $env:ARTIFACT_SIGNING_METADATA $FilePath
if ($LASTEXITCODE -ne 0) { throw "SignTool could not sign $FilePath and exited with $LASTEXITCODE" }
# /tw turns a missing timestamp into a warning, after which SignTool exits with 2.
& $env:SIGNTOOL_PATH verify /pa /tw /v $FilePath
if ($LASTEXITCODE -ne 0) { throw "SignTool rejected the signature or timestamp of $FilePath and exited with $LASTEXITCODE" }
Add-Content -LiteralPath $env:SIGNING_RECORD -Value ((Get-FileHash -Algorithm SHA256 -LiteralPath $FilePath).Hash + ' ' + $FilePath)
