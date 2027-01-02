import { defineSource } from "kitter-source";

export default defineSource({
  apiVersion: 1,
  id: "archive",
  name: "Archive",
  description: {
    en: "Import skills from a .zip or .skill archive file.",
    "zh-CN": "从 .zip 或 .skill 压缩包导入技能。",
  },
  icon: "archive",
  input: {
    kind: "file",
    label: {
      en: "Archive File",
      "zh-CN": "压缩包文件",
    },
    placeholder: "/path/to/skill.zip or /path/to/bundle.skill",
    extensions: [".zip", ".skill"],
  },
  supportsUpdate: false,

  match(input) {
    const s = String(input || "").trim().toLowerCase();
    return s.endsWith(".zip") || s.endsWith(".skill");
  },

  fetch(ctx, input) {
    let archivePath = String(input || "").trim();
    if (archivePath.startsWith("~/") && ctx.home) {
      archivePath = ctx.path.join(ctx.home, archivePath.slice(2));
    }
    if (!ctx.fs.exists(archivePath)) {
      throw new Error(`Archive file not found: ${archivePath}`);
    }

    const extractDir = ctx.path.join(ctx.stagingDir, "extracted");
    ctx.fs.mkdir(extractDir);
    ctx.archive.extractZip(archivePath, extractDir);

    const discovered = ctx.skills.discover(extractDir, { baseDir: extractDir });
    const baseName = ctx.path.basename(archivePath).replace(/\.(zip|skill)$/i, "");
    const candidates = discovered.map((c) => ({
      name: c.name,
      description: c.description,
      subpath: c.subpath,
      dir: c.dir,
      locator: archivePath,
      revision: ctx.fs.hashDir(c.dir),
      meta: {
        archive_path: archivePath,
      },
    }));

    return {
      sourceLabel: baseName || "Archive",
      defaultGroupName: baseName || "Archive",
      locator: archivePath,
      candidates,
    };
  },

  checkUpdate() {
    return { status: "unsupported" };
  },
});
