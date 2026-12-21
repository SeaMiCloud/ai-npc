# AI-NPC

[English](README.md) · [简体中文](README.zh-CN.md)

AI-NPC is a cross-platform remote-control service for local coding agents. It lets you control Codex, Cursor and Claude Code from a browser or mobile client while projects continue running on your home computer.
https://www.seami.cloud

## Features

- Connect to an existing Codex desktop App Server
- Browse projects and switch Codex sessions
- Create projects and sessions from the Web UI
- View live session activity and running status
- Manage local Cursor and Claude Code applications
- Enable or disable applications
- Built-in NPC/NPS tunnel management
- Platform-specific Codex startup checks
- Automatic Codex Provider metadata synchronization before startup
- Mobile Web UI
- Native HarmonyOS, Android and iOS client projects under `native/`

## Native mobile clients

AI-NPC includes the source projects for the native mobile clients. They load the
responsive mobile Web UI from the AI-NPC service and use the same management
Token as the browser client.

### Web interface

The Web overview shows application status, recent sessions and the enabled
Codex, Cursor and Claude Code applications.

![AI-NPC Web overview](upload/images/web/20261221-153853.jpg)

The Web sessions page groups sessions by application and shows the current
session count and last activity.

![AI-NPC Web sessions](upload/images/web/20261221-153903.jpg)

The application management page shows which local coding applications are
enabled and provides controls to disable or add an application.

![AI-NPC Web application management](upload/images/web/20261221-153909.jpg)

The system page provides the local Web address, Token controls and NPC tunnel
configuration.

![AI-NPC Web system settings](upload/images/web/20261221-153915.jpg)

### Mobile app

The mobile overview provides recent sessions, running status and the bottom
navigation for Overview, Sessions, Scheduled tasks and Settings.

![AI-NPC mobile overview](upload/images/app/20261221-154106.jpg)

The mobile session page shows the selected application, project directory,
session status, execution messages and the message input area.

![AI-NPC mobile session](upload/images/app/20261221-154122.jpg)

The project and session picker supports project switching, session counts and
creating a new project from the mobile interface.

![AI-NPC mobile project and session picker](upload/images/app/20261221-154213.jpg)

The native project sources are organized under [native](native/README.md).
The mobile application identifier is `com.ailever.ainpc` on HarmonyOS, Android
and iOS.

## Platform support

The core AI-NPC service, Web API, Web UI, NPC tunnel management, Agent connections and mobile access support Windows, Linux and macOS.

Supported release targets include the following.

- Windows amd64 and arm64
- Linux amd64 and arm64
- macOS amd64 and arm64

Windows also includes the bundled Codex desktop launcher. It can detect the Windows Codex desktop process, connect to the shared App Server and run the Windows startup checks.

On Linux and macOS, start Codex App Server yourself and configure AI-NPC to connect to it. The Windows-specific desktop launcher and Windows process management are unavailable on those platforms.

## Windows remote control

The Windows release binary is dist/ai-npc.exe.

Launching `ai-npc.exe` without arguments from the release directory starts the
shared Codex desktop mode automatically. A compatible running Codex session and
App Server are reused. If the running desktop is connected to another App
Server, the launcher asks you to finish that Codex task before switching.

The equivalent explicit command is shown below.

    .\ai-npc.exe remote -SharedDesktop -StateDirectory .

The launcher checks the existing AI-NPC service, verifies the shared Codex App Server and starts or reuses the Codex desktop connection.

Display the access address and Token.

    .\ai-npc.exe access -StateDirectory .

The Web UI also provides Token display and copy controls under system settings.

## Codex Provider synchronization

When the Codex root model_provider changes, AI-NPC checks the Codex rollout metadata and SQLite thread index before starting the desktop.

AI-NPC updates session_meta.model_provider in rollout files and threads.model_provider in the Codex SQLite state. A backup is created before synchronization. The synchronization only handles Provider metadata and does not read Codex authentication files or message bodies.

## Local configuration

The Windows release directory contains local-only files.

    dist/
      ai-npc.exe
      config.toml
      npc-settings.json
      Start-AI-NPC.bat

config.toml keeps the AI-NPC service settings and data directory. npc-settings.json stores the local NPS tunnel settings. These files contain machine-specific access credentials and must stay outside Git.

## Mobile access

Open the public AI-NPC address in the mobile app or browser and enter the AI-NPC Token from the Windows machine.

The mobile interface includes Overview, Sessions, Scheduled tasks and Settings. Disabled applications are removed from desktop and mobile session lists.

## Build

    pnpm install --frozen-lockfile
    pnpm build
    go build -tags goolm -o dist/ai-npc.exe ./cmd/ai-npc
    go test ./internal/providersync

## Repository

    https://github.com/SeaMiCloud/ai-npc
