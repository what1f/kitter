import { defineSync } from "kitter-sync";

const DEFAULT_GITHUB_CLIENT_ID = "Ov23liKitterSyncApp";
const DEFAULT_SYNC_REPO = "kitter-sync";

function base64Encode(str) {
  const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
  let out = "";
  let i = 0;
  while (i < str.length) {
    const a = str.charCodeAt(i++) & 0xff;
    const hasB = i < str.length;
    const b = hasB ? str.charCodeAt(i++) & 0xff : 0;
    const hasC = i < str.length;
    const c = hasC ? str.charCodeAt(i++) & 0xff : 0;
    const triplet = (a << 16) | (b << 8) | c;
    out += chars[(triplet >> 18) & 63];
    out += chars[(triplet >> 12) & 63];
    out += hasB ? chars[(triplet >> 6) & 63] : "=";
    out += hasC ? chars[triplet & 63] : "=";
  }
  return out;
}

function getConfig(ctx, overrideCfg) {
  const cfg = { ...(ctx.config || {}), ...(overrideCfg || {}) };
  return {
    remoteUrl: String(cfg.remote_url || "").trim(),
    branch: String(cfg.branch || "").trim() || "main",
    clientId: String(cfg.oauth_client_id || ctx.oauthClientId || DEFAULT_GITHUB_CLIENT_ID).trim(),
    apiBase: String(ctx.githubApiBase || "https://api.github.com").replace(/\/+$/, ""),
  };
}

function gitAuthEnv(ctx, remoteUrl, extra) {
  const env = { ...(extra || {}) };
  const token = ctx.secrets.get("token");
  if (token && /^https?:\/\//i.test(remoteUrl)) {
    const header = "Authorization: Basic " + base64Encode(`x-access-token:${token}`);
    env.GIT_CONFIG_COUNT = "1";
    env.GIT_CONFIG_KEY_0 = "http.extraHeader";
    env.GIT_CONFIG_VALUE_0 = header;
  }
  return env;
}

function remoteLabelFromUrl(url) {
  const clean = String(url || "").trim().replace(/\/+$/, "").replace(/\.git$/, "");
  if (!clean) return "";
  const gh = clean.match(/github\.com[:/]([^/]+\/[^/]+)$/i);
  if (gh) return gh[1];
  const parts = clean.split(/[/:]/).filter(Boolean);
  if (parts.length >= 2) return `${parts[parts.length - 2]}/${parts[parts.length - 1]}`;
  return parts[0] || clean;
}

function ensureWorkRepo(ctx, remoteUrl, branch) {
  const repoDir = ctx.path.join(ctx.workDir, "repo");
  const gitDir = ctx.path.join(repoDir, ".git");
  const env = gitAuthEnv(ctx, remoteUrl);
  if (!ctx.fs.exists(gitDir)) {
    ctx.fs.mkdir(repoDir);
    const init = ctx.git.run(["init", "-b", branch], repoDir, env);
    if (!init.ok) {
      const initFallback = ctx.git.run(["init"], repoDir, env);
      if (!initFallback.ok) {
        throw new Error(`git init failed: ${(initFallback.stderr || initFallback.stdout).trim()}`);
      }
      ctx.git.run(["symbolic-ref", "HEAD", `refs/heads/${branch}`], repoDir, env);
    }
    ctx.git.run(["remote", "add", "origin", remoteUrl], repoDir, env);
  } else {
    const setUrl = ctx.git.run(["remote", "set-url", "origin", remoteUrl], repoDir, env);
    if (!setUrl.ok) {
      ctx.git.run(["remote", "add", "origin", remoteUrl], repoDir, env);
    }
  }
  return repoDir;
}

function fetchRemoteBranch(ctx, repoDir, remoteUrl, branch) {
  const env = gitAuthEnv(ctx, remoteUrl);
  const ls = ctx.git.run(["ls-remote", "--heads", remoteUrl, branch], repoDir, env);
  if (!ls.ok) {
    throw new Error(`git ls-remote failed: ${(ls.stderr || ls.stdout).trim()}`);
  }
  const hasRemote = ls.stdout.trim().length > 0;
  if (!hasRemote) {
    return { exists: false, sha: "" };
  }
  const f = ctx.git.run(["fetch", "origin", branch], repoDir, env);
  if (!f.ok) {
    throw new Error(`git fetch failed: ${(f.stderr || f.stdout).trim()}`);
  }
  const rev = ctx.git.run(["rev-parse", "FETCH_HEAD"], repoDir, env);
  return { exists: true, sha: rev.ok ? rev.stdout.trim() : "" };
}

