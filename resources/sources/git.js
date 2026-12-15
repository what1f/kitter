import { defineSource } from "kitter-source";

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

function parseInput(raw) {
  const s = raw.trim();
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
      subpath: "",
      skillFilter: m[3] || m[4] || "",
    };
  }

  m = s.match(/^https?:\/\/github\.com\/([^/\s]+)\/([^/\s]+?)(?:\.git)?\/tree\/([^/\s]+)(?:\/(.+))?\/?$/i);
  if (m) {
    const owner = m[1];
    const repo = m[2];
    return {
      kind: "git",
      repoUrl: `https://github.com/${owner}/${repo}.git`,
      webUrl: `https://github.com/${owner}/${repo}`,
      label: `${owner}/${repo}`,
      defaultGroup: repo,
      ref: m[3],
      subpath: (m[4] || "").replace(/^\/+|\/+$/g, ""),
      skillFilter: "",
    };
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
      subpath: "",
      skillFilter: gh.skillFilter,
    };
  }

  if (/^(https?:\/\/|ssh:\/\/|git:\/\/|file:\/\/|git@)/i.test(s) || s.endsWith(".git")) {
    const clean = s.replace(/\/+$/, "");
    const name = clean.split(/[/:]/).pop().replace(/\.git$/, "") || "repository";
    let webUrl = "";
    if (/^https?:\/\//i.test(clean)) {
      webUrl = clean.replace(/\.git$/, "");
    } else if (clean.startsWith("git@")) {
      const colon = clean.indexOf(":");
      if (colon > 4) {
        webUrl = `https://${clean.slice(4, colon)}/${clean.slice(colon + 1).replace(/\.git$/, "")}`;
      }
    }
    return {
      kind: "git",
      repoUrl: s,
      webUrl,
      label: name,
      defaultGroup: name,
      ref: "",
      subpath: "",
      skillFilter: "",
    };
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

function getTreeOID(ctx, repoDir, subpath, fallbackCommit) {
  if (!subpath) return fallbackCommit;
  const norm = subpath.replace(/^\/+|\/+$/g, "");
  const res = ctx.git.run(["rev-parse", `HEAD:${norm}`], repoDir);
  if (res.ok && res.stdout.trim()) {
    return res.stdout.trim();
  }
  return fallbackCommit;
}

export default defineSource({
  apiVersion: 1,
  id: "git",
  name: "skills.sh / GitHub",
  description: "Fetch skills from GitHub repositories, Git URLs, or skills.sh well-known endpoints.",
  icon: "git",
  input: {
    kind: "address",
    label: "Repository or URL",
    placeholder: "owner/repo, owner/repo@skill, or Git URL",
  },
  supportsUpdate: true,

  match(input) {
    return parseInput(String(input || "")) !== null;
  },

  fetch(ctx, input) {
    const parsed = parseInput(String(input || ""));
    if (!parsed) {
      throw new Error(`Unsupported Git or skills.sh address: ${input}`);
    }
    if (parsed.kind === "wellknown") {
      return fetchWellKnown(ctx, parsed);
    }

    const repoDir = ctx.path.join(ctx.stagingDir, "repo");
    const cloneArgs = ["clone", "--depth", "1"];
    if (parsed.ref) {
      cloneArgs.push("--branch", parsed.ref);
    }
    cloneArgs.push(parsed.repoUrl, repoDir);
    const cloneRes = ctx.git.run(cloneArgs, ctx.stagingDir);
    if (!cloneRes.ok) {
      throw new Error(`git clone failed: ${(cloneRes.stderr || cloneRes.stdout).trim()}`);
    }

    const headRes = ctx.git.run(["rev-parse", "HEAD"], repoDir);
    const commit = headRes.ok ? headRes.stdout.trim() : "";

    const scanRoot = parsed.subpath ? ctx.path.join(repoDir, parsed.subpath) : repoDir;
    if (!ctx.fs.exists(scanRoot)) {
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

    const candidates = found.map((c) => {
      const rev = getTreeOID(ctx, repoDir, c.subpath, commit);
      const meta = {
        repo_url: parsed.repoUrl,
        commit,
      };
      if (parsed.ref) meta.ref = parsed.ref;
      if (c.subpath) meta.subpath = c.subpath;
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
    const ref = meta.ref ? `refs/heads/${meta.ref}` : "HEAD";
    const ls = ctx.git.run(["ls-remote", repoUrl, ref], ctx.stagingDir);
    if (!ls.ok) {
      return { status: "error", error: (ls.stderr || "git ls-remote failed").trim() };
    }
    const firstLine = ls.stdout.trim().split(/\r?\n/)[0] || "";
    const remoteCommit = firstLine.split(/\s+/)[0] || "";
    if (!remoteCommit) {
      return { status: "error", error: "remote ref not found" };
    }

    const savedCommit = meta.commit || skill.revision || "";
    if (savedCommit && remoteCommit === savedCommit) {
      return { status: "up_to_date", latestRevision: skill.revision || remoteCommit };
    }

    const subpath = meta.subpath || skill.subdir || "";
    if (subpath) {
      const checkDir = ctx.path.join(ctx.stagingDir, "tree-check");
      const cloneArgs = ["clone", "--depth", "1", "--filter=blob:none", "--no-checkout"];
      if (meta.ref) cloneArgs.push("--branch", meta.ref);
      cloneArgs.push(repoUrl, checkDir);
      const cloneRes = ctx.git.run(cloneArgs, ctx.stagingDir);
      if (cloneRes.ok) {
        const latestOID = getTreeOID(ctx, checkDir, subpath, remoteCommit);
        if (skill.revision && latestOID === skill.revision) {
          return { status: "up_to_date", latestRevision: latestOID };
        }
        return { status: "update_available", latestRevision: latestOID };
      }
    }

    return { status: "update_available", latestRevision: remoteCommit };
  },
});
