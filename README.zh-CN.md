# AI-NPC

[English](README.md) · [简体中文](README.zh-CN.md)

AI-NPC 是跨平台的 AI 编程应用远程控制服务。它可以让你通过浏览器或手机操作本地电脑上的 Codex、Cursor 和 Claude Code，同时保留本地项目和任务运行环境。
https://www.seami.cloud/page?code=smcgee

## 功能

- 接入现有 Codex 桌面端 App Server
- 浏览项目并切换 Codex 会话
- 在 Web UI 中新增项目和会话
- 查看会话执行过程和运行状态
- 管理 Cursor、Claude Code 等本地应用
- 启用或停用应用
- 内置 NPC/NPS 内网穿透管理
- Windows Codex 共享启动器
- Codex Provider 自动同步
- 移动端 Web 界面
- `native/` 下的 HarmonyOS、Android 和 iOS 原生客户端工程

## 原生移动端

AI-NPC 已包含原生移动端工程。原生客户端加载 AI-NPC 服务提供的响应式移动 Web 界面，并使用与浏览器相同的管理 Token。

### Web 界面

Web 概览展示应用状态、最近会话，以及已启用的 Codex、Cursor 和 Claude Code 应用。

![AI-NPC Web 概览](upload/images/web/20261221-153853.jpg)

Web 会话页按应用归类会话，并显示会话数量和最近活动时间。

![AI-NPC Web 会话](upload/images/web/20261221-153903.jpg)

应用管理页展示本地编程应用的启用状态，并提供停用和新增应用功能。

![AI-NPC Web 应用管理](upload/images/web/20261221-153909.jpg)

系统页提供本地 Web 地址、Token 操作和 NPC 内网穿透配置。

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

Windows 发布程序位于 dist/ai-npc.exe。

在发布目录直接运行 `ai-npc.exe` 会自动进入共享 Codex 桌面模式。已经连接到同一个 App Server 的 Codex 会话会继续复用。若当前 Codex 连接的是其它 App Server，启动器会提示先结束当前任务，再切换连接。

也可以使用下面的显式命令。

    .\ai-npc.exe remote -SharedDesktop -StateDirectory .

启动器会检查 AI-NPC 服务、共享 Codex App Server 和 Codex 桌面连接。已有服务会复用，Codex 未连接时会启动或等待 Codex 桌面完成连接。

查看访问地址和 Token。

    .\ai-npc.exe access -StateDirectory .

登录 Web 后，也可以在系统设置页显示或复制 Token。

## Codex Provider 自动同步

当 Codex 根配置中的 model_provider 发生切换时，AI-NPC 会在启动 Codex 桌面前检查会话数据并自动同步。

同步内容包括 rollout 文件中的 session_meta.model_provider 和 Codex SQLite 状态库中的 threads.model_provider。

同步前会创建备份。同步只处理 Provider 元数据，不读取 Codex 认证文件和消息正文。

## 本地配置

Windows 发布目录包含本机专用配置。

    dist/
      ai-npc.exe
      config.toml
      npc-settings.json
      Start-AI-NPC.bat

config.toml 保存 AI-NPC 服务设置和原有数据目录。npc-settings.json 保存本机 NPS 穿透配置。这些文件包含机器专用访问凭据，不应提交到 Git。

## 手机访问

在手机 App 或浏览器中打开公网 AI-NPC 地址，输入运行 AI-NPC 的本地电脑上的 Token。

移动端包含概览、会话、定时任务和设置。停用的应用会从桌面端和移动端的会话列表中隐藏。

## 构建

    pnpm install --frozen-lockfile
    pnpm build
    go build -tags goolm -o dist/ai-npc.exe ./cmd/ai-npc
    go test ./internal/providersync

## 仓库

    https://github.com/SeaMiCloud/ai-npc
