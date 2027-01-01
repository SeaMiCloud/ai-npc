# AI-NPC

[English](README.md) · [简体中文](README.zh-CN.md)

AI-NPC 让你从浏览器或手机查看编程任务、切换项目，在原电脑上继续 Codex、Cursor 和 Claude Code 会话。代码、项目目录和代理进程留在电脑上。

[下载 v1.5.1-beta.8 预发布版](https://github.com/SeaMiCloud/ai-npc/releases/tag/v1.5.1-beta.8) · [版本说明](changelogs/v1.5.1-beta.8.md) · [项目主页](https://www.seami.cloud/page?code=smcgee)

## 快速上手

1. Windows 用户下载适合处理器的 ZIP，解压后双击 `ai-npc.exe`。原用户先退出旧进程并备份配置，再替换同一目录下的程序。
2. 从启动器打开的浏览器标签页会自动获得本机授权。即使隧道离线，也能查看本地项目和修改连接设置。手动输入网址、局域网访问和手机访问仍需认证。
3. 需要从外网访问时，打开「系统 → NPC 内网穿透」，选择下方一种方式。只在本机使用时，可以关闭隧道。

| 连接方式 | 设置 | 远程访问 |
| --- | --- | --- |
| 注册模式 | 填写 AIC 网关域名，选择手机或邮箱，获取验证码，点击「登录并绑定」 | 在同一网关登录，进入绑定的在线电脑 |
| 桥接模式 | 填写 NPS 地址、VKey 和 TCP 或 KCP 协议 | 使用配置好的访问地址和本机管理令牌 |

新配置默认使用注册模式，已有桥接配置继续生效。新版网关支持一次验证码绑定，旧网关可能要求第二次验证。**绑定会替换该账号原有的设备。** 升级两端后可使用[单点登录](docs/sso.md)，在网关验证一次即可进入已绑定的在线电脑。直连管理台仍须认证。

[连接与登录指南](docs/nps-login.md) · [桌面会话的来源与可见范围](docs/desktop-sessions.md)

## 功能

- 接入现有 Codex 桌面端 App Server
- 浏览项目并切换 Codex 会话
- 在 Web UI 中新增项目和会话
- 查看会话执行过程和运行状态
- 管理 Cursor、Claude Code 等本地应用
- 启用或停用应用
- 查看隧道的接收和发送流量，以及当前传输速度
- 手机最近会话优先显示运行中的任务，每页 6 条，点击「更多」后滚动加载
- 按项目浏览 Cursor 和 Claude Code 的本地历史，符合条件的会话可通过 CLI 继续
- Windows Codex 共享启动器
- Codex Provider 自动同步
- 移动端 Web 界面
- `native/` 下的 HarmonyOS、Android 和 iOS 原生客户端工程

## 原生移动端

原生客户端加载响应式 Web 界面，登录方式取决于访问入口和本机连接模式。

### Web 界面

Web 概览展示应用状态、最近会话，以及已启用的 Codex、Cursor 和 Claude Code 应用。

![AI-NPC Web 概览](upload/images/web/20261221-153853.jpg)

Web 会话页按应用归类会话，并显示会话数量和最近活动时间。

![AI-NPC Web 会话](upload/images/web/20261221-153903.jpg)

应用管理页展示本地编程应用的启用状态，并提供停用和新增应用功能。

![AI-NPC Web 应用管理](upload/images/web/20261221-153909.jpg)

系统页可选择注册或桥接模式，查看连接状态并管理隧道。下图为早期版本的桥接设置。

![AI-NPC Web 系统设置](upload/images/web/20261221-153915.jpg)

### 移动 App

移动端概览展示最近会话、运行状态，以及概览、会话、定时任务和设置底部导航。

![AI-NPC 移动端概览](upload/images/app/20261221-154106.jpg)

移动端会话页展示应用、项目目录、会话状态、执行过程和消息输入区域。

![AI-NPC 移动端会话](upload/images/app/20261221-154122.jpg)

项目和会话切换页支持切换项目、查看会话数量和新增项目。

![AI-NPC 移动端项目与会话](upload/images/app/20261221-154213.jpg)

原生工程位于 [native](native/README.md)。
HarmonyOS、Android 和 iOS 使用统一包名 `com.ailever.ainpc`。

## 平台支持

AI-NPC 的核心服务、Web API、Web UI、NPC 代理、Agent 连接和移动端访问支持 Windows、Linux 和 macOS。

支持的发布目标包括以下平台。

- Windows amd64、arm64
- Linux amd64、arm64
- macOS amd64、arm64

Windows 额外支持 Codex 桌面启动器、进程检测和 Windows App Server 连接检测。Linux 和 macOS 需要手动启动 Codex App Server，再配置 AI-NPC 连接。Windows 专用桌面启动器和进程管理功能暂不适用于 Linux 和 macOS。

## Windows 远程控制

从发布页下载对应架构的 ZIP，解压至当前用户有写入权限的目录。

在发布目录直接运行 `ai-npc.exe` 会自动进入共享 Codex 桌面模式。已经连接到同一个 App Server 的 Codex 会话会继续复用。若当前 Codex 连接的是其它 App Server，启动器会提示先结束当前任务，再切换连接。

也可以使用下面的显式命令。

    .\ai-npc.exe remote -SharedDesktop -StateDirectory .

启动器会检查 AI-NPC 服务、共享 Codex App Server 和 Codex 桌面连接。已有服务会复用，Codex 未连接时会启动或等待 Codex 桌面完成连接。

如需在桥接模式下手动登录，可在自己的电脑上查看访问地址和管理令牌。

    .\ai-npc.exe access -StateDirectory .

本机启动器签发的票据仅可使用一次，有效期 60 秒。本机会话最长 12 小时，保存在当前标签页。退出或重启后可重新双击程序。请勿分享启动链接、令牌或配置文件。

## Codex Provider 自动同步

当 Codex 根配置中的 model_provider 发生切换时，AI-NPC 会在启动 Codex 桌面前检查会话数据并自动同步。

同步内容包括 rollout 文件中的 session_meta.model_provider 和 Codex SQLite 状态库中的 threads.model_provider。

同步前会创建备份。同步只处理 Provider 元数据，不读取 Codex 认证文件和消息正文。

## 本地配置

首次运行会在程序目录创建本机配置。升级时保留 `config.toml`、`npc-settings.json` 及数据目录。配置中包含管理令牌、隧道或设备凭据，请限制访问并单独备份。

启用管理认证后，受信任的管理台用户可看到当前系统用户的多个项目历史。共用电脑可在对应项目的 `[projects.agent.options]` 中设置 `desktop_sessions = false`，重启后关闭该项目的桌面历史读取。

## 手机访问

在[移动端登录设置](docs/mobile-login.md)里选择手机、邮箱或 Token。桥接模式需要 HTTPS 服务地址和 AI-NPC 管理令牌。只在个人设备上勾选「记住 Token」。更换服务地址时，请重新输入对应的令牌。

[最近会话](docs/mobile-sessions.md)支持卡片和列表两种布局。运行中的任务优先显示，历史会话在后台补齐。

注册模式下，从 App 或手机浏览器打开配置的网关，使用已绑定的手机号或邮箱登录。电脑需保持在线，且 AI-NPC 隧道需已连接。自建网关需使用支持 SSO 和 Token 入口的 ai-nps，并同步部署配套的 `aic-web/` 静态文件。

「定时任务 → 会话结束后」支持一次性待机、休眠或关机。可执行的操作取决于系统支持和权限。详见[登录有效期与网络唤醒](docs/power-login.md)。

移动端包含概览、会话、定时任务和设置。停用的应用会从桌面端和移动端的会话列表中隐藏。

## 构建

请使用 go.mod 指定的 Go 工具链和 pnpm 10。先在 web 目录构建 Web 资源，再从仓库根目录编译，以下命令以 Windows 为例。

    cd web
    pnpm install --frozen-lockfile
    pnpm build
    cd ..
    go build -tags goolm -o ai-npc.exe ./cmd/ai-npc
    go test ./...

## 仓库

    https://github.com/SeaMiCloud/ai-npc
