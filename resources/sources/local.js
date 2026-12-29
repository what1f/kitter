import { defineSource } from "kitter-source";

function expandHome(p, home) {
  if (p === "~" && home) return home;
  if (p.startsWith("~/") && home) return `${home}/${p.slice(2)}`;
  return p;
}

export default defineSource({
  apiVersion: 1,
  id: "local",
  name: "Local Folder",
  description: "Import skills from a local directory on disk.",
  icon: "folder",
  input: {
    kind: "dir",
    label: "Folder Path",
    placeholder: "/path/to/skills",
  },
  supportsUpdate: true,

  match(input) {
    const s = String(input || "").trim();
    if (!s) return false;
    const lower = s.toLowerCase();
    if (lower.endsWith(".zip") || lower.endsWith(".skill") || lower.endsWith(".git")) {
      return false;
    }
    if (/^(https?:\/\/|ssh:\/\/|git:\/\/|file:\/\/|git@)/i.test(s)) {
      return false;
    }
    return (
      s.startsWith("/") ||
      s === "~" ||
      s.startsWith("~/") ||
      s.startsWith("./") ||
      s.startsWith("../") ||
      /^[A-Za-z]:[\\/]/.test(s)
    );
  },

  fetch(ctx, input) {
    const rootDir = expandHome(String(input || "").trim(), ctx.home);
    const st = ctx.fs.stat(rootDir);
    if (!st.exists || !st.isDir) {
      throw new Error(`Local folder not found: ${rootDir}`);
    }

    const discovered = ctx.skills.discover(rootDir, { baseDir: rootDir });
    const baseName = ctx.path.basename(rootDir) || "Local";
    const candidates = discovered.map((c, idx) => {
      const staged = ctx.path.join(ctx.stagingDir, `local-${idx}-${c.name}`);
      ctx.fs.copyDir(c.dir, staged);
      const rev = ctx.fs.hashDir(c.dir);
      return {
        name: c.name,
        description: c.description,
        subpath: c.subpath,
        dir: staged,
        locator: rootDir,
        revision: rev,
        meta: {
          source_dir: c.dir,
          source_root: rootDir,
        },
      };
    });

    let rootSkillStat = null;
    try {
      rootSkillStat = ctx.fs.stat(ctx.path.join(rootDir, "SKILL.md"));
    } catch (_) {}
    const isCollection = !(rootSkillStat && rootSkillStat.exists && rootSkillStat.isFile);
    const revision = isCollection
      ? candidates
          .map((c) => `${c.subpath || c.name}:${c.revision}`)
          .sort()
          .join("|")
      : "";
    return {
      sourceLabel: baseName,
      defaultGroupName: baseName,
      locator: rootDir,
      displayInput: isCollection ? rootDir : "",
      rescanInput: isCollection ? rootDir : "",
      revision,
      candidates,
    };
  },

  checkUpdate(ctx, skill) {
    const sourceDir = skill.meta?.source_dir || skill.path || skill.locator || "";
    if (!sourceDir) {
      return { status: "unsupported" };
    }
    const st = ctx.fs.stat(sourceDir);
    if (!st.exists || !st.isDir) {
      return { status: "error", error: `source directory not found: ${sourceDir}` };
    }
    const latest = ctx.fs.hashDir(sourceDir);
    const saved = skill.revision || skill.source_hash || "";
    if (saved && latest === saved) {
      return { status: "up_to_date", latestRevision: latest };
    }
    return { status: "update_available", latestRevision: latest };
  },
});
