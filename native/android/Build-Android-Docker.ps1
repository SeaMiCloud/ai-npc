$ErrorActionPreference = 'Stop'
$version = '1.0.1'
$image = 'wms-android-build:local'
$cache = 'wms-android-build_wms-android-gradle-cache'
$project = (Resolve-Path -LiteralPath $PSScriptRoot).Path
$dist = (New-Item -Path (Join-Path $PSScriptRoot 'dist') -ItemType Directory -Force).FullName
$tools = (New-Item -Path (Join-Path $PSScriptRoot '.build-tools') -ItemType Directory -Force).FullName
docker image inspect $image --format '{{.Id}}' | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Start Docker Desktop and load the existing Android SDK image first.' }
docker volume inspect $cache --format '{{.Name}}' | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Existing Android Gradle cache was not found.' }

$build = @'
set -eu
g=$(find /existing/wrapper/dists -path '*/bin/gradle' -print -quit)
test -n "$g"
"$g" --offline --no-daemon :app:assembleRelease
b="$ANDROID_HOME/build-tools/35.0.0"
p="/out/AI-NPC-Android-$APP_VERSION-release-unsigned-aligned.apk"
"$b/zipalign" -f -P 16 4 app/build/outputs/apk/release/app-release-unsigned.apk "$p"
"$b/zipalign" -c -P 16 4 "$p"
"$b/aapt2" dump badging "$p" > /tmp/badging
if grep -q '^application-debuggable' /tmp/badging; then exit 1; fi
grep -E '^(package:|sdkVersion:|targetSdkVersion:|uses-permission:)' /tmp/badging
cp "$b/lib/apksigner.jar" /tools/apksigner.jar
mkdir -p /tmp/origin
javac --release 17 -d /tmp/origin app/src/main/java/com/ailever/ainpc/ServiceOrigin.java tests/ServiceOriginTest.java
java -cp /tmp/origin com.ailever.ainpc.ServiceOriginTest
'@

docker run --rm --pull never --network none `
    --mount "type=bind,source=$project,target=/project" `
    --mount "type=bind,source=$dist,target=/out" `
    --mount "type=bind,source=$tools,target=/tools" `
    --mount "type=volume,source=$cache,target=/existing,readonly" `
    -e GRADLE_USER_HOME=/tmp/gradle -e GRADLE_RO_DEP_CACHE=/existing/caches -e "APP_VERSION=$version" `
    -w /project --entrypoint sh $image -lc ($build -replace "`r", '')
if ($LASTEXITCODE -ne 0) { throw 'Android release build failed.' }

