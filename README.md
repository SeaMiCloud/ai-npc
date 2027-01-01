# AI-NPC

[English](README.md) · [简体中文](README.zh-CN.md)

Use AI-NPC to check running tasks, switch projects and continue Codex, Cursor and Claude Code sessions from a browser or phone. Projects and coding agents run on your computer.

[Download v1.5.1-beta.8 (prerelease)](https://github.com/SeaMiCloud/ai-npc/releases/tag/v1.5.1-beta.8) · [Release notes](changelogs/v1.5.1-beta.8.md) · [Project website](https://www.seami.cloud/page?code=smcgee)

[One-time power actions and network wake (Chinese)](docs/power-login.md) are available under Scheduled tasks. Supported actions depend on the host system. Save files before enabling a plan.

## Quick start

1. On Windows, download the ZIP for your CPU, extract it and run `ai-npc.exe`. To upgrade, stop the existing service, back up its configuration and replace the executable in place.
2. The launcher signs you into a local browser tab. You can manage local projects and connection settings while the tunnel is offline. Manually opened URLs, LAN clients and phones still require authentication.
3. For remote access, choose a connection mode in the system settings. You can leave the tunnel off for local use.

| Mode | Setup | Remote access |
| --- | --- | --- |
| Registration | Enter the AIC gateway domain, request a phone or email code, then sign in and link the computer | Sign in at that gateway and open the linked computer while it is online |
| Bridge | Set the NPS address, VKey and TCP or KCP transport | Use the configured endpoint and the local management token |

New profiles default to registration. Existing bridge settings remain active. Updated gateways support a single verification code for linking. Older gateways may ask for a second code. **Linking replaces the previous device on that account.** With both ends updated, [single sign-on](docs/sso.md) takes an authenticated gateway user directly to the linked computer. Direct console access still requires authentication.

[Connection guide (Chinese)](docs/nps-login.md) · [Desktop history and privacy (Chinese)](docs/desktop-sessions.md)

## Features

- Connect to an existing Codex desktop App Server
- Browse projects and switch Codex sessions
- Create projects and sessions from the Web UI
- View live session activity and running status
- Manage local Cursor and Claude Code applications
- Enable or disable applications
- Monitor incoming and outgoing tunnel traffic and current transfer speed
- See running tasks first in mobile recent sessions, six per page, with incremental loading after More
- Browse local Cursor and Claude Code history by project and resume supported sessions through the CLI
- Platform-specific Codex startup checks
- Automatic Codex Provider metadata synchronization before startup
- Mobile Web UI
- Native HarmonyOS, Android and iOS client projects under `native/`

## Native mobile clients

Mobile clients load the responsive Web interface. Sign-in depends on the endpoint and the configured connection mode.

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

The system page manages connection modes and tunnel status. This screenshot shows the earlier bridge setup.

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

Extract the Windows ZIP to a directory writable by your user account.

Launching `ai-npc.exe` without arguments from the release directory starts the
shared Codex desktop mode automatically. A compatible running Codex session and
App Server are reused. If the running desktop is connected to another App
Server, the launcher asks you to finish that Codex task before switching.

The equivalent explicit command is shown below.

    .\ai-npc.exe remote -SharedDesktop -StateDirectory .

The launcher checks the existing AI-NPC service, verifies the shared Codex App Server and starts or reuses the Codex desktop connection.

For manual sign-in in bridge mode, display the endpoint and management token on your own machine.

    .\ai-npc.exe access -StateDirectory .

The one-time launcher ticket expires after 60 seconds. The local session lasts up to 12 hours in the current tab. Run the launcher again after signing out or restarting the service. Keep launch links, tokens and configuration files private.

## Codex Provider synchronization

When the Codex root model_provider changes, AI-NPC checks the Codex rollout metadata and SQLite thread index before starting the desktop.

AI-NPC updates session_meta.model_provider in rollout files and threads.model_provider in the Codex SQLite state. A backup is created before synchronization. The synchronization only handles Provider metadata and does not read Codex authentication files or message bodies.

## Local configuration

The launcher generates local configuration on first use. Preserve `config.toml`, `npc-settings.json` and the data directory when upgrading. Restrict access to these files and their backups because they hold management and device credentials.

Authenticated console users can see desktop history from multiple projects under the current OS account. On shared computers, set `desktop_sessions = false` under the project's `[projects.agent.options]` and restart to disable desktop history for that project.

## Mobile access

Choose phone, email or Token in the [mobile sign-in settings](docs/mobile-login.md). Bridge mode requires the HTTPS server address and AI-NPC management token. Save a token only on a trusted device. Changing the address requires a new token entry.

[Recent sessions](docs/mobile-sessions.md) support cards and a list view. Running tasks appear first while history loads in the background.

In registration mode, open your configured gateway in the app or mobile browser and sign in with a linked phone number or email address. Keep the computer online and the AI-NPC tunnel connected. Self-hosted gateways must run a compatible ai-nps build for SSO and Token sign-in, with matching assets deployed in `aic-web/`.

The mobile interface includes Overview, Sessions, Scheduled tasks and Settings. Disabled applications are removed from desktop and mobile session lists.

## Build

Use the Go toolchain specified in go.mod and pnpm 10. Build the embedded Web assets first, then compile from the repository root. This example targets Windows.

    cd web
    pnpm install --frozen-lockfile
    pnpm build
    cd ..
    go build -tags goolm -o ai-npc.exe ./cmd/ai-npc
    go test ./...

## Repository

    https://github.com/SeaMiCloud/ai-npc
