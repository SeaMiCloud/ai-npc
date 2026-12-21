$ErrorActionPreference = 'Stop'
$version = '1.0.1'
$dist = Join-Path $PSScriptRoot 'dist'
$unsigned = Join-Path $dist "AI-NPC-Android-$version-release-unsigned-aligned.apk"
$signed = Join-Path $dist "AI-NPC-Android-$version-release.apk"
$candidate = Join-Path $dist "android-signing-$([Guid]::NewGuid().ToString('N')).apk"
$result = Join-Path $dist 'android-signing-result.json'
$sdkTool = Join-Path $PSScriptRoot '.build-tools\apksigner.jar'
$keyDir = Join-Path $env:LOCALAPPDATA 'AILever\AINPC\AndroidSigning'
$key = Join-Path $keyDir 'ai-npc-release.p12'
$alias = 'ainpc-android'
$jdk = 'D:\Program Files\Huawei\DevEco Studio\jbr\bin'
$java = Join-Path $jdk 'java.exe'
$keytool = Join-Path $jdk 'keytool.exe'

function Write-SigningState([string]$status, [string]$sha256 = '') {
    [ordered]@{ status = $status; version = $version; sha256 = $sha256 } |
        ConvertTo-Json | Set-Content -LiteralPath $result -Encoding utf8
}

try {
    $Host.UI.RawUI.WindowTitle = "AI-NPC Android $version - Release signing"
    foreach ($required in @($unsigned, $sdkTool, $java, $keytool)) {
        if (!(Test-Path -LiteralPath $required -PathType Leaf)) { throw "Missing: $required" }
    }
    Write-SigningState 'waiting-for-input'
    New-Item -Path $keyDir -ItemType Directory -Force | Out-Null
    if (!(Test-Path -LiteralPath $key -PathType Leaf)) {
        Write-Host 'Creating the dedicated Android release key. Choose and confirm a new password; keep it for future updates.'
        & $keytool -genkeypair -keystore $key -storetype PKCS12 -alias $alias -keyalg RSA -keysize 3072 -validity 10000 -dname 'CN=AI-NPC, O=AILever'
        if ($LASTEXITCODE -ne 0 -or !(Test-Path -LiteralPath $key -PathType Leaf)) { throw 'Key generation did not complete.' }
    }
    Write-Host 'Enter the Android keystore password again to sign the APK.'
    & $java -jar $sdkTool sign --ks $key --ks-key-alias $alias --ks-type PKCS12 --out $candidate $unsigned
    if ($LASTEXITCODE -ne 0 -or !(Test-Path -LiteralPath $candidate -PathType Leaf)) { throw 'APK signing did not complete.' }
    & $java -jar $sdkTool verify --verbose --print-certs $candidate
    if ($LASTEXITCODE -ne 0) { throw 'APK signature verification failed.' }
    $hash = (Get-FileHash -LiteralPath $candidate -Algorithm SHA256).Hash
    Move-Item -LiteralPath $candidate -Destination $signed -Force
    Write-SigningState 'signed' $hash
    Write-Host "Release signing succeeded: $signed" -ForegroundColor Green
    Write-Host "Back up the keystore separately: $key"
} catch {
    if (Test-Path -LiteralPath $dist -PathType Container) { Write-SigningState 'failed' }
    Write-Host $_.Exception.Message -ForegroundColor Red
} finally {
    if (Test-Path -LiteralPath $candidate -PathType Leaf) { Remove-Item -LiteralPath $candidate -Force }
    if (Test-Path -LiteralPath "$candidate.idsig" -PathType Leaf) { Remove-Item -LiteralPath "$candidate.idsig" -Force }
}

