<p align="center">
  <img src="./assets/readme/hero.zh-CN.png" width="100%" alt="Kitter：一套 Skill 仓库，让每个项目只获得自己需要的 Skill">
</p>

<p align="center">
  <a href="https://kitter.shens.dev">官网</a>&nbsp;&nbsp;|&nbsp;&nbsp;<a href="https://kitter.shens.dev/zh/download/">下载</a>&nbsp;&nbsp;|&nbsp;&nbsp;<a href="./README.md">English</a>
</p>

<p align="center">
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-3f8997?style=flat-square" alt="Apache-2.0 许可证"></a>
  <a href="https://github.com/what1f/kitter/releases/latest"><img src="https://img.shields.io/github/v/release/what1f/kitter?label=release&color=3f8997&style=flat-square" alt="最新版本"></a>
  <img src="https://img.shields.io/badge/platforms-macOS%20%7C%20Windows%20%7C%20Linux-15191a?style=flat-square" alt="macOS、Windows 和 Linux">
  <img src="https://img.shields.io/badge/built_with-Go%20%2B%20MyGo-b8aaa0?style=flat-square" alt="使用 Go 与 MyGo 构建">
</p>

<p align="center"><strong>一套 Skill 仓库，让每个项目只获得自己需要的 Skill。</strong></p>

Kitter 是一个原生构建的 Agent Skill 管理桌面应用与 CLI。它将分散在各处的 Skill 集中在一套仓库中，按项目精准安装所需组合，并统一更新维护。

