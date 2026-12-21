# AI-NPC native mobile clients

This directory contains the native mobile wrappers for the AI-NPC mobile Web UI.
The shared service and responsive mobile interface remain in the repository root.

## Projects

- `harmony/` contains the HarmonyOS Stage-model project.
- `android/` contains the Android WebView project and release build scripts.
- `ios/` contains the SwiftUI and WKWebView Xcode project.

All native clients use the AI-NPC bundle identifier `com.ailever.ainpc` and the
AI-NPC application name.

## Service connection

Each client opens the AI-NPC mobile interface at `https://aic.seami.cloud/`
and asks for the AI-NPC management Token. The server must be running and its
HTTPS certificate must be trusted by the device.

## Build locations

### HarmonyOS

Open `native/harmony/` in DevEco Studio and build the `entry` module in release
mode. Keep certificates, provisioning profiles and keystores outside Git.

### Android

Run the Docker build script from `native/android/`.

```powershell
.\Build-Android-Docker.ps1
.\Sign-Android-Release.ps1
```

The scripts write local APK output to `native/android/dist/`. The release
keystore is stored outside the repository under the local AILever signing
directory.

### iOS

Open `native/ios/AINPC.xcodeproj` on macOS with Xcode. Select the `AINPC`
scheme and configure the Apple team under Signing & Capabilities.