function clearNonGitEntries(ctx, dir) {
  if (!ctx.fs.exists(dir)) return;
  const entries = ctx.fs.listDir(dir) || [];
  for (const ent of entries) {
    if (ent.name === ".git") continue;
    ctx.fs.remove(ctx.path.join(dir, ent.name));
  }
}

function copyTreeExcludingGit(ctx, srcDir, dstDir) {
  ctx.fs.mkdir(dstDir);
  const entries = ctx.fs.listDir(srcDir) || [];
  for (const ent of entries) {
    if (ent.name === ".git") continue;
    const s = ctx.path.join(srcDir, ent.name);
    const d = ctx.path.join(dstDir, ent.name);
    if (ent.isDir) {
      ctx.fs.copyDir(s, d);
    } else {
      ctx.fs.writeText(d, ctx.fs.readText(s));
    }
  }
}

function provisionGitHubSyncRepo(ctx, apiBase, token) {
  const headers = {
    Authorization: `Bearer ${token}`,
    Accept: "application/vnd.github+json",
    "User-Agent": "Kitter/2",
  };
  const userResp = ctx.http.fetch({ url: `${apiBase}/user`, headers });
  if (userResp.status < 200 || userResp.status >= 300) {
    throw new Error(`GitHub user lookup failed (HTTP ${userResp.status})`);
  }
  const user = JSON.parse(userResp.body);
  const login = user.login;
  if (!login) throw new Error("GitHub login missing in user response");

  const repoResp = ctx.http.fetch({ url: `${apiBase}/repos/${login}/${DEFAULT_SYNC_REPO}`, headers });
  if (repoResp.status === 200) {
    const repo = JSON.parse(repoResp.body);
    return {
      remoteUrl: repo.clone_url || `https://github.com/${login}/${DEFAULT_SYNC_REPO}.git`,
      branch: repo.default_branch || "main",
      remoteLabel: `${login}/${DEFAULT_SYNC_REPO}`,
    };
  }
  if (repoResp.status !== 404) {
    throw new Error(`GitHub repo check failed (HTTP ${repoResp.status})`);
  }

  const createResp = ctx.http.fetch({
    method: "POST",
    url: `${apiBase}/user/repos`,
    headers: { ...headers, "Content-Type": "application/json" },
    body: JSON.stringify({
      name: DEFAULT_SYNC_REPO,
      private: true,
      description: "Kitter skills backup and sync repository",
      auto_init: false,
    }),
  });
  if (createResp.status < 200 || createResp.status >= 300) {
    throw new Error(`Failed to create private GitHub repo ${DEFAULT_SYNC_REPO} (HTTP ${createResp.status})`);
  }
  const created = JSON.parse(createResp.body);
  return {
    remoteUrl: created.clone_url || `https://github.com/${login}/${DEFAULT_SYNC_REPO}.git`,
    branch: created.default_branch || "main",
    remoteLabel: `${login}/${DEFAULT_SYNC_REPO}`,
  };
}

