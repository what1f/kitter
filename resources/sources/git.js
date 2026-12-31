import { defineSource } from "kitter-source";

const AUTH_HINT = {
  en: "Hint: for private or self-hosted repositories, verify your SSH key or Git credentials for this host (interactive prompts are disabled).",
  "zh-CN": "提示：私有或自建仓库请检查当前主机的 SSH 密钥或 Git 凭据配置（已禁用交互式密码提示）。",
};

const BLOB_URL_INVALID = {
  en: "Invalid blob URL: must point to a file inside the repository",
  "zh-CN": "无效的 blob 链接：必须指向仓库内的具体文件",
};

function pickLocale(locale, table) {
  const loc = String(locale || "").trim().toLowerCase();
  if (loc.startsWith("zh")) {
    return table["zh-CN"] || table.en;
  }
  return table.en;
}

function parseGitHubShorthand(raw) {
  const s = raw.trim();
  if (!s || s.includes("://") || s.startsWith("/") || s.startsWith(".") || s.startsWith("~") || s.startsWith("git@")) {
    return null;
  }
  const atIdx = s.indexOf("@");
  const repoPart = atIdx >= 0 ? s.slice(0, atIdx) : s;
  const skillFilter = atIdx >= 0 ? s.slice(atIdx + 1).trim() : "";
  const parts = repoPart.split("/");
  if (parts.length !== 2) return null;
  const segRe = /^[A-Za-z0-9._-]+$/;
  if (!segRe.test(parts[0]) || !segRe.test(parts[1])) return null;
  return {
    owner: parts[0],
    repo: parts[1].replace(/\.git$/, ""),
    skillFilter,
  };
}

