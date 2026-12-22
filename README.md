<p align="center">
  <img src="./assets/readme/hero.en.png" width="100%" alt="Kitter — one skill library where every project gets only what it needs">
</p>

<p align="center">
  <a href="https://kitter.shens.dev">Website</a>&nbsp;&nbsp;|&nbsp;&nbsp;<a href="https://kitter.shens.dev/download/">Download</a>&nbsp;&nbsp;|&nbsp;&nbsp;<a href="./README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-3f8997?style=flat-square" alt="Apache-2.0 license"></a>
  <a href="https://github.com/what1f/kitter/releases/latest"><img src="https://img.shields.io/github/v/release/what1f/kitter?label=release&color=3f8997&style=flat-square" alt="Latest release"></a>
  <img src="https://img.shields.io/badge/platforms-macOS%20%7C%20Windows%20%7C%20Linux-15191a?style=flat-square" alt="macOS, Windows, and Linux">
  <img src="https://img.shields.io/badge/built_with-Go%20%2B%20MyGo-b8aaa0?style=flat-square" alt="Built with Go and MyGo">
</p>

<p align="center"><strong>One skill library. Every project gets only what it needs.</strong></p>

Kitter is a native desktop app and CLI for managing Agent Skills across projects. Keep your skills in one library, install the right combination for each project, and update them in one place.