使用 Go 与 [MyGo](https://github.com/egoist/mygo) 构建，没有 Electron 或 WebView 开销——启动瞬时、打包体积小巧、单进程原生低内存占用。

<p align="center">
  <img src="./assets/readme/skill-workflow.png" width="100%" alt="Kitter 统一维护 Skill 仓库，按需链接到项目和用户全局">
</p>

---

## 安装 Kitter

前往 **[kitter.shens.dev/zh/download](https://kitter.shens.dev/zh/download/)** 或 [GitHub Releases](https://github.com/what1f/kitter/releases/latest) 下载最新版本：

- **macOS（Apple Silicon / Intel）** — Apple Silicon 下载 `Kitter-<version>-macos-arm64.dmg`，Intel 下载 `Kitter-<version>-macos-x86_64.dmg`，打开后将 `Kitter.app` 拖入 `Applications`。已通过 Apple 签名与公证，可直接打开运行。
- **Windows（x64）** — 下载 `Kitter-<version>-desktop-windows-x86_64.exe` 直接运行（静态链接 MSVC 运行库，无外部依赖）。
- **Linux（x64）** — 解压 `Kitter-<version>-desktop-linux-x86_64.tar.gz`，进入解压后的目录运行 `./Kitter`。

> **独立 CLI**：桌面应用与 CLI 共用同一套核心，但作为独立产物发布（`Kitter-<version>-cli-<platform>`）。将 `kitter` 放到 `PATH` 中（推荐路径：macOS/Linux 为 `~/.local/bin/kitter`，Windows 为 `%USERPROFILE%\.local\bin\kitter.exe`）；内置 `$kitter` Skill 会自动识别该路径，桌面端应用内更新也会同步更新该位置的 CLI。

---

## 体积与内存占用

以下为 **v2.0.0** 构建产物与 Apple Silicon Mac 本机实测数据（多项目 Skill 仓库下运行 `kitter list` 与打开 `Kitter.app` 主窗口）：

| 目标平台 / 形态 | 发行包 | 安装包体积 | 磁盘体积 / 实测内存 |
| --- | --- | --- | --- |
| **桌面端 · macOS (arm64)** | `Kitter-2.0.0-macos-arm64.dmg` | `11.9 MB` | `26 MB` 应用包 · `~60 MB` 日常物理内存（启动峰值 `~163 MB`，单进程无 WebView） |
| **桌面端 · macOS (x86_64)** | `Kitter-2.0.0-macos-x86_64.dmg` | `~12.8 MB` | — |
| **桌面端 · Linux (x64)** | `Kitter-2.0.0-desktop-linux-x86_64.tar.gz` | `11.7 MB` | — |
| **桌面端 · Windows (x64)** | `Kitter-2.0.0-desktop-windows-x86_64.exe` | `27.7 MB` | — |
| **独立 CLI** | `Kitter-2.0.0-cli-*.tar.gz` / `.zip` | `6.0–6.6 MB` | `14.7 MB` 二进制（macOS arm64）· `~16.4 MB` 峰值内存（`kitter list` 耗时 `0.03s`） |

---

## 核心亮点

- **单源维护，零复制漂移** — 项目与全局安装均通过托管链接指向统一来源；本地目录也支持追踪式复制模式（`--copy`）。一处更新，所有关联项目立即生效。
- **15+ 原生 Agent 支持与开放插件引擎** — 开箱即用支持主流 AI 编程 Agent；内置 QuickJS 引擎，用单文件 JavaScript 即可扩展或覆盖任意 Agent 定义。
- **生效能力全景透视 & Token 开销估算** — 汇总项目、上级目录、用户级与插件提供的实际生效 Skill，按 Agent 估算 Prompt 上下文 Token 占用，避免上下文臃肿。
- **预设（Presets）与指令文件管理** — 将常用 Skill、嵌套指令文件树与 `AGENTS.md` 规范打包为预设；以非侵入方式写入受管区块，支持平滑同步与冲突处理。
- **多渠道导入与存量纳管** — 支持从 GitHub、skills.sh 规范、Claude 插件市场或本地目录导入（无 Node.js 环境也可通过 Git 完成）；提供 `adopt` 一键扫描并纳管散落 Skill。
- **应用内与 CLI 自更新** — 在桌面端 **设置** 中一键检查并更新应用、查看更新日志，或在终端使用 `kitter self-update`。

---

## 支持的 Agent 生态

Kitter 原生适配不同 Agent 各自独特的 Skill 发现目录、配置规范与 Token 统计格式：

| 类别 | 支持的 Agent / 工具 |
| --- | --- |
| **原生内置支持** | **Claude Code** · **Cursor** · **Codex** · **OpenCode** · **GitHub Copilot** · **Antigravity** · **Grok** · **Pi** · **Oh My Pi (omp)** · **DimAgent** · **OpenClaw** · **Hermes** · **Droid** · **Amp** · **Trae** · **[Rovo Dev CLI](https://support.atlassian.com/rovo/docs/extend-rovo-dev-cli-with-agent-skills/)** |
| **通用共享目录** | `.agents/skills`（符合跨 Agent 通用规范的工具集） |
| **自定义扩展** | 支持编写轻量 JavaScript 插件接入任意团队自研或新兴 Agent |

<p align="center">
  <img src="./assets/readme/settings-agents.zh-CN.png" width="100%" alt="Kitter 设置中的 Agent 管理页面，支持启停、排序与管理 15+ 主流 Agent 及插件">
</p>

---

## 使用 Kitter 管理 Skill

### 1. 建立一套 Skill 仓库

点击 **+** 从本地目录（支持链接或追踪式 `--copy` 模式）、GitHub、兼容 skills.sh 的地址或 Claude 插件添加 Skill。如果 Skill 已经散落在多个项目中，可以选择 **已有安装**，在不搬动源目录的前提下检查并纳管它们。

Kitter 为每个 Skill 保留一份长期维护的来源。你也可以在不修改 `SKILL.md` 的前提下自定义 Skill 描述（`kitter describe`），并打开它的 **安装情况** 查看所有使用该 Skill 的项目、安装路径及可发现它的 Agent。

<p align="center">
  <img src="./assets/readme/skill-library.zh-CN.png" width="100%" alt="Kitter Skill 仓库展示同一个托管 Skill 在多个项目中的安装情况">
</p>

### 2. 只安装到需要的项目

选中一个 Skill 和目标项目，再选择共享的 `.agents/skills` 目录或指定 Agent 的私有目录。Kitter 建立托管链接，而不是复制出互不相关的副本，因此每个项目都可以拥有自己的 Skill 组合，同时保持来源一致。通用 Skill 也可以安装到用户级全局目录。

<p align="center">
  <img src="./assets/readme/install-skill.zh-CN.png" width="100%" alt="Kitter 安装对话框，可选择目标项目和 Agent 安装位置">
</p>

### 3. 验证实际生效内容与 Token 开销

打开 **项目**，可以看到每个 Agent 完整的生效 Skill 集合，而不只是 Kitter 托管的安装。Kitter 会发现项目级、上级目录、用户级、内置及插件提供的能力，并标明每一项来自哪里。

每个 Agent 的 Token 估算可以帮助你发现不必要的 Skill 上下文开销。

<p align="center">
  <img src="./assets/readme/project-effective-skills.zh-CN.png" width="100%" alt="Kitter 项目视图展示托管与非托管的实际生效 Skill、插件、Agent 和上下文开销估算">
</p>

### 4. 用预设复用一套配置

预设把一组 Skill、可选 `AGENTS.md` 指令区块以及任意指令文件树（支持子目录、拖拽整理与安装冲突处理）打包在一起。在 **预设** 中创建后，可一键安装到项目。Kitter 会把预设指令追加到项目 `AGENTS.md` 的托管区块中，不会改动你自己写的内容。

修改预设后，相关项目会显示需要同步，由你决定何时应用。从项目移除预设时，只会移除它安装的内容。

<p align="center">
  <img src="./assets/readme/presets.zh-CN.png" width="100%" alt="Kitter 预设页面，将 Skill 组合、指令文件与 AGENTS.md 规范打包管理">
</p>

```bash
kitter preset create frontend
kitter preset add frontend react typescript
kitter preset file set frontend rules/react.md --file ./react.md
kitter preset install frontend --project /path/to/project --target universal
kitter preset sync frontend
```

### 5. 更新 Skill 与 Kitter 本身

- **更新 Skill**：在桌面应用中点击 **检查更新**，或使用 `kitter check` 与 `kitter update --all`。所有托管项目会继续使用同一份维护来源。
- **更新 Kitter**：在桌面端 **设置** 查看当前版本、[更新日志](https://kitter.shens.dev/zh/changelog/) 并在应用内直接更新；CLI 可执行 `kitter self-update`（`kitter self-update --check` 仅检查）。

---

## 扩展与个性化定制

### 插件化扩展能力

通过单个 JavaScript 模块即可为任意 Agent 编写定义（详见 [Agent 插件开发指南](./docs/agent-plugins.zh-CN.md)）：

```js
import { defineAgent, standard } from "kitter";

export default defineAgent({
  apiVersion: 1,
  id: "my-agent",
  name: "My Agent",
  reads: ["my-agent", "universal"],
  install: { project: ".my-agent/skills", global: "~/.my-agent/skills" },
  skills: standard.skills({
    project: [".my-agent/skills", ".agents/skills"],
    user: ["~/.my-agent/skills", "~/.agents/skills"],
  }),
});
```

支持在设置页或通过 `kitter agents` 命令进行安装、更新、启停和排序管理。

### 自定义主题

除了内置的默认与 Solid Glass 风格，桌面端还能加载你自己的主题。主题可以修改颜色、表面质感（渐变、纹理、图片边框）、圆角、字体、尺寸和图标，只写想改的部分即可（详见 [自定义主题](./docs/themes.zh-CN.md)）：

```json
{
  "name": "Ocean",
  "extends": "solid_glass",
  "shape": { "radius_xl": 16 },
  "light": { "colors": { "accent": "#0a7cff" } },
  "dark": { "colors": { "accent": "#5fb0ff" } }
}
```

主题可以是单个 JSON 文件，也可以是带上自己图标、字体和纹理 / 边框图片的文件夹。在设置页「风格」中切换，或使用 `kitter theme` 命令创建、校验、分享和切换主题。

---

## CLI 快速参考

```bash
# 1. 基础仓库管理
kitter add npx https://github.com/owner/repository --skill skill-a  # 从 GitHub / skills.sh 添加
kitter add local ./my-skill --copy                                 # 以追踪式复制模式添加本地 Skill
kitter list                                                        # 列出所有纳管 Skill
kitter describe <skill> "简短自定义说明"                             # 不改 SKILL.md 覆写描述
kitter check                                                       # 检查所有 Skill 更新
kitter update --all                                                # 更新所有 Skill
kitter adopt --all                                                 # 扫描并纳管现有 Skill

# 2. 项目与安装
kitter install skill-a --project /path/to/project --target universal # 安装到项目通用目录
kitter project /path/to/project                                      # 检查生效能力与 Token 开销
kitter uninstall skill-a --project /path/to/project                 # 卸载项目中的 Skill

# 3. 预设与指令文件管理
kitter preset create frontend                                      # 创建预设
kitter preset add frontend react typescript                        # 预设添加 Skill
kitter preset file list frontend                                   # 查看预设指令文件
kitter preset install frontend --project /path/to/project          # 将预设安装到项目
kitter preset sync frontend                                        # 同步预设最新内容

# 4. Agent 插件、主题、数据目录与自更新
kitter agents                                                      # 查看 Agent 列表及插件状态
kitter agents add https://github.com/owner/repo                    # 添加第三方 Agent 插件
kitter agents enable <id>                                          # 启用 Agent
kitter agents disable <id>                                         # 停用 Agent
kitter agents move <id> --before <other-id>                        # 调整 Agent 排序
kitter theme                                                       # 列出、创建、校验或切换主题
kitter data                                                        # 查看或切换本地数据目录
kitter self-update                                                 # 更新独立 CLI 到最新版本
```

---

## 独立 CLI 与 Agent Skill

使用 Kitter 不要求安装桌面应用。你可以从 **[kitter.shens.dev/zh/download](https://kitter.shens.dev/zh/download/)** 或 [GitHub Releases](https://github.com/what1f/kitter/releases/latest) 下载独立 CLI，将 `kitter` 放入 `PATH`，然后直接安装 [`$kitter` Skill](./resources/skills/kitter)：

```bash
npx skills add what1f/kitter --skill kitter
```

这个 Skill 让 Agent 可以通过独立的 `kitter` CLI 盘点当前机器、添加或纳管 Skill 来源、为项目安装正确组合并验证结果。缺少 CLI 时，它会引导你从官方 Release 下载。

---

## 本地数据存储

Kitter 把 Skill、预设和设置都保存在同一个数据文件夹：

| 平台 | 默认数据文件夹 |
| --- | --- |
| **macOS** | `~/Library/Application Support/Kitter` |
| **Windows** | `%LOCALAPPDATA%\Kitter` |
| **Linux** | `$XDG_DATA_HOME/Kitter` 或 `~/.local/share/Kitter` |

想换个位置，可以在 **设置 → 数据** 中选择文件夹，或运行 `kitter data --set /absolute/path`：

- **选择空文件夹**：Kitter 会把数据移过去，并更新它安装过的 Skill。
- **选择已有 Kitter 数据的文件夹**（比如备份或同步过来的副本）：Kitter 会改用这份数据，当前数据留在原处。

`kitter data` 可以查看当前使用的文件夹。

---

## 从源码构建

<details>
<summary><strong>构建说明</strong></summary>

```bash
git clone https://github.com/what1f/kitter.git
cd kitter

# 运行桌面应用
go run ./cmd/kitter-desktop

# 构建独立 CLI
go build ./cmd/kitter
```

</details>

---

## 参与贡献

欢迎提交 Issue 和 Pull Request。如果准备进行较大的行为或 UI 改动，请先创建 [Issue](https://github.com/what1f/kitter/issues) 对齐范围。

如果 Kitter 让你的 Skill 管理变得更从容，欢迎为 [项目点一颗 Star](https://github.com/what1f/kitter)，让更多同时维护多个项目的开发者看到它。

## 许可证

Kitter 使用 [Apache License 2.0](./LICENSE) 开源。内置字体、图标及其他第三方素材的许可证见 [THIRD_PARTY_LICENSES.md](./THIRD_PARTY_LICENSES.md)。

## Star History

<a href="https://www.star-history.com/?repos=what1f%2Fkitter&type=date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/chart?repos=what1f/kitter&type=date&theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/chart?repos=what1f/kitter&type=date" />
    <img alt="Star History Chart" src="https://api.star-history.com/chart?repos=what1f/kitter&type=date" />
  </picture>
</a>