function parseWellKnown(raw) {
  const s = raw.trim();
  let m = s.match(/^(?:https?:\/\/)?skills\.sh\/site\/([^/\s]+)(?:\/([^/\s]+))?\/?$/i);
  if (m) {
    return { domain: m[1], skill: m[2] || "" };
  }
  m = s.match(/^(https?:\/\/[^/\s]+)\/\.well-known\/(?:agent-skills|skills)(?:\/([^/\s]+))?\/?$/i);
  if (m) {
    return { baseUrl: m[1], domain: m[1].replace(/^https?:\/\//i, ""), skill: m[2] || "" };
  }
  return null;
}

function isSafeRelativeSubpath(p) {
  const s = String(p == null ? "" : p);
  if (!s) return false;
  const normalized = s.replace(/\\/g, "/");
  if (normalized.startsWith("/") || /^[A-Za-z]:/.test(normalized)) return false;
  for (const part of normalized.split("/")) {
    if (part === "" || part === "." || part === "..") return false;
  }
  return true;
}

function decodePathSegments(rawPath) {
  const trimmed = String(rawPath == null ? "" : rawPath).replace(/^\/+|\/+$/g, "");
  if (!trimmed) return [];
  const segments = trimmed.split("/");
  const out = [];
  for (const seg of segments) {
    try {
      out.push(decodeURIComponent(seg));
    } catch (_) {
      throw new Error(`Invalid URL encoding in path segment "${seg}"`);
    }
  }
  return out;
}

function decodePathToSafeSubpath(rawPath) {
  const segs = decodePathSegments(rawPath);
  const joined = segs.join("/");
  if (!joined) return "";
  if (!isSafeRelativeSubpath(joined)) {
    throw new Error(`Unsafe subpath in repository URL: "${rawPath}"`);
  }
  return joined;
}

function isSha256OID(s) {
  return typeof s === "string" && s.length === 64 && /^[0-9a-fA-F]+$/.test(s);
}

function isGitOID(s) {
  return typeof s === "string" && (s.length === 40 || s.length === 64) && /^[0-9a-fA-F]+$/.test(s);
}

function looksLikeAuthFailure(text) {
  const t = String(text || "").toLowerCase();
  return /(authentication failed|permission denied|publickey|terminal prompts disabled|could not read username|could not read password|repository not found|access denied|unauthorized|host key verification failed|http basic: access denied|\b401\b|\b403\b|鉴权失败|认证失败|身份验证失败|权限被拒绝|权限不足|无法读取用户名|无法读取密码|终端提示已禁用|未找到仓库|仓库不存在|访问被拒绝|主机密钥验证失败)/.test(
    t,
  );
}

function formatGitError(ctx, prefix, res) {
  const detail = String((res && (res.stderr || res.stdout)) || "").trim();
  let msg = detail ? `${prefix}: ${detail}` : prefix;
  if (looksLikeAuthFailure(detail)) {
    msg += `\n${pickLocale(ctx && ctx.locale, AUTH_HINT)}`;
  }
  return msg;
}

function gitErrorDetail(ctx, res, fallback) {
  const detail = String((res && (res.stderr || res.stdout)) || "").trim();
  let msg = detail || fallback;
  if (looksLikeAuthFailure(detail)) {
    msg += `\n${pickLocale(ctx && ctx.locale, AUTH_HINT)}`;
  }
  return msg;
}

function deriveRepoMetadata(repoUrl) {
  const cleanBase = String(repoUrl || "").trim().replace(/\/+$/, "");
  let webUrl = "";
  let pathPart = "";
  let m;
  if (/^https?:\/\//i.test(cleanBase)) {
    webUrl = cleanBase.replace(/\.git$/i, "");
    pathPart = cleanBase.replace(/^https?:\/\/[^/]*/i, "");
  } else if (/^git@/i.test(cleanBase)) {
    const colon = cleanBase.indexOf(":");
    if (colon > 4) {
      const host = cleanBase.slice(4, colon);
      pathPart = cleanBase.slice(colon + 1);
      webUrl = `https://${host}/${pathPart.replace(/^\/+/, "").replace(/\.git$/i, "")}`;
    }
  } else if ((m = cleanBase.match(/^ssh:\/\/(?:[^@/\s]+@)?([^/:\s]+)(?::(\d+))?(\/.*)?$/i))) {
    const host = m[1];
    const port = m[2] || "";
    pathPart = m[3] || "";
    if (!port || port === "22") {
      webUrl = `https://${host}/${pathPart.replace(/^\/+/, "").replace(/\.git$/i, "")}`;
    }
  } else if (/^file:\/\//i.test(cleanBase)) {
    pathPart = cleanBase.replace(/^file:\/\//i, "");
  } else if (/^git:\/\//i.test(cleanBase)) {
    pathPart = cleanBase.replace(/^git:\/\/[^/]*/i, "");
  } else if (/^[a-z][a-z0-9+.-]*:\/\//i.test(cleanBase)) {
    pathPart = cleanBase.replace(/^[a-z][a-z0-9+.-]*:\/\/[^/]*/i, "");
  } else {
    pathPart = cleanBase;
  }
  const segs = pathPart.replace(/\\/g, "/").split("/").filter(Boolean);
  const last = segs.length ? segs[segs.length - 1] : "";
  const name = last.replace(/\.git$/i, "") || "repository";
  return { webUrl, label: name, defaultGroup: name };
}

function parseRefetchInput(raw) {
  if (!raw.startsWith("{")) return null;
  let obj;
  try {
    obj = JSON.parse(raw);
  } catch (_) {
    return null;
  }
  if (!obj || obj.__kitter_git_refetch !== true) return null;
  const repoUrl = typeof obj.repoUrl === "string" ? obj.repoUrl.trim() : "";
  if (!repoUrl) return null;
  const ref = typeof obj.ref === "string" ? obj.ref.trim() : "";
  const refType = typeof obj.refType === "string" ? obj.refType.trim().toLowerCase() : "";
  const rawObjFmt = typeof obj.objectFormat === "string" ? obj.objectFormat.trim().toLowerCase() : "";
  const objectFormat = rawObjFmt === "sha256" || rawObjFmt === "sha1" ? rawObjFmt : "";
  let subpath = typeof obj.subpath === "string" ? obj.subpath.replace(/^\/+|\/+$/g, "") : "";
  if (subpath && !isSafeRelativeSubpath(subpath)) {
    throw new Error(`Unsafe subpath in refetch payload: "${subpath}"`);
  }
  const derived = deriveRepoMetadata(repoUrl);
  return {
    kind: "git",
    isRefetch: true,
    isRescan: obj.isRescan === true,
    repoUrl,
    webUrl: typeof obj.webUrl === "string" ? obj.webUrl : derived.webUrl,
    label: typeof obj.label === "string" && obj.label ? obj.label : derived.label,
    defaultGroup: typeof obj.defaultGroup === "string" && obj.defaultGroup ? obj.defaultGroup : derived.defaultGroup,
    displayInput: typeof obj.displayInput === "string" ? obj.displayInput : "",
    ref,
    refType,
    objectFormat,
    subpath,
    skillFilter: "",
    isBlob: false,
  };
}

function parseWebTreeUrl(raw) {
  let url = raw.trim();
  let refTypeHint = "";
  const hashIdx = url.indexOf("#");
  if (hashIdx >= 0) url = url.slice(0, hashIdx);
  const qIdx = url.indexOf("?");
  if (qIdx >= 0) {
    const query = url.slice(qIdx + 1);
    url = url.slice(0, qIdx);
    for (const pair of query.split("&")) {
      if (!pair) continue;
      const eq = pair.indexOf("=");
      const key = eq >= 0 ? pair.slice(0, eq) : pair;
      if (key !== "ref_type") continue;
      let val = eq >= 0 ? pair.slice(eq + 1) : "";
      try {
        val = decodeURIComponent(val);
      } catch (_) {}
      val = val.toLowerCase();
      if (val === "heads" || val === "tags") refTypeHint = val;
    }
  }
  url = url.replace(/\/+$/, "");

  let m = url.match(/^https?:\/\/github\.com\/([^/\s]+)\/([^/\s]+?)(?:\.git)?\/(tree|blob)(?:\/(.*))?$/i);
  if (m) {
    const owner = m[1];
    const repo = m[2].replace(/\.git$/i, "");
    const mode = m[3].toLowerCase();
    const tail = m[4] || "";
    if (mode === "tree" && !tail) return null;
    return {
      kind: "git",
      repoUrl: `https://github.com/${owner}/${repo}.git`,
      webUrl: `https://github.com/${owner}/${repo}`,
      label: `${owner}/${repo}`,
      defaultGroup: repo,
      ref: "",
      refType: "",
      subpath: "",
      skillFilter: "",
      isBlob: mode === "blob",
      rawRefAndSubpath: tail,
      refTypeHint,
    };
  }

  m = url.match(/^(https?:\/\/[^/\s]+)\/(.+?)\/-\/(tree|blob)(?:\/(.*))?$/i);
  if (m) {
    const origin = m[1];
    let projectPath = m[2].replace(/^\/+|\/+$/g, "");
    projectPath = projectPath.replace(/\.git$/i, "");
    if (!projectPath) return null;
    const mode = m[3].toLowerCase();
    const tail = m[4] || "";
    if (mode === "tree" && !tail) return null;
    const repoBase = `${origin}/${projectPath}`;
    const segs = projectPath.split("/").filter(Boolean);
    const repoName = segs.length ? segs[segs.length - 1] : "repository";
    return {
      kind: "git",
      repoUrl: `${repoBase}.git`,
      webUrl: repoBase,
      label: projectPath,
      defaultGroup: repoName,
      ref: "",
      refType: "",
      subpath: "",
      skillFilter: "",
      isBlob: mode === "blob",
      rawRefAndSubpath: tail,
      refTypeHint,
    };
  }
  return null;
}

function parseGenericGitInput(s) {
  const hashIdx = s.indexOf("#");
  let base = s;
  let ref = "";
  let skillFilter = "";
  if (hashIdx >= 0) {
    base = s.slice(0, hashIdx);
    const frag = s.slice(hashIdx + 1).trim();
    const atIdx = frag.indexOf("@");
    if (atIdx >= 0) {
      ref = frag.slice(0, atIdx).trim();
      skillFilter = frag.slice(atIdx + 1).trim();
    } else {
      ref = frag;
    }
  }
  const repoUrl = base.trim();
  if (!repoUrl || repoUrl.startsWith("-")) return null;
  if (!(/^(https?:\/\/|ssh:\/\/|git:\/\/|file:\/\/|git@)/i.test(repoUrl) || /\.git$/i.test(repoUrl))) {
    return null;
  }
  if (ref.startsWith("-")) return null;
  const meta = deriveRepoMetadata(repoUrl);
  let refType = "";
  if (ref.startsWith("refs/tags/") && ref.length > "refs/tags/".length) {
    ref = ref.slice("refs/tags/".length);
    refType = "tag";
  } else if (ref.startsWith("refs/heads/") && ref.length > "refs/heads/".length) {
    ref = ref.slice("refs/heads/".length);
    refType = "branch";
  } else if (ref && isGitOID(ref)) {
    refType = "commit";
  }
  return {
    kind: "git",
    repoUrl,
    webUrl: meta.webUrl,
    label: meta.label,
    defaultGroup: meta.defaultGroup,
    ref,
    refType,
    subpath: "",
    skillFilter,
    isBlob: false,
  };
}

function parseInput(raw) {
  const s = raw.trim();
  const refetch = parseRefetchInput(s);
  if (refetch) {
    return refetch;
  }

  const wk = parseWellKnown(s);
  if (wk) {
    return { kind: "wellknown", ...wk };
  }

  let m = s.match(/^(?:https?:\/\/)?skills\.sh\/([^/\s]+)\/([^/\s@]+)(?:\/([^/\s]+)|@([^/\s]+))?\/?$/i);
  if (m) {
    const owner = m[1];
    const repo = m[2].replace(/\.git$/, "");
    return {
      kind: "git",
      repoUrl: `https://github.com/${owner}/${repo}.git`,
      webUrl: `https://github.com/${owner}/${repo}`,
      label: `${owner}/${repo}`,
      defaultGroup: repo,
      ref: "",
      refType: "",
      subpath: "",
      skillFilter: m[3] || m[4] || "",
      isBlob: false,
    };
  }

  const web = parseWebTreeUrl(s);
  if (web) {
    return web;
  }

  const gh = parseGitHubShorthand(s);
  if (gh) {
    return {
      kind: "git",
      repoUrl: `https://github.com/${gh.owner}/${gh.repo}.git`,
      webUrl: `https://github.com/${gh.owner}/${gh.repo}`,
      label: `${gh.owner}/${gh.repo}`,
      defaultGroup: gh.repo,
      ref: "",
      refType: "",
      subpath: "",
      skillFilter: gh.skillFilter,
      isBlob: false,
    };
  }

  const generic = parseGenericGitInput(s);
  if (generic) {
    return generic;
  }

  return null;
}

function fetchWellKnown(ctx, parsed) {
  const origin = parsed.baseUrl || `https://${parsed.domain}`;
  const prefixes = ["/.well-known/agent-skills", "/.well-known/skills"];
  let indexData = null;
  let activePrefix = "";

  for (const prefix of prefixes) {
    const resp = ctx.http.fetch({ url: `${origin}${prefix}/index.json` });
    if (resp.status >= 200 && resp.status < 300) {
      try {
        indexData = JSON.parse(resp.body);
        activePrefix = prefix;
        break;
      } catch (_) {}
    }
  }

  const rawSkills = Array.isArray(indexData?.skills)
    ? indexData.skills
    : Array.isArray(indexData)
      ? indexData
      : [];

  let entries = rawSkills;
  if (parsed.skill) {
    entries = entries.filter((e) => (e.name || e.id || "").toLowerCase() === parsed.skill.toLowerCase());
  }

  if (!entries.length && parsed.skill) {
    for (const prefix of prefixes) {
      const mdUrl = `${origin}${prefix}/${parsed.skill}/SKILL.md`;
      const resp = ctx.http.fetch({ url: mdUrl });
      if (resp.status >= 200 && resp.status < 300 && resp.body) {
        activePrefix = prefix;
        entries = [{ name: parsed.skill, files: ["SKILL.md"] }];
        break;
      }
    }
  }

  if (!entries.length) {
    throw new Error(`No well-known skills found at ${origin}`);
  }

  const candidates = [];
  for (const entry of entries) {
    const name = String(entry.name || entry.id || parsed.skill || "").trim();
    if (!name) continue;
    const skillDir = ctx.path.join(ctx.stagingDir, "wellknown", name);
    ctx.fs.mkdir(skillDir);
    const files = Array.isArray(entry.files) && entry.files.length ? entry.files : ["SKILL.md"];
    for (const rel of files) {
      const cleanRel = String(rel).replace(/^\/+/, "");
      if (!cleanRel || cleanRel.includes("..")) continue;
      const fileUrl = `${origin}${activePrefix}/${name}/${cleanRel}`;
      const resp = ctx.http.fetch({ url: fileUrl });
      if (resp.status >= 200 && resp.status < 300) {
        ctx.fs.writeText(ctx.path.join(skillDir, cleanRel), resp.body);
      }
    }
    const mdPath = ctx.path.join(skillDir, "SKILL.md");
    if (!ctx.fs.exists(mdPath)) continue;
    const fm = ctx.skills.parseFrontmatter(ctx.fs.readText(mdPath));
    const rev = ctx.fs.hashDir(skillDir);
    candidates.push({
      name: fm.name || name,
      description: fm.description || entry.description || "",
      subpath: name,
      dir: skillDir,
      locator: `${origin}${activePrefix}/${name}`,
      revision: rev,
      meta: {
        well_known_url: `${origin}${activePrefix}/${name}/SKILL.md`,
        well_known_origin: origin,
        well_known_prefix: activePrefix,
        skill_slug: name,
      },
    });
  }

  return {
    sourceLabel: parsed.domain,
    defaultGroupName: parsed.domain,
    locator: `${origin}${activePrefix}${parsed.skill ? "/" + parsed.skill : ""}`,
    webUrl: origin,
    candidates,
  };
}

function parseLsRemote(stdout) {
  const heads = new Set();
  const tags = new Set();
  let objectFormat = "";
  for (const line of String(stdout || "").split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const parts = trimmed.split(/\s+/);
    const oid = parts[0] || "";
    const refName = parts[1] || "";
    if (isSha256OID(oid)) {
      objectFormat = "sha256";
    }
    if (!refName) continue;
    if (refName.startsWith("refs/heads/")) {
      heads.add(refName.slice("refs/heads/".length));
    } else if (refName.startsWith("refs/tags/")) {
      if (refName.endsWith("^{}")) continue;
      tags.add(refName.slice("refs/tags/".length));
    }
  }
  return { heads, tags, objectFormat };
}

function longestMatchingRef(candidate, refs) {
  let best = "";
  for (const ref of refs) {
    if (!ref) continue;
    if (candidate === ref || candidate.startsWith(ref + "/")) {
      if (ref.length > best.length) best = ref;
    }
  }
  return best;
}

function splitRefAndSubpath(rawPath, heads, tags, refTypeHint) {
  const candidate = decodePathToSafeSubpath(rawPath);
  if (!candidate) {
    return { ref: "", refType: "", subpath: "" };
  }
  if (refTypeHint === "tags") {
    const matchedTag = longestMatchingRef(candidate, tags);
    if (matchedTag) {
      const rest = candidate === matchedTag ? "" : candidate.slice(matchedTag.length + 1);
      return { ref: matchedTag, refType: "tag", subpath: rest };
    }
  } else if (refTypeHint === "heads") {
    const matchedBranch = longestMatchingRef(candidate, heads);
    if (matchedBranch) {
      const rest = candidate === matchedBranch ? "" : candidate.slice(matchedBranch.length + 1);
      return { ref: matchedBranch, refType: "branch", subpath: rest };
    }
  } else {
    const matchedBranch = longestMatchingRef(candidate, heads);
    const matchedTag = longestMatchingRef(candidate, tags);
    if (matchedBranch || matchedTag) {
      // Pick the globally longest matching ref; break equal-length ties in favor of branch.
      if (matchedTag.length > matchedBranch.length) {
        const rest = candidate === matchedTag ? "" : candidate.slice(matchedTag.length + 1);
        return { ref: matchedTag, refType: "tag", subpath: rest };
      }
      const rest = candidate === matchedBranch ? "" : candidate.slice(matchedBranch.length + 1);
      return { ref: matchedBranch, refType: "branch", subpath: rest };
    }
  }
  const segs = candidate.split("/");
  const first = segs[0] || "";
  const rest = segs.slice(1).join("/");
  if (isGitOID(first)) {
    return { ref: first, refType: "commit", subpath: rest };
  }
  let fallbackType = "";
  if (refTypeHint === "tags") fallbackType = "tag";
  else if (refTypeHint === "heads") fallbackType = "branch";
  return { ref: first, refType: fallbackType, subpath: rest };
}

function parseLsRemoteMap(stdout) {
  const map = new Map();
  for (const line of String(stdout || "").split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const parts = trimmed.split(/\s+/);
    if (parts.length >= 2 && parts[0] && parts[1]) {
      map.set(parts[1], parts[0]);
    }
  }
  return map;
}

function selectRemoteCommit(stdout, ref, refType) {
  const map = parseLsRemoteMap(stdout);
  if (!ref) {
    return map.get("HEAD") || "";
  }
  const headRef = `refs/heads/${ref}`;
  const tagRef = `refs/tags/${ref}`;
  const peeledTagRef = `refs/tags/${ref}^{}`;
  if (refType === "tag") {
    return map.get(peeledTagRef) || map.get(tagRef) || "";
  }
  if (refType === "branch") {
    return map.get(headRef) || "";
  }
  return map.get(headRef) || map.get(peeledTagRef) || map.get(tagRef) || "";
}

function getTreeOID(ctx, repoDir, subpath, fallbackCommit) {
  if (!subpath) return fallbackCommit;
  const norm = subpath.replace(/^\/+|\/+$/g, "");
  const res = ctx.git.run(["rev-parse", `HEAD:${norm}`], repoDir);
  if (res.ok && res.stdout.trim()) {
    return res.stdout.trim();
  }
  return fallbackCommit;
}

function resolveBlobScanRoot(ctx, repoDir, subpath) {
  const repoRoot = String(repoDir).replace(/\\/g, "/").replace(/\/+$/, "");
  const inRepo = (p) => {
    const c = String(p).replace(/\\/g, "/").replace(/\/+$/, "");
    return c === repoRoot || c.startsWith(repoRoot + "/");
  };
  const targetPath = ctx.path.join(repoRoot, subpath);
  let stat = null;
  try {
    stat = ctx.fs.stat(targetPath);
  } catch (_) {}
  if (!stat || !stat.exists) {
    throw new Error(`Subpath "${subpath}" not found in repository`);
  }
  if (!stat.isFile) {
    throw new Error(`${pickLocale(ctx && ctx.locale, BLOB_URL_INVALID)}: "${subpath}"`);
  }
  let probe = ctx.path.dirname(targetPath);
  for (let i = 0; i < 256 && inRepo(probe); i++) {
    let mdStat = null;
    try {
      mdStat = ctx.fs.stat(ctx.path.join(probe, "SKILL.md"));
    } catch (_) {}
    if (mdStat && mdStat.exists && mdStat.isFile) {
      return probe;
    }
    if (String(probe).replace(/\/+$/, "") === repoRoot) break;
    const parent = ctx.path.dirname(probe);
    if (!parent || parent === probe) break;
    probe = parent;
  }
  throw new Error(`No SKILL.md found in enclosing directories for "${subpath}"`);
}

function fetchAndCheckout(ctx, repoDir, repoUrl, refspec, objectFormat) {
  ctx.fs.mkdir(repoDir);
  const initArgs = objectFormat === "sha256" || isSha256OID(refspec) ? ["init", "--object-format=sha256"] : ["init"];
  let res = ctx.git.run(initArgs, repoDir);
  if (!res.ok) throw new Error(formatGitError(ctx, "git init failed", res));
  res = ctx.git.run(["remote", "add", "origin", "--", repoUrl], repoDir);
  if (!res.ok) throw new Error(formatGitError(ctx, "git remote add failed", res));
  res = ctx.git.run(["fetch", "--depth", "1", "--no-tags", "--", "origin", refspec], repoDir);
  if (!res.ok) throw new Error(formatGitError(ctx, "git fetch failed", res));
  res = ctx.git.run(["-c", "core.longpaths=true", "checkout", "--detach", "FETCH_HEAD"], repoDir);
  if (!res.ok) throw new Error(formatGitError(ctx, "git checkout failed", res));
}

function checkoutRepository(ctx, parsed, repoDir) {
  if (parsed.refType === "commit" || (!parsed.refType && isGitOID(parsed.ref))) {
    fetchAndCheckout(ctx, repoDir, parsed.repoUrl, parsed.ref, parsed.objectFormat);
    return;
  }
  // Fetch tags and branches explicitly when refType is known so a deleted ref
  // cannot silently fall back to a same-name ref in the other namespace.
  if (parsed.refType === "tag" && parsed.ref) {
    fetchAndCheckout(ctx, repoDir, parsed.repoUrl, `refs/tags/${parsed.ref}`, parsed.objectFormat);
    return;
  }
  if (parsed.refType === "branch" && parsed.ref) {
    fetchAndCheckout(ctx, repoDir, parsed.repoUrl, `refs/heads/${parsed.ref}`, parsed.objectFormat);
    return;
  }
  const cloneArgs = ["-c", "core.longpaths=true", "clone", "--depth", "1", "--no-tags"];
  if (parsed.ref) {
    cloneArgs.push(`--branch=${parsed.ref}`);
  }
  cloneArgs.push("--", parsed.repoUrl, repoDir);
  const cloneRes = ctx.git.run(cloneArgs, ctx.stagingDir);
  if (!cloneRes.ok) {
    throw new Error(formatGitError(ctx, "git clone failed", cloneRes));
  }
}

export default defineSource({
  apiVersion: 1,
  id: "git",
  name: "Git / skills.sh",
  description: {
    en: "Fetch skills from GitHub, GitLab (including self-hosted), any Git URL, or skills.sh.",
    "zh-CN": "从 GitHub、GitLab（含自建）、任意 Git 仓库或 skills.sh 获取技能。",
  },
  icon: "git",
  input: {
    kind: "address",
    label: {
      en: "Repository or URL",
      "zh-CN": "仓库或链接地址",
    },
    placeholder: {
      en: "owner/repo, GitHub/GitLab URL, or Git URL",
      "zh-CN": "owner/repo、GitHub/GitLab 链接或 Git 仓库地址",
    },
  },
  supportsUpdate: true,

  match(input) {
    const s = String(input || "").trim();
    if (!s || s.startsWith("{")) return false;
    return parseInput(s) !== null;
  },

  fetch(ctx, input) {
    const parsed = parseInput(String(input || ""));
    if (!parsed) {
      throw new Error(`Unsupported Git or skills.sh address: ${input}`);
    }
    if (parsed.kind === "wellknown") {
      return fetchWellKnown(ctx, parsed);
    }

    if (parsed.isBlob && !parsed.rawRefAndSubpath && !parsed.subpath) {
      throw new Error(pickLocale(ctx && ctx.locale, BLOB_URL_INVALID));
    }

    if (parsed.rawRefAndSubpath) {
      const lsRes = ctx.git.run(["ls-remote", "--heads", "--tags", "--", parsed.repoUrl], ctx.stagingDir);
      if (!lsRes.ok) {
        throw new Error(formatGitError(ctx, "git ls-remote failed", lsRes));
      }
      const refs = parseLsRemote(lsRes.stdout);
      const resolved = splitRefAndSubpath(parsed.rawRefAndSubpath, refs.heads, refs.tags, parsed.refTypeHint || "");
      parsed.ref = resolved.ref;
      parsed.refType = resolved.refType;
      parsed.subpath = resolved.subpath;
      if (refs.objectFormat) parsed.objectFormat = refs.objectFormat;
    } else if (parsed.ref && !parsed.refType) {
      const lsRes = ctx.git.run(
        ["ls-remote", "--", parsed.repoUrl, `refs/heads/${parsed.ref}`, `refs/tags/${parsed.ref}`],
        ctx.stagingDir,
      );
      if (!lsRes.ok) {
        throw new Error(formatGitError(ctx, "git ls-remote failed", lsRes));
      }
      const refs = parseLsRemote(lsRes.stdout);
      if (refs.objectFormat) parsed.objectFormat = refs.objectFormat;
      if (refs.heads.has(parsed.ref)) {
        parsed.refType = "branch";
      } else if (refs.tags.has(parsed.ref)) {
        parsed.refType = "tag";
      }
    } else if (parsed.ref && (parsed.refType === "branch" || parsed.refType === "tag") && !parsed.objectFormat) {
      const targetRef = parsed.refType === "tag" ? `refs/tags/${parsed.ref}` : `refs/heads/${parsed.ref}`;
      const lsRes = ctx.git.run(["ls-remote", "--", parsed.repoUrl, targetRef], ctx.stagingDir);
      if (lsRes.ok) {
        const refs = parseLsRemote(lsRes.stdout);
        if (refs.objectFormat) parsed.objectFormat = refs.objectFormat;
      }
    }

    if (parsed.isBlob && !parsed.subpath) {
      throw new Error(pickLocale(ctx && ctx.locale, BLOB_URL_INVALID));
    }

    if (parsed.subpath && !isSafeRelativeSubpath(parsed.subpath)) {
      throw new Error(`Unsafe subpath in repository URL: "${parsed.subpath}"`);
    }

    const repoDir = ctx.path.join(ctx.stagingDir, "repo");
    checkoutRepository(ctx, parsed, repoDir);

    const headRes = ctx.git.run(["rev-parse", "HEAD"], repoDir);
    const commit = headRes.ok ? headRes.stdout.trim() : "";

    let scanRoot = parsed.subpath ? ctx.path.join(repoDir, parsed.subpath) : repoDir;
    if (parsed.isBlob) {
      scanRoot = resolveBlobScanRoot(ctx, repoDir, parsed.subpath);
    }
    if (!ctx.fs.exists(scanRoot)) {
      if (parsed.isRefetch && !parsed.isRescan) {
        return {
          sourceLabel: parsed.label,
          defaultGroupName: parsed.defaultGroup,
          locator: parsed.repoUrl,
          revision: commit,
          webUrl: parsed.webUrl,
          candidates: [],
        };
      }
      throw new Error(`Subpath "${parsed.subpath}" not found in repository`);
    }

    let found = ctx.skills.discover(scanRoot, { baseDir: repoDir });
    if (parsed.skillFilter) {
      const want = parsed.skillFilter.toLowerCase();
      found = found.filter((c) => {
        const base = ctx.path.basename(c.dir).toLowerCase();
        return c.name.toLowerCase() === want || base === want || (c.subpath || "").toLowerCase() === want;
      });
    }

    const isPinnedRef = parsed.refType === "commit" || parsed.refType === "tag" || (!!parsed.ref && isGitOID(parsed.ref));
    const isRescannable = !parsed.skillFilter && !parsed.isBlob && !isPinnedRef && (!parsed.isRefetch || parsed.isRescan);
    const scopeParts = [];
    if (parsed.ref) scopeParts.push(`ref=${encodeURIComponent(parsed.ref)}`);
    if (parsed.subpath) scopeParts.push(`subpath=${encodeURIComponent(parsed.subpath)}`);
    const scope = isRescannable ? scopeParts.join("&") : "";
    const rawInput = String(input || "").trim();
    const derivedDisplay =
      !parsed.isRefetch && rawInput
        ? rawInput
        : parsed.webUrl && parsed.ref && parsed.subpath
          ? `${parsed.webUrl}/tree/${parsed.ref}/${parsed.subpath}`
          : parsed.ref
            ? `${parsed.webUrl || parsed.repoUrl}#${parsed.ref}`
            : parsed.webUrl || parsed.repoUrl;
    const displayInput = isRescannable ? derivedDisplay : "";

    const rescanInput = isRescannable
      ? JSON.stringify({
          __kitter_git_refetch: true,
          isRescan: true,
          repoUrl: parsed.repoUrl,
          webUrl: parsed.webUrl || "",
          label: parsed.label || "",
          defaultGroup: parsed.defaultGroup || "",
          ref: parsed.ref || "",
          refType: parsed.refType || "",
          subpath: parsed.subpath || "",
          objectFormat: parsed.objectFormat || "",
          displayInput,
        })
      : "";

    const byName = new Map();
    for (const skill of found) {
      if (!byName.has(skill.name) || skill.subpath === `skills/${skill.name}`) {
        byName.set(skill.name, skill);
      }
    }

    const candidates = Array.from(byName.values(), (c) => {
      const rev = getTreeOID(ctx, repoDir, c.subpath, commit);
      const meta = {
        repo_url: parsed.repoUrl,
        commit,
      };
      if (parsed.ref) meta.ref = parsed.ref;
      if (parsed.refType) meta.ref_type = parsed.refType;
      if (c.subpath) meta.subpath = c.subpath;
      if (scope) meta.source_scope = scope;
      if (!isRescannable && !parsed.isRefetch) meta.non_rescannable = "true";
      return {
        name: c.name,
        description: c.description,
        subpath: c.subpath,
        dir: c.dir,
        locator: parsed.repoUrl,
        revision: rev,
        meta,
      };
    });

    return {
      sourceLabel: parsed.label,
      defaultGroupName: parsed.defaultGroup,
      locator: parsed.repoUrl,
      scope,
      displayInput: parsed.displayInput || displayInput,
      rescanInput,
      revision: commit,
      webUrl: parsed.webUrl,
      candidates,
    };
  },

  checkUpdate(ctx, skill) {
    const meta = skill.meta || {};
    if (meta.well_known_url) {
      const resp = ctx.http.fetch({ url: meta.well_known_url });
      if (resp.status < 200 || resp.status >= 300) {
        return { status: "error", error: `HTTP ${resp.status}` };
      }
      const tmpDir = ctx.path.join(ctx.stagingDir, "wk-check");
      ctx.fs.mkdir(tmpDir);
      ctx.fs.writeText(ctx.path.join(tmpDir, "SKILL.md"), resp.body);
      const rev = ctx.fs.hashDir(tmpDir);
      if (skill.revision && rev === skill.revision) {
        return { status: "up_to_date", latestRevision: rev };
      }
      return { status: "update_available", latestRevision: rev };
    }

    const repoUrl = meta.repo_url || skill.locator || skill.repository || "";
    if (!repoUrl) {
      return { status: "unsupported" };
    }
    const ref = String(meta.ref || "").trim();
    const refType = String(meta.ref_type || "").trim().toLowerCase();
    if (ref && (refType === "commit" || (!refType && isGitOID(ref)))) {
      return { status: "up_to_date", latestRevision: skill.revision || meta.commit || ref };
    }

    let ls;
    if (!ref) {
      ls = ctx.git.run(["ls-remote", "--", repoUrl, "HEAD"], ctx.stagingDir);
    } else if (refType === "tag") {
      ls = ctx.git.run(
        ["ls-remote", "--", repoUrl, `refs/tags/${ref}`, `refs/tags/${ref}^{}`],
        ctx.stagingDir,
      );
    } else if (refType === "branch") {
      ls = ctx.git.run(["ls-remote", "--", repoUrl, `refs/heads/${ref}`], ctx.stagingDir);
    } else {
      ls = ctx.git.run(
        ["ls-remote", "--", repoUrl, `refs/heads/${ref}`, `refs/tags/${ref}`, `refs/tags/${ref}^{}`],
        ctx.stagingDir,
      );
    }
    if (!ls.ok) {
      return { status: "error", error: gitErrorDetail(ctx, ls, "git ls-remote failed") };
    }
    const remoteCommit = selectRemoteCommit(ls.stdout, ref, refType);
    if (!remoteCommit) {
      return { status: "error", error: "remote ref not found" };
    }

    const savedCommit = meta.commit || skill.revision || "";
    if (savedCommit && remoteCommit === savedCommit) {
      return { status: "up_to_date", latestRevision: skill.revision || remoteCommit, sourceRevision: remoteCommit };
    }

    const subpath = String(meta.subpath || skill.subdir || "").replace(/^\/+|\/+$/g, "");
    if (subpath && !isSafeRelativeSubpath(subpath)) {
      return { status: "error", error: `Unsafe subpath "${subpath}"` };
    }

    let checkDir = ctx.path.join(ctx.stagingDir, "tree-check");
    let checkRef = "";
    if ((refType === "tag" || refType === "branch") && ref) {
      const refspec = refType === "tag" ? `refs/tags/${ref}` : `refs/heads/${ref}`;
      const initArgs = isSha256OID(remoteCommit) ? ["init", "--object-format=sha256"] : ["init"];
      ctx.fs.mkdir(checkDir);
      for (const step of [
        initArgs,
        ["remote", "add", "origin", "--", repoUrl],
        ["fetch", "--depth", "1", "--no-tags", "--", "origin", refspec],
      ]) {
        const stepRes = ctx.git.run(step, checkDir);
        if (!stepRes.ok) {
          return { status: "error", sourceRevision: remoteCommit, error: gitErrorDetail(ctx, stepRes, `git ${step[0]} failed`) };
        }
      }
      checkRef = "FETCH_HEAD";
    } else {
      const cloneArgs = ["clone", "--depth", "1", "--no-checkout"];
      if (ref) cloneArgs.push(`--branch=${ref}`);
      const cloneRes = ctx.git.run([...cloneArgs, "--filter=blob:none", "--", repoUrl, checkDir], ctx.stagingDir);
      if (!cloneRes.ok) {
        // 兼容不支持部分克隆的服务端，换目录重试以避开首次克隆的残留文件。
        checkDir = ctx.path.join(ctx.stagingDir, "tree-check-fallback");
        const retry = ctx.git.run([...cloneArgs, "--", repoUrl, checkDir], ctx.stagingDir);
        if (!retry.ok) {
          return { status: "error", sourceRevision: remoteCommit, error: gitErrorDetail(ctx, retry, "git clone failed") };
        }
      }
      checkRef = "HEAD";
    }

    const skillMdRel = subpath ? `${subpath}/SKILL.md` : "SKILL.md";
    const lsTreeRes = ctx.git.run(["-c", "core.quotePath=false", "ls-tree", checkRef, "--", skillMdRel], checkDir);
    if (!lsTreeRes.ok) {
      return { status: "error", sourceRevision: remoteCommit, error: gitErrorDetail(ctx, lsTreeRes, "git ls-tree failed") };
    }
    const hasSkillMd = lsTreeRes.stdout.split(/\r?\n/).some((line) => {
      const tab = line.indexOf("\t");
      if (tab < 0) return false;
      const metaFields = line.slice(0, tab).trim().split(/\s+/);
      if (metaFields.length < 3) return false;
      const mode = metaFields[0];
      const objType = metaFields[1];
      if ((mode !== "100644" && mode !== "100755") || objType !== "blob") return false;
      return line.slice(tab + 1).replace(/\r$/, "") === skillMdRel;
    });
    if (!hasSkillMd) {
      return {
        status: "error",
        sourceRevision: remoteCommit,
        error: `SKILL.md not found at original location "${skillMdRel}" in ${repoUrl}`,
      };
    }

    if (subpath) {
      const treeRes = ctx.git.run(["rev-parse", `${checkRef}:${subpath}`], checkDir);
      const latestOID = treeRes.ok && treeRes.stdout.trim() ? treeRes.stdout.trim() : remoteCommit;
      if (skill.revision && latestOID === skill.revision) {
        return { status: "up_to_date", latestRevision: latestOID, sourceRevision: remoteCommit };
      }
      return { status: "update_available", latestRevision: latestOID, sourceRevision: remoteCommit };
    }

    return { status: "update_available", latestRevision: remoteCommit, sourceRevision: remoteCommit };
  },
});