Built in Go with [MyGo](https://github.com/egoist/mygo), Kitter skips Electron and WebView entirely—delivering instant startup, a compact binary footprint, and single-process native efficiency.

<p align="center">
  <img src="./assets/readme/skill-workflow.png" width="100%" alt="Kitter maintains one skill library and links selected skills to projects and user-level installations">
</p>

---

## Install Kitter

Download the latest release from **[kitter.shens.dev/download](https://kitter.shens.dev/download/)** or [GitHub Releases](https://github.com/what1f/kitter/releases/latest):

- **macOS (Apple Silicon / Intel)** — Download `Kitter-<version>-macos-arm64.dmg` (Apple Silicon) or `Kitter-<version>-macos-x86_64.dmg` (Intel), open the `.dmg`, and drag `Kitter.app` into `Applications`. Signed and notarized by Apple—opens without Gatekeeper warnings.
- **Windows (x64)** — Download `Kitter-<version>-desktop-windows-x86_64.exe` and run it directly (statically linked MSVC runtime, zero external dependencies).
- **Linux (x64)** — Extract `Kitter-<version>-desktop-linux-x86_64.tar.gz` and run `./Kitter` from the extracted directory.

> **Standalone CLI**: The desktop app and CLI share the same core but ship as separate artifacts (`Kitter-<version>-cli-<platform>`). Place `kitter` on your `PATH` (recommended: `~/.local/bin/kitter` on macOS/Linux or `%USERPROFILE%\.local\bin\kitter.exe` on Windows). The built-in `$kitter` skill detects that install location, and desktop updates keep it in sync automatically.

---

## Size & Memory Footprint

Measured on **v2.0.0** build artifacts and an Apple Silicon Mac (`kitter list` across a multi-project library; running `Kitter.app` desktop window):

| Target | Package / Artifact | Package Size | Disk / Memory |
| --- | --- | --- | --- |
| **Desktop · macOS (arm64)** | `Kitter-2.0.0-macos-arm64.dmg` | `11.9 MB` | `26 MB` app bundle · `~60 MB` everyday physical footprint (`~163 MB` peak, 1 process) |
| **Desktop · macOS (x86_64)** | `Kitter-2.0.0-macos-x86_64.dmg` | `~12.8 MB` | — |
| **Desktop · Linux (x64)** | `Kitter-2.0.0-desktop-linux-x86_64.tar.gz` | `11.7 MB` | — |
| **Desktop · Windows (x64)** | `Kitter-2.0.0-desktop-windows-x86_64.exe` | `27.7 MB` | — |
| **Standalone CLI** | `Kitter-2.0.0-cli-*.tar.gz` / `.zip` | `6.0–6.6 MB` | `14.7 MB` binary (macOS arm64) · `~16.4 MB` peak footprint (`0.03s` `kitter list`) |

---

## Key Highlights

- **Maintain once, zero drift** — Projects link directly to maintained skill sources via managed links (symlinks/junctions), or use tracked copy mode for local folders (`--copy`). Update once, and every project reflects the change.
- **15+ built-in agents and open plugin engine** — Out-of-the-box support for mainstream AI coding agents, powered by an embedded QuickJS engine. Add or override any agent using single-file JavaScript plugins.
- **Effective skills and token cost auditing** — Inspect project, parent directory, user-level, and plugin capabilities in one view. Estimate prompt context token consumption per agent to keep context lean.
- **Presets with instruction files & AGENTS.md** — Bundle curated skills, nested instruction files, and `AGENTS.md` blocks into reusable presets. Appends managed blocks non-destructively and syncs updates cleanly.
- **Multi-source import and adoption** — Add skills from GitHub, skills.sh-compatible sources, Claude plugins, or local directories (works with Git even when Node.js is absent). Use `adopt` to scan and manage pre-existing skills in place.
- **In-app & CLI self-update** — Keep skills and Kitter itself current from desktop **Settings** or `kitter self-update`.

---

## Supported Agent Ecosystem

Kitter respects each agent's discovery rules, target directories, frontmatter schemas, and catalog token estimation format:

| Category | Agents / Platforms |
| --- | --- |
| **Built-in Support** | **Claude Code** · **Cursor** · **Codex** · **OpenCode** · **GitHub Copilot** · **Antigravity** · **Grok** · **Pi** · **Oh My Pi (omp)** · **DimAgent** · **OpenClaw** · **Hermes** · **Droid** · **Amp** · **Trae** · **[Rovo Dev CLI](https://support.atlassian.com/rovo/docs/extend-rovo-dev-cli-with-agent-skills/)** |
| **Universal Target** | `.agents/skills` (standard multi-agent shared directory) |
| **Custom Plugins** | Extendable to any in-house or emerging agent via lightweight JavaScript plugins |

<p align="center">
  <img src="./assets/readme/settings-agents.en.png" width="100%" alt="Kitter Agent management in Settings, supporting 15+ built-in agents and custom plugins">
</p>

---

## Manage your skills with Kitter

### 1. Build one library

Use **+** to add skills from a local folder (link or tracked `--copy` mode), GitHub or a skills.sh-compatible source, or a Claude plugin source. If skills are already scattered across projects, choose **Existing installations** to inspect and adopt them without moving their source directories.

Kitter keeps one maintained source for each skill. You can also customize a skill's description in Kitter without modifying its `SKILL.md` (`kitter describe`), and open its **Installs** tab to see every project using it, every install path, and which agents can discover it.

<p align="center">
  <img src="./assets/readme/skill-library.en.png" width="100%" alt="Kitter skill library showing one managed skill installed across several projects">
</p>

### 2. Install only where needed

Select a skill, choose a project, then install it into the shared `.agents/skills` directory or an agent-specific directory. Kitter creates managed links instead of independent copies, so projects can use different combinations without creating update drift. Skills you use across all projects can also be installed at the user level.

<p align="center">
  <img src="./assets/readme/install-skill.en.png" width="100%" alt="Kitter installation dialog for selecting a project and agent targets">
</p>

### 3. Verify what is actually active

Open **Projects** to see the complete effective skill set for every agent—not just installations managed by Kitter. The view discovers project, parent, user-level, built-in, and plugin-provided capabilities, then shows where each one came from.

The per-agent token estimate helps you spot skills that add unnecessary context overhead.

<p align="center">
  <img src="./assets/readme/project-effective-skills.en.png" width="100%" alt="Kitter project view showing managed and unmanaged effective skills, plugins, agents, and estimated context cost">
</p>

### 4. Reuse a setup with presets

A preset bundles skills with optional `AGENTS.md` blocks and instruction files (supporting nested folders, drag-and-drop organization, and conflict handling). Open **Presets** to build one, then install it into a project in one step. Kitter appends the preset's instructions to `AGENTS.md` inside a managed block and leaves your own content untouched.

When you change a preset, its projects show that they need a sync, and you choose when to apply it. Removing a preset from a project removes only what it installed.

<p align="center">
  <img src="./assets/readme/presets.en.png" width="100%" alt="Kitter Presets page for bundling skills with AGENTS.md instructions and files">
</p>

```bash
kitter preset create frontend
kitter preset add frontend react typescript
kitter preset file set frontend rules/react.md --file ./react.md
kitter preset install frontend --project /path/to/project --target universal
kitter preset sync frontend
```

### 5. Update skills & Kitter itself

- **Update skills**: Run **Check for updates** from the desktop app or use `kitter check` and `kitter update --all`. Every managed project stays on the same maintained source.
- **Update Kitter**: Check the version, view the [Changelog](https://kitter.shens.dev/changelog/), and install app updates directly in **Settings**, or run `kitter self-update` (`kitter self-update --check` to preview) in the CLI.

---

## Extensibility & Customization

### Extensible Agent Plugins

Easily define support for custom in-house agents or community tools (see the [Agent Plugins Guide](./docs/agent-plugins.md)):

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

Manage agents directly from desktop **Settings** or via `kitter agents` (add, remove, update, enable/disable, and reorder).

### Custom Themes

Besides the built-in Default and Solid Glass styles, the desktop app loads your own themes. A theme can change colors, surface finishes (gradients, textures, image frames), corner radii, fonts, sizes, and icons; list only what you want to change (see [Custom Themes](./docs/themes.md)):

```json
{
  "name": "Ocean",
  "extends": "solid_glass",
  "shape": { "radius_xl": 16 },
  "light": { "colors": { "accent": "#0a7cff" } },
  "dark": { "colors": { "accent": "#5fb0ff" } }
}
```

A theme is a single JSON file, or a folder carrying its own icons, fonts, textures, and frames. Switch themes in **Settings → Style**, or create, check, share, and apply them with `kitter theme`.

---

## CLI Quick Reference

```bash
# 1. Skill Library Management
kitter add npx https://github.com/owner/repository --skill skill-a  # Add from GitHub / skills.sh
kitter add local ./my-skill --copy                                 # Add local folder in tracked copy mode
kitter list                                                        # List managed skills
kitter describe <skill> "Short custom summary"                     # Override description without editing SKILL.md
kitter check                                                       # Check all skills for updates
kitter update --all                                                # Update all skills
kitter adopt --all                                                 # Discover & adopt scattered skills

# 2. Project Installation & Inspection
kitter install skill-a --project /path/to/project --target universal # Install to project
kitter project /path/to/project                                      # Inspect effective skills & token cost
kitter uninstall skill-a --project /path/to/project                 # Remove skill installation

# 3. Presets & Instruction Files
kitter preset create frontend                                      # Create a preset
kitter preset add frontend react typescript                        # Add skills to preset
kitter preset file list frontend                                   # List preset instruction files
kitter preset install frontend --project /path/to/project          # Install preset to project
kitter preset sync frontend                                        # Sync preset changes

# 4. Agent Plugins, Themes, Data & Self-Update
kitter agents                                                      # List agents & plugin health
kitter agents add https://github.com/owner/repo                    # Add agent plugin from git
kitter agents enable <id>                                          # Enable an agent
kitter agents disable <id>                                         # Disable an agent
kitter agents move <id> --before <other-id>                        # Reorder agents
kitter theme                                                       # List, create, check, or switch themes
kitter data                                                        # Show or change local data folder
kitter self-update                                                 # Update Kitter CLI to the latest release
```

---

## Standalone CLI and Agent Skill

You do not need the desktop app to use Kitter. Download the standalone CLI from **[kitter.shens.dev/download](https://kitter.shens.dev/download/)** or [GitHub Releases](https://github.com/what1f/kitter/releases/latest), put `kitter` on your `PATH`, and install the [`$kitter` skill](./resources/skills/kitter) directly:

```bash
npx skills add what1f/kitter --skill kitter
```

The skill lets an agent inspect the current machine, add or adopt skill sources, install the right project combination, and verify the result through the standalone `kitter` CLI. If the CLI is missing, the skill guides you through downloading it from an official Release.

---

## Local Data

Kitter keeps skills, presets, and settings in one data folder:

| Platform | Default data folder |
| --- | --- |
| **macOS** | `~/Library/Application Support/Kitter` |
| **Windows** | `%LOCALAPPDATA%\Kitter` |
| **Linux** | `$XDG_DATA_HOME/Kitter` or `~/.local/share/Kitter` |

To keep it somewhere else, pick a folder in **Settings → Data**, or run `kitter data --set /absolute/path`:

- **An empty folder**: Kitter moves your data there and updates the skills it installed.
- **A folder that already holds Kitter data** (such as a backup or synced copy): Kitter switches to it and leaves the current data where it is.

`kitter data` shows the folder in use.

---

## Build from Source

<details>
<summary><strong>Build instructions</strong></summary>

```bash
git clone https://github.com/what1f/kitter.git
cd kitter

# Launch desktop app
go run ./cmd/kitter-desktop

# Build standalone CLI
go build ./cmd/kitter
```

</details>

---

## Contributing

Issues and pull requests are welcome. Please open an [issue](https://github.com/what1f/kitter/issues) before starting a large behavioral or UI change so the scope can be aligned first.

If Kitter makes your skill setup calmer, consider [starring the repository](https://github.com/what1f/kitter). It helps more multi-project developers find it.

## License

Kitter is available under the [Apache License 2.0](./LICENSE). Licenses for bundled fonts, icons, and other third-party material are listed in [THIRD_PARTY_LICENSES.md](./THIRD_PARTY_LICENSES.md).

## Star History

<a href="https://www.star-history.com/?repos=what1f%2Fkitter&type=date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/chart?repos=what1f/kitter&type=date&theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/chart?repos=what1f/kitter&type=date" />
    <img alt="Star History Chart" src="https://api.star-history.com/chart?repos=what1f/kitter&type=date" />
  </picture>
</a>
