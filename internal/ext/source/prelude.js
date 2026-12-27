import { __cap } from "kitter-cap";

export function defineSource(def) {
  return def;
}

function normSlash(p) {
  return String(p || "").replace(/\\/g, "/");
}

function joinPath(...parts) {
  const filtered = [];
  for (const raw of parts) {
    const p = normSlash(raw);
    if (!p) continue;
    if (!filtered.length) {
      filtered.push(p.replace(/\/+$/, "") || "/");
    } else {
      filtered.push(p.replace(/^\/+|\/+$/g, ""));
    }
  }
  if (!filtered.length) return "";
  if (filtered[0] === "/") {
    return "/" + filtered.slice(1).filter(Boolean).join("/");
  }
  return filtered.filter(Boolean).join("/");
}

function basenamePath(p) {
  const clean = normSlash(p).replace(/\/+$/, "");
  if (!clean) return "";
  const idx = clean.lastIndexOf("/");
  return idx >= 0 ? clean.slice(idx + 1) : clean;
}

function dirnamePath(p) {
  const clean = normSlash(p).replace(/\/+$/, "");
  const idx = clean.lastIndexOf("/");
  if (idx < 0) return ".";
  if (idx === 0) return "/";
  return clean.slice(0, idx);
}

function relativePath(base, target) {
  const b = normSlash(base).replace(/\/+$/, "");
  const t = normSlash(target).replace(/\/+$/, "");
  if (t === b) return "";
  if (t.startsWith(b + "/")) return t.slice(b.length + 1);
  return t;
}

export function parseFrontmatter(text) {
  const result = { name: "", description: "" };
  const s = String(text || "");
  if (!s.startsWith("---")) return result;
  const lines = s.split(/\r?\n/);
  if (lines[0].trim() !== "---") return result;

  let endIdx = -1;
  for (let i = 1; i < lines.length; i++) {
    if (lines[i].trim() === "---" || lines[i].trim() === "...") {
      endIdx = i;
      break;
    }
  }
  if (endIdx < 0) return result;

  let currentKey = "";
  let blockLines = [];
  const flushBlock = () => {
    if (currentKey && blockLines.length) {
      result[currentKey] = blockLines.join(" ").trim();
    }
    currentKey = "";
    blockLines = [];
  };

  for (let i = 1; i < endIdx; i++) {
    const line = lines[i];
    if (currentKey && (/^\s+/.test(line) || line.trim() === "")) {
      blockLines.push(line.trim());
      continue;
    }
    flushBlock();
    const m = line.match(/^([A-Za-z0-9_-]+)\s*:\s*(.*)$/);
    if (!m) continue;
    const key = m[1].toLowerCase();
    let val = m[2].trim();
    if (key !== "name" && key !== "description") continue;
    if (val === ">" || val === "|" || val === ">-" || val === "|-") {
      currentKey = key;
      blockLines = [];
      continue;
    }
    if ((val.startsWith('"') && val.endsWith('"')) || (val.startsWith("'") && val.endsWith("'"))) {
      val = val.slice(1, -1);
    }
    result[key] = val.trim();
  }
  flushBlock();
  return result;
}

export function discoverSkills(rootDir, opts = {}) {
  const baseDir = opts.baseDir || rootDir;
  const maxDepth = opts.maxDepth ?? 8;
  const skipDirs = new Set([".git", "node_modules", "__MACOSX", ".svn", ".hg"]);
  const out = [];

  function walk(dir, depth) {
    if (depth > maxDepth) return;
    const skillFile = joinPath(dir, "SKILL.md");
    let skillStat = null;
    try {
      skillStat = __cap.fsStat(skillFile);
    } catch (_) {}
    if (skillStat && skillStat.exists && skillStat.isFile) {
      let fm = { name: "", description: "" };
      try {
        fm = parseFrontmatter(__cap.fsReadText(skillFile));
      } catch (_) {}
      const name = fm.name || basenamePath(dir) || "skill";
      out.push({
        name,
        description: fm.description || "",
        subpath: relativePath(baseDir, dir),
        dir,
      });
      return;
    }

    let entries;
    try {
      entries = __cap.fsListDir(dir) || [];
    } catch (_) {
      return;
    }
    for (const ent of entries) {
      if (!ent.isDir) continue;
      if (skipDirs.has(ent.name)) continue;
      walk(joinPath(dir, ent.name), depth + 1);
    }
  }

  walk(rootDir, 0);
  out.sort((a, b) => (a.subpath || a.name).localeCompare(b.subpath || b.name));
  return out;
}

function makeCtx(hostInfo) {
  return {
    stagingDir: hostInfo?.stagingDir || "",
    home: hostInfo?.home || "",
    platform: hostInfo?.platform || "",
    pluginId: hostInfo?.pluginId || "",
    locale: hostInfo?.locale || "",
    http: {
      fetch(req) {
        return __cap.httpFetch(typeof req === "string" ? { url: req } : req);
      },
    },
    git: {
      run(args, cwd, env) {
        return __cap.gitRun(args, cwd || "", env || null);
      },
    },
    exec: {
      run(command, args, opts) {
        if (command && typeof command === "object" && !Array.isArray(command)) {
          return __cap.execRun(command);
        }
        const options = opts && typeof opts === "object" ? opts : {};
        return __cap.execRun({
          command: String(command || ""),
          args: Array.isArray(args) ? args : [],
          cwd: options.cwd || "",
          env: options.env || null,
          stdin: options.stdin === undefined || options.stdin === null ? "" : String(options.stdin),
          timeoutMs: Number(options.timeoutMs) || 0,
          maxOutputBytes: Number(options.maxOutputBytes) || 0,
        });
      },
      which(name) {
        return __cap.execFind(String(name || ""));
      },
    },
    archive: {
      extractZip(archivePath, destDir) {
        return __cap.extractZip(archivePath, destDir);
      },
      createZip(srcDir, archivePath) {
        return __cap.createZip(srcDir, archivePath);
      },
    },
    fs: {
      readText: __cap.fsReadText,
      writeText: __cap.fsWriteText,
      listDir: __cap.fsListDir,
      exists: __cap.fsExists,
      copyDir: __cap.fsCopyDir,
      hashDir: __cap.fsHashDir,
      stat: __cap.fsStat,
      mkdir: __cap.fsMkdir,
      remove: __cap.fsRemove,
    },
    secrets: {
      get: __cap.secretGet,
      set: __cap.secretSet,
      delete: __cap.secretDelete,
    },
    agents: {
      scanUnmanaged: __cap.scanUnmanaged,
    },
    skills: {
      discover: discoverSkills,
      parseFrontmatter,
    },
    path: {
      join: joinPath,
      basename: basenamePath,
      dirname: dirnamePath,
      relative: relativePath,
    },
  };
}

export function __describe(def, path = "") {
  if (typeof def === "function") {
    return { $hook: path };
  }
  if (Array.isArray(def)) {
    return def.map((v, i) => __describe(v, path ? `${path}.${i}` : `${i}`));
  }
  if (def !== null && typeof def === "object") {
    const out = {};
    for (const [k, v] of Object.entries(def)) {
      if (v === undefined) continue;
      out[k] = __describe(v, path ? `${path}.${k}` : k);
    }
    return out;
  }
  return def;
}

export function __callAction(def, action, args, hostInfo) {
  const fn = def?.[action];
  if (typeof fn !== "function") {
    throw new TypeError(`source plugin hook "${action}" is not a function`);
  }
  const list = Array.isArray(args) ? args : [];
  if (action === "match") {
    return fn(list[0]);
  }
  return fn(makeCtx(hostInfo), ...list);
}