export default defineSync({
  apiVersion: 1,
  id: "git-sync",
  name: "Git Sync",
  description: {
    en: "Sync and version your skill library using a private GitHub repository or any Git remote.",
    "zh-CN": "通过私有 GitHub 仓库或任意 Git 远端同步并管理技能库版本。",
  },
  icon: "git",
  authMode: "hybrid",
  supportsVersions: true,
  configSchema: [
    {
      key: "remote_url",
      label: { en: "Remote URL", "zh-CN": "仓库地址" },
      placeholder: "https://github.com/user/kitter-sync.git",
      kind: "url",
      required: false,
    },
    {
      key: "branch",
      label: { en: "Branch", "zh-CN": "分支" },
      placeholder: "main",
      kind: "text",
      default: "main",
    },
    {
      key: "token",
      label: { en: "Access Token", "zh-CN": "访问令牌" },
      placeholder: "ghp_...",
      kind: "password",
      secret: true,
    },
  ],

  status(ctx) {
    const cfg = getConfig(ctx);
    if (!cfg.remoteUrl) {
      return { state: "disconnected", remoteLabel: "" };
    }
    return {
      state: "idle",
      remoteLabel: remoteLabelFromUrl(cfg.remoteUrl),
    };
  },

  connect(ctx, inputCfg) {
    const cfg = getConfig(ctx, inputCfg);
    if (!cfg.remoteUrl) {
      throw new Error("remote_url is required to connect Git Sync");
    }
    const env = gitAuthEnv(ctx, cfg.remoteUrl);
    const probe = ctx.git.run(["ls-remote", cfg.remoteUrl], ctx.workDir, env);
    if (!probe.ok) {
      throw new Error(`Cannot access Git remote: ${(probe.stderr || probe.stdout).trim()}`);
    }
    ensureWorkRepo(ctx, cfg.remoteUrl, cfg.branch);
    return {
      remoteLabel: remoteLabelFromUrl(cfg.remoteUrl),
      config: {
        remote_url: cfg.remoteUrl,
        branch: cfg.branch,
      },
    };
  },

  disconnect(ctx) {
    const repoDir = ctx.path.join(ctx.workDir, "repo");
    if (ctx.fs.exists(repoDir)) {
      ctx.fs.remove(repoDir);
    }
    ctx.secrets.delete("token");
    return { ok: true };
  },

  deviceFlowStart(ctx) {
    const cfg = getConfig(ctx);
    const res = ctx.oauth.deviceFlowStart(cfg.clientId, "repo");
    return {
      user_code: res.user_code || "",
      verification_uri: res.verification_uri || "",
      device_code: res.device_code || "",
      expires_in: Number(res.expires_in || 900),
      interval: Number(res.interval || 5),
    };
  },

  deviceFlowPoll(ctx, deviceCode) {
    const cfg = getConfig(ctx);
    const res = ctx.oauth.deviceFlowPoll(cfg.clientId, String(deviceCode || ""));
    if (res.error) {
      if (res.error === "authorization_pending" || res.error === "slow_down") {
        return { status: "pending", error: res.error };
      }
      return { status: "error", error: res.error_description || res.error };
    }
    const token = String(res.access_token || "").trim();
    if (!token) {
      return { status: "pending" };
    }
    ctx.secrets.set("token", token);
    const provisioned = provisionGitHubSyncRepo(ctx, cfg.apiBase, token);
    ensureWorkRepo(ctx, provisioned.remoteUrl, provisioned.branch);
    return {
      status: "complete",
      remoteLabel: provisioned.remoteLabel,
      config: {
        remote_url: provisioned.remoteUrl,
        branch: provisioned.branch,
      },
    };
  },

  pull(ctx, stagingDir) {
    const cfg = getConfig(ctx);
    if (!cfg.remoteUrl) {
      throw new Error("Git Sync is not connected");
    }
    const repoDir = ensureWorkRepo(ctx, cfg.remoteUrl, cfg.branch);
    const fetched = fetchRemoteBranch(ctx, repoDir, cfg.remoteUrl, cfg.branch);
    if (!fetched.exists) {
      return { revision: "", empty: true };
    }
    const co = ctx.git.run(["checkout", "-B", cfg.branch, "FETCH_HEAD"], repoDir);
    if (!co.ok) {
      throw new Error(`git checkout failed: ${(co.stderr || co.stdout).trim()}`);
    }
    copyTreeExcludingGit(ctx, repoDir, stagingDir);
    return { revision: fetched.sha, empty: false };
  },

  push(ctx, bundleDir, meta) {
    const cfg = getConfig(ctx);
    if (!cfg.remoteUrl) {
      throw new Error("Git Sync is not connected");
    }
    const repoDir = ensureWorkRepo(ctx, cfg.remoteUrl, cfg.branch);
    const fetched = fetchRemoteBranch(ctx, repoDir, cfg.remoteUrl, cfg.branch);
    if (fetched.exists) {
      const co = ctx.git.run(["checkout", "-B", cfg.branch, "FETCH_HEAD"], repoDir);
      if (!co.ok) {
        throw new Error(`git checkout failed: ${(co.stderr || co.stdout).trim()}`);
      }
    } else {
      ctx.git.run(["symbolic-ref", "HEAD", `refs/heads/${cfg.branch}`], repoDir);
    }

    clearNonGitEntries(ctx, repoDir);
    copyTreeExcludingGit(ctx, bundleDir, repoDir);

    const add = ctx.git.run(["add", "-A"], repoDir);
    if (!add.ok) {
      throw new Error(`git add failed: ${(add.stderr || add.stdout).trim()}`);
    }
    const st = ctx.git.run(["status", "--porcelain"], repoDir);
    if (st.ok && !st.stdout.trim() && fetched.exists) {
      return { revision: fetched.sha, changed: false };
    }

    const device = (meta && meta.deviceName) || ctx.deviceName || "Kitter";
    const message = (meta && meta.message) || `Sync from ${device}`;
    const env = gitAuthEnv(ctx, cfg.remoteUrl, {
      GIT_AUTHOR_NAME: device,
      GIT_AUTHOR_EMAIL: "sync@kitter.local",
      GIT_COMMITTER_NAME: device,
      GIT_COMMITTER_EMAIL: "sync@kitter.local",
    });

    const commit = ctx.git.run(["commit", "--allow-empty", "-m", message], repoDir, env);
    if (!commit.ok) {
      throw new Error(`git commit failed: ${(commit.stderr || commit.stdout).trim()}`);
    }
    const push = ctx.git.run(["push", "origin", `HEAD:refs/heads/${cfg.branch}`], repoDir, env);
    if (!push.ok) {
      throw new Error(`git push failed: ${(push.stderr || push.stdout).trim()}`);
    }
    const head = ctx.git.run(["rev-parse", "HEAD"], repoDir, env);
    return { revision: head.ok ? head.stdout.trim() : "", changed: true };
  },

  listVersions(ctx) {
    const cfg = getConfig(ctx);
    if (!cfg.remoteUrl) {
      return [];
    }
    const repoDir = ensureWorkRepo(ctx, cfg.remoteUrl, cfg.branch);
    const fetched = fetchRemoteBranch(ctx, repoDir, cfg.remoteUrl, cfg.branch);
    if (!fetched.exists) {
      return [];
    }
    const log = ctx.git.run(
      ["log", "-n", "50", "--format=%H%x1f%s%x1f%an%x1f%ct", "FETCH_HEAD"],
      repoDir
    );
    if (!log.ok || !log.stdout.trim()) {
      return [];
    }
    return log.stdout
      .trim()
      .split(/\r?\n/)
      .filter(Boolean)
      .map((line) => {
        const [id, message, deviceName, ts] = line.split("\x1f");
        return {
          id: id || "",
          message: message || "",
          device_name: deviceName || "",
          created_at: Number(ts || 0),
        };
      });
  },

  restoreVersion(ctx, versionId, stagingDir) {
    const cfg = getConfig(ctx);
    if (!cfg.remoteUrl) {
      throw new Error("Git Sync is not connected");
    }
    const ver = String(versionId || "").trim();
    if (!ver) {
      throw new Error("versionId is required");
    }
    const repoDir = ensureWorkRepo(ctx, cfg.remoteUrl, cfg.branch);
    const fetched = fetchRemoteBranch(ctx, repoDir, cfg.remoteUrl, cfg.branch);
    if (!fetched.exists) {
      throw new Error("Remote sync repository has no versions");
    }
    const archivePath = ctx.path.join(ctx.workDir, "restore.zip");
    const arch = ctx.git.run(["archive", "--format=zip", "-o", archivePath, ver], repoDir);
    if (!arch.ok) {
      throw new Error(`git archive failed for ${ver}: ${(arch.stderr || arch.stdout).trim()}`);
    }
    try {
      ctx.archive.extractZip(archivePath, stagingDir);
    } finally {
      if (ctx.fs.exists(archivePath)) {
        ctx.fs.remove(archivePath);
      }
    }
    return { revision: ver, empty: false };
  },
});
