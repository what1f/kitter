import { __cap } from "kitter-cap";

export function defineSync(def) {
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

function makeCtx(hostInfo) {
  return {
    workDir: hostInfo?.workDir || "",
    config: hostInfo?.config || {},
    deviceName: hostInfo?.deviceName || "",
    home: hostInfo?.home || "",
    platform: hostInfo?.platform || "",
    pluginId: hostInfo?.pluginId || "",
    githubApiBase: hostInfo?.githubApiBase || "",
    oauthClientId: hostInfo?.oauthClientId || "",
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
    oauth: {
      deviceFlowStart: __cap.deviceFlowStart,
      deviceFlowPoll: __cap.deviceFlowPoll,
    },
    path: {
      join: joinPath,
      basename: basenamePath,
      dirname: dirnamePath,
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
    throw new TypeError(`sync plugin hook "${action}" is not a function`);
  }
  const list = Array.isArray(args) ? args : [];
  return fn(makeCtx(hostInfo), ...list);
}
