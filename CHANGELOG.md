# Changelog

## v2.2.2 — 2027-01-03

- Fixed the Projects effective skills list splitting same-name unmanaged skills and globally inherited managed skills into separate rows across agent directories, while keeping managed skills from distinct library sources isolated.

[Full changelog](https://github.com/what1f/kitter/compare/v2.2.1...v2.2.2)

## v2.2.1 — 2027-01-02

- Added built-in **Jimu** Agent plugin (`jimu`) with official light/dark brand icons, `JIMU_HOME` / `.jimu/skills` / `.agents/skills` / `AGENTS.md` support, trusted project settings (`skills.dirs` and `skills.walk_boundary`), manual-only trigger rules, and exact `<available_skills>` catalog rendering.
- Fixed Universal install target compatibility badges to evaluate each Agent's effective `skills.roots` per scope instead of static declarations, with cached install target lookups.

[Full changelog](https://github.com/what1f/kitter/compare/v2.2.0...v2.2.1)

## v2.2.0 — 2027-01-01

- Added a unified network proxy for Skill and plugin downloads and Kitter updates, with system, manual, and direct connection modes.
- Added support for self-hosted GitLab and other Git repositories, including branch, tag, and subdirectory URLs.
- Fixed importing local Git repositories via relative paths or `~/` in the CLI.
- Fixed incorrect update notifications when a Skill was removed upstream or a repository check failed. Batch checks now report failures without losing successful results.
- Fixed incorrect installation status, uninstall behavior, and project counts for Skills with the same name from different sources.
- Fixed duplicate same-name Skills appearing when scanning a single Git repository.

Known issue: Skills imported from a tag in v2.1.2 or earlier may be mistaken for a same-named upstream branch. Avoid updating such Skills until this is resolved.

[Full changelog](https://github.com/what1f/kitter/compare/v2.1.2...v2.2.0)

## v2.1.2 — 2026-12-23

- Improved desktop app stability when closing during skill and project management operations.

[Full changelog](https://github.com/what1f/kitter/compare/v2.1.1...v2.1.2)

## v2.1.1 — 2026-12-22

- Fixed concurrent WebDAV sync pushes that could leave a successful snapshot missing from version history (#59).
- WebDAV version-history updates now require strong ETags and conditional writes. Kitter checks the server with a temporary file before uploading and refuses to push if it ignores those conditions (as stock Nginx DAV does). Existing backups remain readable.
- Fixed skill list installation counting so source directories inside projects (e.g. `skills/<name>`) are no longer miscounted as installations, and unified `ListSummaries` and `project.InstalledSourcesWithManifest` to recognize only managed symlinks and manifest-tracked copy deployments with a valid `SKILL.md`.
- Restored the interactive Group selector dropdown with inline new-group creation in the desktop Add Skill dialog.
- Fixed the Projects effective skills list so every row consistently displays the skill icon, reveals the multi-select checkbox in the left margin on hover or selection, and uses flush square full-width hover/selected fills aligned with row dividers.
- Restored native text selection and copy across skill descriptions, skill content previews, detail headers, file bars, installation paths, and settings paths.
- Restored click-to-edit on skill descriptions (with Escape to cancel and blur / Cmd+Enter to save) while removing the separate edit button and keeping drag-to-select clean.

[Full changelog](https://github.com/what1f/kitter/compare/v2.1.0...v2.1.1)

## v2.1.0 — 2026-12-21

- Added a built-in WebDAV Sync plugin (`webdav-sync`) with cross-platform support (macOS, Windows, Linux; CLI and Desktop), atomic ZIP snapshots with version history and rollback, UTF-8 Basic and Digest (MD5 / SHA-256) authentication, optional self-signed TLS support, and secret-isolated credential handling across Nextcloud, Nutstore, Synology, OpenList, Caddy, and Nginx.
- Added generic binary plugin I/O primitives (`ctx.archive.createZip`, streaming `bodyFile` / `saveTo` in `ctx.http.fetch`) and plugin-declared localized config schemas with dynamic built-in sync plugin discovery.
- Restored multi-select and batch operations on the Skills and Projects pages in the desktop app (#53).
- Migrated desktop packaging to `mygo build` and added inline desktop auto-update support.
- Fixed Windows shell, titlebar, and i18n issues along with v2 desktop UI regressions (#57, #58).

[Full changelog](https://github.com/what1f/kitter/compare/v2.0.1...v2.1.0)

## v2.0.1 — 2026-12-16

- Added local command execution (`ctx.exec.run` and `ctx.exec.which`) to Source and Sync plugins so plugins can invoke local CLIs (such as `npx`, `uvx`, `gh`, or custom tools) when fetching and updating skills, with scoped working directories, stdin/env/timeout support, bounded output capture, and I/O guards during evaluation/matching.
- Expanded GUI subprocess `PATH` discovery on macOS, Linux, and Windows to include common user toolchains (`~/.local/bin`, `~/.cargo/bin`, `~/go/bin`, `~/.bun/bin`, Volta, fnm, mise, asdf, pnpm).

[Full changelog](https://github.com/what1f/kitter/compare/v2.0.0...v2.0.1)

## v2.0.0 — 2026-12-16

- Rebuilt the Kitter desktop app and standalone CLI in Go with MyGo native UI—zero WebView, zero Electron, ~60 MB everyday memory footprint, and full compatibility with existing Kitter data directories.
- Added Source plugins for importing and updating skills from Git repositories, local folders, archive URLs, Claude plugins, existing installs, and custom JavaScript source plugins.
- Added Sync plugins with built-in Git Sync, supporting snapshots, version history, conflict resolution, and automatic sync across machines (`kitter sync` and Settings → Sync).
- Added tracked copy install mode (`--copy`) alongside managed links, with manifest tracking and interactive copy-conflict resolution.
- Added theme packages including the `Liquid Glass` surface style, inline skill file inspection, and drag-and-drop enhancements across the desktop UI.

[Full changelog](https://github.com/what1f/kitter/compare/v0.2.7...v2.0.0)

## v0.2.7 — 2026-12-10

- Added install status and tag filtering in the Skills list filter popover.
- Presets can now install `AGENTS.md` globally for supported agents.
- Scoped agent batch removal so uninstalling from one agent only removes that agent's links.
- Fixed preset file drag-and-drop to support overwriting `AGENTS.md` and normalizing dropped paths.
- Fixed selecting an existing group when adding skills so the chosen group is saved and expanded automatically after import.
- Sorted the skill list alphabetically by name (keeping the built-in `kitter` skill pinned at the top), and allowed dragging skills anywhere into an expanded group.
- Improved dialog and detail interactions: press `Esc` to close dialogs, press `Enter` to scan a source URL, select and copy skill descriptions on single click (double-click or use the edit button to edit), and rendered sharper agent icons.

[Full changelog](https://github.com/what1f/kitter/compare/v0.2.6...v0.2.7)

## v0.2.6 — 2026-11-10

- The macOS app is now signed and notarized by Apple, so macOS opens it without a security warning.

[Full changelog](https://github.com/what1f/kitter/compare/v0.2.5...v0.2.6)

## v0.2.5 — 2026-11-10

- Added an About section in Settings with the version, the changelog, and a button that updates Kitter in place.
- Added `kitter self-update`.
- Click a skill's source to open its repository, or its folder for local skills.
- Pick a group when adding a single skill.
- Drop files onto a folder in a preset's instruction files, and drag files and folders to move them.
- Groups can now be collapsed while searching or filtering by tag.
- Presets without skills can no longer be installed globally.
- Fixed preset project paths showing a `\\?\` prefix on Windows.

[Full changelog](https://github.com/what1f/kitter/compare/v0.2.4...v0.2.5)

## v0.2.4 — 2026-11-04

- Added themes. Pick a style in Settings, including the new Solid Glass style, or build your own theme package with colors, surfaces, fonts, sizes, and icons.
- Added `kitter theme` for listing, creating, checking, and switching themes.
- Added a data location setting and `kitter data`. Move skills, presets, and settings to another folder, or switch to Kitter data copied from elsewhere.
- Skills from skills.sh and GitHub can now be added and updated with Git when Node.js is not installed.
- The Kitter skill now installs the Windows CLI to `%USERPROFILE%\.local\bin`.
- Dragging a selected skill to a group now moves every selected skill.
- Fixed presets with files in subfolders failing on Windows.
- Removed `kitter library --set`. Use `kitter data --set` instead.

Update the desktop app and the CLI together. After you move your data, older versions cannot find it.

[Full changelog](https://github.com/what1f/kitter/compare/v0.2.3...v0.2.4)

## v0.2.3 — 2026-10-27

- Added copy mode for local skills, with update detection from the original folder.
- Added editable skill descriptions that leave SKILL.md untouched.
- Added instruction files to presets, with a file tree, nested folders, and conflict handling on install.
- Added scrollbars to long lists, file trees, and previews.
- Added `kitter add local --copy`, `kitter describe`, and `kitter preset file` commands.
- Improved startup speed with large skill libraries.
- Closing the window now quits Kitter on macOS.

[Full changelog](https://github.com/what1f/kitter/compare/v0.2.2...v0.2.3)

## v0.2.2 — 2026-10-23

- Added batch skill updates with progress and an Update all action.
- Added skill counts, filtered counts, and agent name tooltips.
- Improved agent skill and plugin discovery and compatibility badges.
- Improved automatic update checks and error feedback.
- Fixed false update notifications for Windows line endings and symbolic links.
- Fixed private repository imports and updates using SSH URLs.
- Fixed duplicate skill entries and incorrect installation counts.
- Preserved trigger settings when restoring missing skills.

[Full changelog](https://github.com/what1f/kitter/compare/v0.2.1...v0.2.2)

## v0.2.1 — 2026-10-22

- Fixed skill imports and unwanted console windows on Windows.
- Improved reinstall and overwrite confirmation in the desktop app and CLI.
- Improved update detection performance and UI/UX.
- Added skill version display when available.

[Full changelog](https://github.com/what1f/kitter/compare/v0.2.0...v0.2.1)
