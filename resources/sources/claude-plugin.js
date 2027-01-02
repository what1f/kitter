import { defineSource } from "kitter-source";

function loadInstalledPlugins(ctx) {
  const path = ctx.path.join(ctx.home, ".claude", "plugins", "installed_plugins.json");
  if (!ctx.fs.exists(path)) {
    return {};
  }
  const raw = ctx.fs.readText(path);
  const doc = JSON.parse(raw);
  return doc && typeof doc.plugins === "object" && doc.plugins ? doc.plugins : {};
}

function collectSkillRootsForInstall(ctx, installPath) {
  const roots = [];
  const manifestPath = ctx.path.join(installPath, ".claude-plugin", "plugin.json");
  if (ctx.fs.exists(manifestPath)) {
    try {
      const manifest = JSON.parse(ctx.fs.readText(manifestPath));
      const decl = manifest?.skills;
      if (typeof decl === "string" && decl.trim()) {
        roots.push(ctx.path.join(installPath, decl.trim()));
      } else if (Array.isArray(decl)) {
        for (const item of decl) {
          if (typeof item === "string" && item.trim()) {
            roots.push(ctx.path.join(installPath, item.trim()));
          }
        }
      }
    } catch (_) {}
  }
  const defaultSkills = ctx.path.join(installPath, "skills");
  if (ctx.fs.exists(defaultSkills)) {
    roots.push(defaultSkills);
  }
  if (!roots.length) {
    roots.push(installPath);
  }
  return roots;
}

function matchesQuery(pluginId, query) {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  const idLower = pluginId.toLowerCase();
  if (idLower === q) return true;
  const shortName = idLower.split("@")[0];
  return shortName === q;
}

export default defineSource({
  apiVersion: 1,
  id: "claude-plugin",
  name: "Claude Plugin",
  description: "Import skills from locally installed Claude Code plugins.",
  icon: "plugin",
  input: {
    kind: "address",
    label: "Plugin ID",
    placeholder: "plugin-name@marketplace (or leave blank to scan all)",
  },
  supportsUpdate: true,

  match(input) {
    const s = String(input || "").trim();
    if (!s) return false;
    if (s.startsWith("claude-plugin:")) return true;
    return /^[^/\s@]+@[^/\s@]+$/.test(s);
  },

  fetch(ctx, input) {
    const raw = String(input || "").trim();
    const query = raw.startsWith("claude-plugin:") ? raw.slice("claude-plugin:".length).trim() : raw;
    const plugins = loadInstalledPlugins(ctx);
    const pluginIds = Object.keys(plugins).sort();

    const candidates = [];
    const seen = {};
    let idx = 0;

    for (const pluginId of pluginIds) {
      if (!matchesQuery(pluginId, query)) continue;
      const installs = Array.isArray(plugins[pluginId]) ? plugins[pluginId] : [];
      for (const inst of installs) {
        const installPath = String(inst?.installPath || "").trim();
        if (!installPath || !ctx.fs.exists(installPath)) continue;
        const roots = collectSkillRootsForInstall(ctx, installPath);
        for (const root of roots) {
          if (!ctx.fs.exists(root)) continue;
          const discovered = ctx.skills.discover(root, { baseDir: installPath });
          for (const skill of discovered) {
            if (seen[skill.dir]) continue;
            seen[skill.dir] = true;
            const staged = ctx.path.join(ctx.stagingDir, `plugin-${idx++}-${skill.name}`);
            ctx.fs.copyDir(skill.dir, staged);
            const rev = ctx.fs.hashDir(skill.dir);
            candidates.push({
              name: skill.name,
              description: skill.description,
              subpath: skill.subpath,
              dir: staged,
              locator: `claude-plugin:${pluginId}`,
              revision: rev,
              meta: {
                plugin_id: pluginId,
                install_path: skill.dir,
                version: String(inst?.version || ""),
              },
            });
          }
        }
      }
    }

    const uniquePlugins = Array.from(new Set(candidates.map((c) => c.meta?.plugin_id).filter(Boolean)));
    const singlePlugin = uniquePlugins.length === 1 ? uniquePlugins[0] : "";
    const locator = singlePlugin ? `claude-plugin:${singlePlugin}` : query ? `claude-plugin:${query}` : "claude-plugin:";
    const isRescannable = singlePlugin !== "";
    return {
      sourceLabel: singlePlugin || query || "Claude Plugins",
      defaultGroupName: singlePlugin ? singlePlugin.split("@")[0] : query ? query.split("@")[0] : "Claude Plugins",
      locator,
      displayInput: isRescannable ? singlePlugin : "",
      rescanInput: isRescannable ? locator : "",
      candidates,
    };
  },

  checkUpdate(ctx, skill) {
    const installPath = skill.meta?.install_path || "";
    if (!installPath) {
      return { status: "unsupported" };
    }
    if (!ctx.fs.exists(installPath)) {
      return { status: "error", error: "installed plugin skill directory not found" };
    }
    const latest = ctx.fs.hashDir(installPath);
    if (skill.revision && latest === skill.revision) {
      return { status: "up_to_date", latestRevision: latest };
    }
    return { status: "update_available", latestRevision: latest };
  },
});
