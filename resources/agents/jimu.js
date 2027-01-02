import { defineAgent, standard, catalog } from "kitter";

export default defineAgent({
  apiVersion: 1,
  id: "jimu",
  name: "Jimu",
  icon: "builtin:jimu",
  trigger: {
    companionFile: "agents/openai.yaml",
    companionYamlPath: "policy.allow_implicit_invocation",
    invertBool: true,
  },
  install: {
    project: ".jimu/skills",
    global: "${env:JIMU_HOME:-~/.jimu}/skills",
  },
  instructions: {
    global: "${env:JIMU_HOME:-~/.jimu}/AGENTS.md",
  },
  skills: standard.skills({
    roots(ctx) {
      const home = jimuHome(ctx);
      const state = resolveSettings(ctx, home);
      const roots = [];
      for (const extra of state.extraDirs) {
        roots.push(extra.path.endsWith(".md") && !ctx.isDir(extra.path)
          ? { path: extra.path, scope: extra.scope, exactFile: extra.path }
          : { path: extra.path, scope: extra.scope, layout: "rootMarkdown" });
      }
      for (const dir of walkDirs(ctx, state.walkBoundary)) {
        const scope = dir === ctx.cwd ? "local" : "repository";
        roots.push({ path: ctx.path(".jimu/skills", dir), scope, layout: "rootMarkdown" });
        roots.push({ path: ctx.path(".agents/skills", dir), scope, layout: "rootMarkdown" });
      }
      roots.push({ path: ctx.path("skills", home), scope: "user", layout: "rootMarkdown" });
      roots.push({ path: ctx.path("~/.agents/skills"), scope: "user", layout: "rootMarkdown" });
      return roots;
    },
    scan: "recursive",
    metadata: "bodyFallback",
    validate: "none",
    promptPath: "file",
    collision: "firstWins",
    filter(entries, ctx) {
      return entries.map(e => {
        const manual = e.visibility === "manualOnly"
          || isTruthyFlag(e.frontmatter["disable-model-invocation"])
          || isTruthyFlag(e.frontmatter.disable_model_invocation)
          || disablesImplicitInvocation(ctx, e.dir);
        return { ...e, visibility: manual ? "manualOnly" : "automatic" };
      });
    },
    catalog: {
      render(entries) {
        if (entries.length === 0) return "";
        const lines = [
          "When a task matches a skill below, read its SKILL.md file at <location> before proceeding.",
          "",
          "<available_skills>",
        ];
        for (const e of entries) {
          const desc = e.description && e.description.trim() !== "" ? e.description : e.name;
          lines.push(
            "  <skill>",
            `    <name>${catalog.xmlEscape(e.name)}</name>`,
            `    <description>${catalog.xmlEscape(desc)}</description>`,
            `    <location>${catalog.xmlEscape(e.promptPath ?? "")}</location>`,
            "  </skill>",
          );
        }
        lines.push("</available_skills>");
        return lines.join("\n");
      },
    },
  }),
});

function jimuHome(ctx) {
  const value = ctx.env("JIMU_HOME");
  return value ? ctx.path(value, ctx.cwd) : ctx.path("~/.jimu");
}

function resolveSettings(ctx, home) {
  const state = { walkBoundary: "project-root", extraDirs: [] };
  applySettings(ctx, ctx.path("settings.json", home), home, "user", state);
  if (!ctx.isGlobal) {
    const projectRoot = ctx.repoRoot ?? ctx.cwd;
    const projectDir = ctx.path(".jimu", projectRoot);
    if (isProjectTrusted(ctx, home, projectRoot)) {
      if (ctx.canonical(projectDir) !== ctx.canonical(home)) {
        applySettings(ctx, ctx.path("settings.json", projectDir), projectDir, "repository", state);
      }
      applySettings(ctx, ctx.path("settings.local.json", projectDir), projectDir, "local", state);
    }
  }
  return state;
}

function isProjectTrusted(ctx, home, projectRoot) {
  const entries = ctx.readJson(ctx.path("trusted_projects.json", home));
  if (!Array.isArray(entries)) return false;
  const target = ctx.canonical(projectRoot);
  return entries.some(entry => typeof entry === "string" && ctx.canonical(entry) === target);
}

function applySettings(ctx, file, base, scope, state) {
  const cfg = ctx.readJson(file);
  const skills = cfg?.skills;
  if (!skills || Array.isArray(skills) || typeof skills !== "object") return;
  if (skills.walk_boundary === "project-root"
    || skills.walk_boundary === "filesystem-root"
    || skills.walk_boundary === "cwd-only") {
    state.walkBoundary = skills.walk_boundary;
  }
  if (!Array.isArray(skills.dirs)) return;
  if (!skills.dirs.every(v => typeof v === "string" && (v.startsWith("-") ? v.slice(1) : v).length > 0)) {
    return;
  }
  for (const raw of skills.dirs) {
    const remove = raw.startsWith("-");
    const target = remove ? raw.slice(1) : raw;
    const resolved = ctx.path(target, base);
    const canonical = ctx.canonical(resolved);
    if (remove) {
      state.extraDirs = state.extraDirs.filter(d => d.canonical !== canonical);
    } else if (!state.extraDirs.some(d => d.canonical === canonical)) {
      state.extraDirs.push({ path: resolved, canonical, scope });
    }
  }
}

function walkDirs(ctx, boundary) {
  if (ctx.isGlobal) return [];
  if (boundary === "cwd-only") return [ctx.cwd];
  if (boundary === "project-root") return ctx.repoRoot ? ctx.walkUp() : [ctx.cwd];
  const dirs = [];
  let current = ctx.cwd;
  while (true) {
    dirs.push(current);
    let next = current.replace(/[\\/][^\\/]*[\\/]?$/, "") || (current.startsWith("/") ? "/" : current);
    if (/^[A-Za-z]:$/.test(next)) next += current.includes("\\") ? "\\" : "/";
    if (next === current) break;
    current = next;
  }
  return dirs;
}

function isTruthyFlag(value) {
  if (typeof value === "boolean") return value;
  if (typeof value === "number") return value === 1;
  if (typeof value !== "string") return false;
  const cleaned = value.split("#")[0].trim().replace(/^['"]|['"]$/g, "").toLowerCase();
  return cleaned === "true" || cleaned === "yes" || cleaned === "1";
}

function disablesImplicitInvocation(ctx, dir) {
  if (!dir) return false;
  const raw = ctx.readText(`${dir}/agents/openai.yaml`);
  if (!raw) return false;
  const text = raw.startsWith("\ufeff") ? raw.slice(1) : raw;
  for (const line of text.split(/\r?\n/)) {
    const idx = line.indexOf(":");
    if (idx < 0) continue;
    const key = line.slice(0, idx).trim();
    const val = line.slice(idx + 1).split("#")[0].trim().toLowerCase();
    if (key === "allow_implicit_invocation" && val === "false") return true;
  }
  return false;
}
