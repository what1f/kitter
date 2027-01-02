# 更新日志

## v2.2.2 — 2027-01-03

- 修复项目页生效技能列表中，跨多个 Agent 目录的同名未托管 Skill 以及从全局继承的同名托管 Skill 被误拆成多行展示的问题，同时保留不同库来源同名托管 Skill 的隔离能力。

[完整变更](https://github.com/what1f/kitter/compare/v2.2.1...v2.2.2)

## v2.2.1 — 2027-01-02

- 新增内置 **Jimu** Agent 插件（`jimu`），内置亮/暗色官方品牌图标，完整支持 `JIMU_HOME`、`.jimu/skills`、`.agents/skills`、全局 `AGENTS.md`、受信任项目设置（`skills.dirs` 与 `skills.walk_boundary`）、手动触发规则以及精确的 `<available_skills>` 目录渲染与 token 估算。
- 修复通用安装目标（Universal）兼容性标识，改为按各 Agent 实际的 `skills.roots` 动态解析并缓存目标选项。

[完整变更](https://github.com/what1f/kitter/compare/v2.2.0...v2.2.1)

## v2.2.0 — 2027-01-01

- 新增统一网络代理设置，支持跟随系统、手动代理和直连，适用于 Skill、插件下载及 Kitter 更新。
- 支持自建 GitLab 和其他 Git 仓库，可通过分支、标签和子目录链接导入及更新 Skill。
- 修复 CLI 使用相对路径或 `~/` 导入本地 Git 仓库失败的问题。
- 修复远端 Skill 已删除或仓库检查失败时误报有更新的问题；批量检查现在会保留成功结果并报告失败原因。
- 修复不同来源的同名 Skill 安装状态、卸载及项目统计错误。
- 修复扫描同一 Git 仓库时出现重复同名 Skill 的问题。

已知问题：v2.1.2 或更早版本中从 Tag 导入的 Skill，若上游存在同名 Branch，更新时可能误选 Branch；建议暂时不要更新这类 Skill。

[完整变更](https://github.com/what1f/kitter/compare/v2.1.2...v2.2.0)

## v2.1.2 — 2026-12-23

- 优化技能和项目操作尚未结束时关闭桌面应用的稳定性。

[完整变更](https://github.com/what1f/kitter/compare/v2.1.1...v2.1.2)

## v2.1.1 — 2026-12-22

- 修复多台设备同时推送 WebDAV 时，部分成功上传的快照可能从版本历史中消失的问题（#59）。
- 更新 WebDAV 版本历史需要强 ETag 和条件写入支持。上传前会用临时文件验证服务器是否执行写入条件；遇到原生 Nginx DAV 等忽略这些条件的服务端时，Kitter 会停止推送；已有备份仍可读取。
- 修复技能列表「已安装到 N 个项目」把项目内技能源码目录误算为安装的问题，并统一 `ListSummaries` 与 `project.InstalledSourcesWithManifest` 口径，仅识别受管软链及 `deployments.json` 登记且包含有效 `SKILL.md` 的 copy 模式部署。
- 恢复桌面端添加技能弹窗中的分组下拉选择器与内联新建分组功能。
- 优化项目页生效技能列表：所有行统一显示技能图标，多选勾选框仅在悬停或多选时于左侧留白区显现，选中与悬停态改为全宽直角填充以与行分割线严丝合缝。
- 恢复桌面端技能描述、技能内容预览、详情标题/来源、文件栏、安装路径与设置目录等区域的原生文本选择与复制能力。
- 恢复点击技能描述直接进入内联编辑（Escape 取消、失焦或 Cmd+Enter 自动保存），移除多余的独立编辑按钮，并与拖拽划选文本互不冲突。

[完整变更](https://github.com/what1f/kitter/compare/v2.1.0...v2.1.1)

## v2.1.0 — 2026-12-21

- 新增内置 WebDAV 同步插件（`webdav-sync`），完整支持 macOS、Windows、Linux 以及 CLI 与桌面端：基于原子化 ZIP 快照与版本历史回滚，支持 UTF-8 Basic 与 Digest（MD5 / SHA-256）认证、自签名 TLS 开关与凭据安全隔离，兼容坚果云、Nextcloud、群晖、OpenList、Caddy 与 Nginx 等主流服务。
- 为插件运行时新增通用二进制 I/O 原语（`ctx.archive.createZip`、`ctx.http.fetch` 流式 `bodyFile` / `saveTo`），并支持 Sync 插件动态自动发现与自声明多语言配置表单。
- 恢复桌面端技能页与项目页的多选与批量操作能力（#53）。
- 将桌面端打包迁移至 `mygo build`，并新增桌面端内联自动更新能力。
- 修复 Windows 壳层、标题栏与多语言问题及 v2 桌面端 UI 回归（#57、#58）。

[完整变更](https://github.com/what1f/kitter/compare/v2.0.1...v2.1.0)

## v2.0.1 — 2026-12-16

- 为 Source 与 Sync 插件新增本地命令执行能力（`ctx.exec.run` 与 `ctx.exec.which`），支持在拉取和检查更新 Skill 时调用本地 CLI 工具（如 `npx`、`uvx`、`gh` 或自定义命令），支持工作目录约束、环境变量、`stdin`、超时与输出上限控制，并在插件加载与匹配阶段默认禁用 I/O。
- 补全 macOS、Linux 与 Windows 桌面端启动子进程时的常用工具目录探测与 `PATH` 兜底（如 `~/.local/bin`、`~/.cargo/bin`、`~/go/bin`、`~/.bun/bin`、Volta、fnm、mise、asdf、pnpm）。

[完整变更](https://github.com/what1f/kitter/compare/v2.0.0...v2.0.1)

## v2.0.0 — 2026-12-16

- 使用 Go 与 MyGo 原生 UI 全面重构 Kitter 桌面端与独立 CLI：无 WebView 与 Electron，日常稳态内存约 60 MB，完全兼容原有 Kitter 数据目录。
- 新增 Source 插件体系，支持通过内置与自定义 JS 插件从 Git 仓库、本地目录、压缩包链接、Claude 插件及已有安装导入并更新 Skill。
- 新增 Sync 插件与内置 Git 同步能力，支持快照备份、历史版本恢复、冲突处理与多设备自动同步（`kitter sync` 与设置中的同步页面）。
- 新增追踪式复制安装模式（`--copy`），支持清单追踪与复制冲突交互处理。
- 新增 `Liquid Glass` 主题包支持，补全 Skill 文件树预览及桌面端拖拽交互。

[完整变更](https://github.com/what1f/kitter/compare/v0.2.7...v2.0.0)

## v0.2.7 — 2026-12-10

- 技能列表筛选弹窗新增安装状态与标签筛选。
- 预设支持按 Agent 将 `AGENTS.md` 安装到全局目录。
- 修复按 Agent 批量卸载技能时误删其他 Agent 链接的问题。
- 修复向预设拖拽文件时无法覆盖 `AGENTS.md` 及路径规范化异常的问题。
- 修复添加技能时选择已有分组未能保存的问题，导入后自动展开目标分组并选中新技能。
- 技能列表改为按名称字母顺序排序（内置 `kitter` 技能保持置顶），并支持直接将技能拖到已展开分组内的任意位置。
- 优化弹窗与详情交互：支持按 `Esc` 关闭弹窗、输入来源地址后按回车直接扫描、单击描述文本可直接选中复制（双击或点编辑按钮进入编辑），并提升 Agent 图标清晰度。

[完整变更](https://github.com/what1f/kitter/compare/v0.2.6...v0.2.7)

## v0.2.6 — 2026-11-10

- macOS 版现已通过 Apple 签名和公证，首次打开不再被系统拦截。

[完整变更](https://github.com/what1f/kitter/compare/v0.2.5...v0.2.6)

## v0.2.5 — 2026-11-10

- 设置中新增「关于」，显示版本和更新日志，可以直接更新 Kitter。
- 新增 `kitter self-update`。
- 点击 Skill 的来源可以打开仓库；本地 Skill 会打开所在文件夹。
- 添加单个 Skill 时也可以选择分组。
- 预设的指令文件支持拖到指定文件夹，也可以拖动文件和文件夹来移动。
- 搜索或按标签筛选时也可以收起分组。
- 没有 Skill 的预设不能再全局安装。
- 修复 Windows 上预设的项目路径显示 `\\?\` 前缀的问题。

[完整变更](https://github.com/what1f/kitter/compare/v0.2.4...v0.2.5)

## v0.2.4 — 2026-11-04

- 新增主题。可以在设置中选择风格，包括新的 Solid Glass；也可以用颜色、材质、字体、尺寸和图标制作自己的主题包。
- 新增 `kitter theme`，用于列出、创建、检查和切换主题。
- 新增数据位置设置和 `kitter data`。可以把 Skill、预设和设置移到另一个文件夹，或者切换到从别处复制来的 Kitter 数据。
- 没有安装 Node.js 时，也能通过 Git 添加和更新来自 skills.sh 与 GitHub 的 Skill。
- Kitter skill 现在会把 Windows 版 CLI 安装到 `%USERPROFILE%\.local\bin`。
- 把选中的 Skill 拖到分组时，会移动所有选中的 Skill。
- 修复 Windows 上预设中子文件夹里的文件安装失败的问题。
- 移除 `kitter library --set`，请改用 `kitter data --set`。

请同时更新桌面端和 CLI。移动数据后，旧版本将找不到数据。

[完整变更](https://github.com/what1f/kitter/compare/v0.2.3...v0.2.4)

## v0.2.3 — 2026-10-27

- 本地 Skill 新增复制模式，并能检测原文件夹中的更新。
- Skill 描述可以编辑，且不会改动 SKILL.md。
- 预设支持指令文件，带文件树、多级文件夹，安装时可处理冲突。
- 长列表、文件树和预览新增滚动条。
- 新增 `kitter add local --copy`、`kitter describe` 和 `kitter preset file` 命令。
- Skill 库较大时启动更快。
- 在 macOS 上关闭窗口即退出 Kitter。

[完整变更](https://github.com/what1f/kitter/compare/v0.2.2...v0.2.3)

## v0.2.2 — 2026-10-23

- 新增批量更新 Skill，显示进度，并提供「全部更新」。
- 新增 Skill 数量、筛选后的数量，以及 Agent 名称提示。
- 改进 Agent 的 Skill 与插件发现，以及兼容性标记。
- 改进自动检查更新和错误提示。
- 修复 Windows 换行符和符号链接导致的误报更新。
- 修复通过 SSH 地址导入和更新私有仓库。
- 修复重复的 Skill 条目和错误的安装数量。
- 恢复丢失的 Skill 时保留触发设置。

[完整变更](https://github.com/what1f/kitter/compare/v0.2.1...v0.2.2)

## v0.2.1 — 2026-10-22

- 修复 Windows 上的 Skill 导入问题和多余的控制台窗口。
- 改进桌面端和 CLI 中重新安装与覆盖的确认。
- 改进更新检测的性能与界面体验。
- 有版本信息时显示 Skill 版本。

[完整变更](https://github.com/what1f/kitter/compare/v0.2.0...v0.2.1)
