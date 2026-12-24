import { defineSync } from "kitter-sync";

const INDEX_FILE = "index.json";
const SNAPSHOTS_DIR = "snapshots";
const MAX_SNAPSHOTS = 30;
const MAX_INDEX_WRITE_ATTEMPTS = 5;
const HTTP_TIMEOUT_MS = 60000;
const TRANSFER_TIMEOUT_MS = 180000;
const PROPFIND_BODY =
  '<?xml version="1.0" encoding="utf-8"?>' +
  '<d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>';

// ---------- Pure-JS UTF-8, Base64, MD5 & SHA-256 (sandbox-safe, zero Web API deps) ----------

function utf8Bytes(str) {
  const s = String(str || "");
  const bytes = [];
  for (let i = 0; i < s.length; i++) {
    let cp = s.charCodeAt(i);
    if (cp >= 0xd800 && cp <= 0xdbff && i + 1 < s.length) {
      const next = s.charCodeAt(i + 1);
      if (next >= 0xdc00 && next <= 0xdfff) {
        cp = ((cp - 0xd800) << 10) + (next - 0xdc00) + 0x10000;
        i++;
      }
    }
    if (cp < 0x80) {
      bytes.push(cp);
    } else if (cp < 0x800) {
      bytes.push(0xc0 | (cp >> 6), 0x80 | (cp & 0x3f));
    } else if (cp < 0x10000) {
      bytes.push(0xe0 | (cp >> 12), 0x80 | ((cp >> 6) & 0x3f), 0x80 | (cp & 0x3f));
    } else {
      bytes.push(
        0xf0 | (cp >> 18),
        0x80 | ((cp >> 12) & 0x3f),
        0x80 | ((cp >> 6) & 0x3f),
        0x80 | (cp & 0x3f)
      );
    }
  }
  return bytes;
}

function base64EncodeUTF8(str) {
  const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
  const bytes = utf8Bytes(str);
  let out = "";
  for (let i = 0; i < bytes.length; i += 3) {
    const a = bytes[i];
    const hasB = i + 1 < bytes.length;
    const b = hasB ? bytes[i + 1] : 0;
    const hasC = i + 2 < bytes.length;
    const c = hasC ? bytes[i + 2] : 0;
    const triplet = (a << 16) | (b << 8) | c;
    out += chars[(triplet >> 18) & 63];
    out += chars[(triplet >> 12) & 63];
    out += hasB ? chars[(triplet >> 6) & 63] : "=";
    out += hasC ? chars[triplet & 63] : "=";
  }
  return out;
}

function toHexWordLE(n) {
  let out = "";
  for (let i = 0; i < 4; i++) {
    out += ((n >>> (i * 8)) & 0xff).toString(16).padStart(2, "0");
  }
  return out;
}

function toHexWordBE(n) {
  let out = "";
  for (let i = 3; i >= 0; i--) {
    out += ((n >>> (i * 8)) & 0xff).toString(16).padStart(2, "0");
  }
  return out;
}

function md5Hex(str) {
  const bytes = utf8Bytes(str);
  const bitLen = bytes.length * 8;
  bytes.push(0x80);
  while (bytes.length % 64 !== 56) bytes.push(0);
  const lowBits = bitLen >>> 0;
  const highBits = Math.floor(bitLen / 0x100000000) >>> 0;
  for (let i = 0; i < 4; i++) bytes.push((lowBits >>> (i * 8)) & 0xff);
  for (let i = 0; i < 4; i++) bytes.push((highBits >>> (i * 8)) & 0xff);

  const shifts = [
    7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22,
    5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20,
    4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23,
    6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21,
  ];
  const K = new Array(64);
  for (let i = 0; i < 64; i++) {
    K[i] = Math.floor(Math.abs(Math.sin(i + 1)) * 0x100000000) >>> 0;
  }

  let a0 = 0x67452301;
  let b0 = 0xefcdab89;
  let c0 = 0x98badcfe;
  let d0 = 0x10325476;

  for (let offset = 0; offset < bytes.length; offset += 64) {
    const M = new Array(16);
    for (let j = 0; j < 16; j++) {
      const idx = offset + j * 4;
      M[j] =
        (bytes[idx] |
          (bytes[idx + 1] << 8) |
          (bytes[idx + 2] << 16) |
          (bytes[idx + 3] << 24)) >>>
        0;
    }
    let A = a0;
    let B = b0;
    let C = c0;
    let D = d0;
    for (let i = 0; i < 64; i++) {
      let F;
      let g;
      if (i < 16) {
        F = (B & C) | (~B & D);
        g = i;
      } else if (i < 32) {
        F = (D & B) | (~D & C);
        g = (5 * i + 1) % 16;
      } else if (i < 48) {
        F = B ^ C ^ D;
        g = (3 * i + 5) % 16;
      } else {
        F = C ^ (B | ~D);
        g = (7 * i) % 16;
      }
      const sum = (A + F + K[i] + M[g]) >>> 0;
      const s = shifts[i];
      const rot = ((sum << s) | (sum >>> (32 - s))) >>> 0;
      A = D;
      D = C;
      C = B;
      B = (B + rot) >>> 0;
    }
    a0 = (a0 + A) >>> 0;
    b0 = (b0 + B) >>> 0;
    c0 = (c0 + C) >>> 0;
    d0 = (d0 + D) >>> 0;
  }
  return toHexWordLE(a0) + toHexWordLE(b0) + toHexWordLE(c0) + toHexWordLE(d0);
}

function sha256Hex(str) {
  const K = [
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
    0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
    0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
    0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
    0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
    0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
  ];
  const bytes = utf8Bytes(str);
  const bitLen = bytes.length * 8;
  bytes.push(0x80);
  while (bytes.length % 64 !== 56) bytes.push(0);
  const highBits = Math.floor(bitLen / 0x100000000) >>> 0;
  const lowBits = bitLen >>> 0;
  for (let i = 3; i >= 0; i--) bytes.push((highBits >>> (i * 8)) & 0xff);
  for (let i = 3; i >= 0; i--) bytes.push((lowBits >>> (i * 8)) & 0xff);

  let h0 = 0x6a09e667;
  let h1 = 0xbb67ae85;
  let h2 = 0x3c6ef372;
  let h3 = 0xa54ff53a;
  let h4 = 0x510e527f;
  let h5 = 0x9b05688c;
  let h6 = 0x1f83d9ab;
  let h7 = 0x5be0cd19;

  const W = new Array(64);
  for (let offset = 0; offset < bytes.length; offset += 64) {
    for (let i = 0; i < 16; i++) {
      const idx = offset + i * 4;
      W[i] =
        ((bytes[idx] << 24) |
          (bytes[idx + 1] << 16) |
          (bytes[idx + 2] << 8) |
          bytes[idx + 3]) >>>
        0;
    }
    for (let i = 16; i < 64; i++) {
      const w15 = W[i - 15];
      const w2 = W[i - 2];
      const s0 = ((w15 >>> 7) | (w15 << 25)) ^ ((w15 >>> 18) | (w15 << 14)) ^ (w15 >>> 3);
      const s1 = ((w2 >>> 17) | (w2 << 15)) ^ ((w2 >>> 19) | (w2 << 13)) ^ (w2 >>> 10);
      W[i] = (W[i - 16] + s0 + W[i - 7] + s1) >>> 0;
    }
    let a = h0;
    let b = h1;
    let c = h2;
    let d = h3;
    let e = h4;
    let f = h5;
    let g = h6;
    let h = h7;
    for (let i = 0; i < 64; i++) {
      const S1 = ((e >>> 6) | (e << 26)) ^ ((e >>> 11) | (e << 21)) ^ ((e >>> 25) | (e << 7));
      const ch = (e & f) ^ (~e & g);
      const temp1 = (h + S1 + ch + K[i] + W[i]) >>> 0;
      const S0 = ((a >>> 2) | (a << 30)) ^ ((a >>> 13) | (a << 19)) ^ ((a >>> 22) | (a << 10));
      const maj = (a & b) ^ (a & c) ^ (b & c);
      const temp2 = (S0 + maj) >>> 0;
      h = g;
      g = f;
      f = e;
      e = (d + temp1) >>> 0;
      d = c;
      c = b;
      b = a;
      a = (temp1 + temp2) >>> 0;
    }
    h0 = (h0 + a) >>> 0;
    h1 = (h1 + b) >>> 0;
    h2 = (h2 + c) >>> 0;
    h3 = (h3 + d) >>> 0;
    h4 = (h4 + e) >>> 0;
    h5 = (h5 + f) >>> 0;
    h6 = (h6 + g) >>> 0;
    h7 = (h7 + h) >>> 0;
  }
  return (
    toHexWordBE(h0) +
    toHexWordBE(h1) +
    toHexWordBE(h2) +
    toHexWordBE(h3) +
    toHexWordBE(h4) +
    toHexWordBE(h5) +
    toHexWordBE(h6) +
    toHexWordBE(h7)
  );
}

// ---------- URL, Path & Config Normalization ----------

function parseBool(v) {
  const s = String(v || "").trim().toLowerCase();
  return s === "true" || s === "1" || s === "yes";
}

function parseServerURL(rawUrl) {
  const trimmed = String(rawUrl || "").trim();
  if (!trimmed) return { url: "", embeddedUser: "", embeddedPass: "" };
  const m = trimmed.match(/^(https?):\/\/([^/?#]*)([^?#]*)/i);
  if (!m) {
    throw new Error("WebDAV server URL must start with http:// or https://");
  }
  const scheme = m[1].toLowerCase();
  let authority = m[2];
  let pathPart = m[3] || "";
  let embeddedUser = "";
  let embeddedPass = "";
  const atIdx = authority.lastIndexOf("@");
  if (atIdx >= 0) {
    const userInfo = authority.slice(0, atIdx);
    authority = authority.slice(atIdx + 1);
    const colonIdx = userInfo.indexOf(":");
    if (colonIdx >= 0) {
      embeddedUser = decodeURIComponent(userInfo.slice(0, colonIdx));
      embeddedPass = decodeURIComponent(userInfo.slice(colonIdx + 1));
    } else {
      embeddedUser = decodeURIComponent(userInfo);
    }
  }
  if (!authority) {
    throw new Error("WebDAV server URL is missing host");
  }
  pathPart = pathPart.replace(/\/+$/, "");
  return {
    url: `${scheme}://${authority}${pathPart}`,
    embeddedUser,
    embeddedPass,
  };
}

function normalizeRemotePath(rawPath) {
  const normalized = String(rawPath || "")
    .replace(/\\/g, "/")
    .trim();
  const segs = [];
  for (const seg of normalized.split("/")) {
    const s = seg.trim();
    if (!s || s === ".") continue;
    if (s === "..") {
      throw new Error("remote_path must not contain '..'");
    }
    segs.push(s);
  }
  return segs.join("/");
}

function encodePathSegment(seg) {
  return encodeURIComponent(seg).replace(/[!'()*]/g, (c) => "%" + c.charCodeAt(0).toString(16).toUpperCase());
}

function joinRemoteURL(baseUrl, relPath, trailingSlash) {
  const cleanBase = String(baseUrl || "").replace(/\/+$/, "");
  const segs = String(relPath || "")
    .replace(/\\/g, "/")
    .split("/")
    .filter(Boolean)
    .map(encodePathSegment);
  const full = segs.length > 0 ? `${cleanBase}/${segs.join("/")}` : cleanBase;
  return trailingSlash ? `${full}/` : full;
}

function extractRequestURI(fullUrl) {
  const m = String(fullUrl || "").match(/^https?:\/\/[^/]+(.*)$/i);
  if (!m || !m[1]) return "/";
  return m[1];
}

function buildRemoteLabel(serverUrl, remotePath) {
  const clean = String(serverUrl || "").replace(/^https?:\/\//i, "").replace(/\/+$/, "");
  if (!clean) return "";
  return remotePath ? `${clean}/${remotePath}` : clean;
}

function getConfig(ctx, overrideCfg) {
  const merged = { ...(ctx.config || {}), ...(overrideCfg || {}) };
  const rawUrl = String(merged.server_url || merged.remote_url || "").trim();
  const parsed = rawUrl ? parseServerURL(rawUrl) : { url: "", embeddedUser: "", embeddedPass: "" };
  const remotePath = normalizeRemotePath(
    merged.remote_path !== undefined ? merged.remote_path : "kitter-sync"
  );
  const username = String(merged.username || parsed.embeddedUser || "").trim();
  const insecureTls = parseBool(merged.insecure_tls);
  let password = ctx.secrets.get("password") || "";
  if (!password && parsed.embeddedPass) {
    password = parsed.embeddedPass;
  }
  return {
    serverUrl: parsed.url,
    remotePath,
    username,
    password,
    embeddedPass: parsed.embeddedPass,
    insecureTls,
  };
}

// ---------- HTTP Auth (Basic + RFC 7616/2617 Digest Fallback) ----------

function parseDigestChallenge(header) {
  const raw = String(header || "");
  const idx = raw.toLowerCase().indexOf("digest ");
  if (idx < 0) return null;
  const rest = raw.slice(idx + 7);
  const params = {};
  const re = /([a-zA-Z0-9_-]+)\s*=\s*(?:"((?:[^"\\]|\\.)*)"|([^,\s]+))/g;
  let m;
  while ((m = re.exec(rest)) !== null) {
    params[m[1].toLowerCase()] = m[2] !== undefined ? m[2].replace(/\\(.)/g, "$1") : m[3];
  }
  if (!params.realm || !params.nonce) return null;
  return params;
}

let digestNonceCounter = 0;

function buildDigestHeader(challenge, method, fullUrl, username, password) {
  const uri = extractRequestURI(fullUrl);
  const algRaw = String(challenge.algorithm || "MD5").toUpperCase();
  const isSha256 = algRaw.startsWith("SHA-256");
  const isSess = algRaw.endsWith("-SESS");
  const hashFn = isSha256 ? sha256Hex : md5Hex;

  digestNonceCounter = (digestNonceCounter + 1) % 0xffffffff;
  const nc = digestNonceCounter.toString(16).padStart(8, "0");
  const cnonce = hashFn(`${Date.now()}:${Math.random()}:${nc}`).slice(0, 16);

  let ha1 = hashFn(`${username}:${challenge.realm}:${password}`);
  if (isSess) {
    ha1 = hashFn(`${ha1}:${challenge.nonce}:${cnonce}`);
  }
  const ha2 = hashFn(`${method.toUpperCase()}:${uri}`);

  const qopList = String(challenge.qop || "")
    .split(",")
    .map((x) => x.trim().toLowerCase())
    .filter(Boolean);
  const useAuthQop = qopList.indexOf("auth") >= 0;

  let response;
  if (useAuthQop) {
    response = hashFn(`${ha1}:${challenge.nonce}:${nc}:${cnonce}:auth:${ha2}`);
  } else {
    response = hashFn(`${ha1}:${challenge.nonce}:${ha2}`);
  }

  const esc = (v) => String(v || "").replace(/\\/g, "\\\\").replace(/"/g, '\\"');
  const parts = [
    `username="${esc(username)}"`,
    `realm="${esc(challenge.realm)}"`,
    `nonce="${esc(challenge.nonce)}"`,
    `uri="${esc(uri)}"`,
    `response="${response}"`,
  ];
  if (challenge.algorithm) {
    parts.push(`algorithm=${challenge.algorithm}`);
  }
  if (challenge.opaque) {
    parts.push(`opaque="${esc(challenge.opaque)}"`);
  }
  if (useAuthQop) {
    parts.push(`qop=auth`, `nc=${nc}`, `cnonce="${cnonce}"`);
  }
  return `Digest ${parts.join(", ")}`;
}

function davRequest(ctx, cfg, req) {
  const method = String(req.method || "GET").toUpperCase();
  const baseHeaders = { ...(req.headers || {}) };
  const hasCreds = Boolean(cfg.username || cfg.password);
  if (hasCreds && !baseHeaders.Authorization) {
    baseHeaders.Authorization = "Basic " + base64EncodeUTF8(`${cfg.username}:${cfg.password}`);
  }
  const payload = {
    method,
    url: req.url,
    headers: baseHeaders,
    body: req.body || "",
    bodyFile: req.bodyFile || "",
    saveTo: req.saveTo || "",
    timeoutMs: req.timeoutMs || HTTP_TIMEOUT_MS,
    insecureSkipVerify: Boolean(cfg.insecureTls),
  };
  if (req.followRedirects !== undefined) {
    payload.followRedirects = req.followRedirects;
  }

  let resp = ctx.http.fetch(payload);
  if (resp.status === 401 && hasCreds) {
    const wwwAuth = (resp.headers && resp.headers["www-authenticate"]) || "";
    const digest = parseDigestChallenge(wwwAuth);
    if (digest) {
      const retryHeaders = { ...(req.headers || {}) };
      retryHeaders.Authorization = buildDigestHeader(digest, method, req.url, cfg.username, cfg.password);
      resp = ctx.http.fetch({
        ...payload,
        headers: retryHeaders,
      });
    }
  }
  return resp;
}

function formatHttpError(action, status, body) {
  if (status === 401) {
    return `${action}: authentication failed (HTTP 401) — check username and password`;
  }
  if (status === 403) {
    return `${action}: access denied (HTTP 403) — check WebDAV folder permissions`;
  }
  if (status === 404) {
    return `${action}: remote path not found (HTTP 404)`;
  }
  if (status === 507) {
    return `${action}: insufficient remote storage (HTTP 507)`;
  }
  const snippet = String(body || "").replace(/\s+/g, " ").trim().slice(0, 160);
  return snippet ? `${action}: HTTP ${status} (${snippet})` : `${action}: HTTP ${status}`;
}

// ---------- WebDAV Directory & Index Operations ----------

function probeServer(ctx, cfg) {
  const baseUrl = joinRemoteURL(cfg.serverUrl, "", true);
  let resp = davRequest(ctx, cfg, {
    method: "PROPFIND",
    url: baseUrl,
    headers: {
      Depth: "0",
      "Content-Type": "application/xml; charset=utf-8",
    },
    body: PROPFIND_BODY,
  });
  if (resp.status === 405 || resp.status === 501) {
    resp = davRequest(ctx, cfg, { method: "OPTIONS", url: baseUrl });
  }
  if (resp.status === 401 || resp.status === 403) {
    throw new Error(formatHttpError("WebDAV connect", resp.status, resp.body));
  }
  if (resp.status >= 400 && resp.status !== 404 && resp.status !== 405) {
    throw new Error(formatHttpError("WebDAV probe", resp.status, resp.body));
  }
}

function ensureRemoteDirs(ctx, cfg, relSegments) {
  let acc = "";
  for (const seg of relSegments) {
    acc = acc ? `${acc}/${seg}` : seg;
    const dirUrl = joinRemoteURL(cfg.serverUrl, acc, true);
    let resp = davRequest(ctx, cfg, { method: "MKCOL", url: dirUrl });
    if (resp.status === 201 || resp.status === 200 || resp.status === 204 || resp.status === 405) {
      continue;
    }
    // Some servers (Nginx/Apache/Synology/Alist) return 301/400/403/409 on MKCOL for existing dirs.
    if (resp.status === 301 || resp.status === 302 || resp.status === 400 || resp.status === 403 || resp.status === 409) {
      const check = davRequest(ctx, cfg, {
        method: "PROPFIND",
        url: dirUrl,
        headers: {
          Depth: "0",
          "Content-Type": "application/xml; charset=utf-8",
        },
        body: PROPFIND_BODY,
      });
      if (check.status === 207 || (check.status >= 200 && check.status < 300)) {
        continue;
      }
      if (resp.status === 301 || resp.status === 400) {
        const alt = davRequest(ctx, cfg, {
          method: "MKCOL",
          url: joinRemoteURL(cfg.serverUrl, acc, false),
        });
        if (alt.status === 201 || alt.status === 200 || alt.status === 204 || alt.status === 405) {
          continue;
        }
      }
    }
    throw new Error(formatHttpError(`WebDAV MKCOL /${acc}`, resp.status, resp.body));
  }
}

function remoteRootSegments(cfg, extra) {
  const segs = cfg.remotePath ? cfg.remotePath.split("/").filter(Boolean) : [];
  if (Array.isArray(extra)) {
    for (const s of extra) {
      if (s) segs.push(s);
    }
  }
  return segs;
}

function remoteRelPath(cfg, subPath) {
  if (!cfg.remotePath) return subPath;
  return subPath ? `${cfg.remotePath}/${subPath}` : cfg.remotePath;
}

function readRemoteIndex(ctx, cfg) {
  const url = joinRemoteURL(cfg.serverUrl, remoteRelPath(cfg, INDEX_FILE), false);
  const resp = davRequest(ctx, cfg, {
    method: "GET",
    url,
    headers: { Accept: "application/json", "Cache-Control": "no-cache" },
  });
  if (resp.status === 404) {
    return { exists: false, index: { schema: 1, latest: "", updated_at: 0, snapshots: [] } };
  }
  if (resp.status < 200 || resp.status >= 300) {
    throw new Error(formatHttpError("Read WebDAV sync index", resp.status, resp.body));
  }
  let parsed;
  try {
    parsed = JSON.parse(resp.body || "{}");
  } catch (err) {
    throw new Error(`Invalid WebDAV index.json: ${err && err.message ? err.message : err}`);
  }
  const snapshots = Array.isArray(parsed.snapshots) ? parsed.snapshots : [];
  return {
    exists: true,
    etag: (resp.headers && resp.headers.etag) || "",
    index: {
      schema: Number(parsed.schema || 1),
      latest: String(parsed.latest || ""),
      updated_at: Number(parsed.updated_at || 0),
      snapshots,
    },
  };
}

function isStrongETag(etag) {
  return /^"[\x21\x23-\x7e\x80-\xff]*"$/.test(etag);
}

function indexWriteCondition(remote) {
  if (!remote.exists) return { "If-None-Match": "*" };
  const etag = remote.etag.trim();
  // If-Match uses strong comparison. Without a strong validator there is no safe overwrite.
  if (!isStrongETag(etag)) {
    throw new Error("WebDAV server must provide a strong ETag for index.json to save snapshots safely");
  }
  return { "If-Match": etag };
}

function writeRemoteIndex(ctx, cfg, index, condition) {
  const url = joinRemoteURL(cfg.serverUrl, remoteRelPath(cfg, INDEX_FILE), false);
  const resp = davRequest(ctx, cfg, {
    method: "PUT",
    url,
    headers: { "Content-Type": "application/json; charset=utf-8", ...condition },
    body: JSON.stringify(index, null, 2) + "\n",
  });
  if (resp.status === 412) return false;
  if (resp.status < 200 || resp.status >= 300) {
    throw new Error(formatHttpError("Write WebDAV sync index", resp.status, resp.body));
  }
  return true;
}

function verifyConditionalWrites(ctx, cfg) {
  // Use a disposable sibling of index.json. Never test an overwrite on the real index.
  const name = "kitter-write-check-" + makeSnapshotID() + "-" + makeSnapshotID() + ".json";
  const url = joinRemoteURL(cfg.serverUrl, remoteRelPath(cfg, name), false);
  const original = '{"probe":1}\n';
  const updated = '{"probe":"updated"}\n';
  const overwrite = '{"probe":"must be rejected"}\n';
  const prefix = "WebDAV server cannot safely save snapshots";
  const put = (body, condition) => davRequest(ctx, cfg, {
    method: "PUT", url,
    headers: { "Content-Type": "application/json; charset=utf-8", ...condition },
    body,
  });
  const get = () => davRequest(ctx, cfg, {
    method: "GET", url,
    headers: { Accept: "application/json", "Cache-Control": "no-cache" },
  });
  const ok = (resp) => resp.status >= 200 && resp.status < 300;
  const createOnly = { "If-None-Match": "*" };

  const created = put(original, createOnly);
  if (!ok(created)) {
    throw new Error(formatHttpError(prefix + " (create write-check file)", created.status, created.body));
  }
  try {
    const duplicate = put(overwrite, createOnly);
    if (duplicate.status !== 412) {
      throw new Error(prefix + ": If-None-Match must reject an existing file (expected HTTP 412, got " + duplicate.status + ")");
    }
    const initial = get();
    const etag = ((initial.headers && initial.headers.etag) || "").trim();
    if (!ok(initial) || initial.body !== original || !isStrongETag(etag)) {
      throw new Error(prefix + ": the write-check file must retain its contents and return a strong ETag");
    }
    const match = { "If-Match": etag };
    const changed = put(updated, match);
    if (!ok(changed)) {
      throw new Error(formatHttpError(prefix + " (write with current If-Match)", changed.status, changed.body));
    }
    const stale = put(overwrite, match);
    if (stale.status !== 412) {
      throw new Error(prefix + ": If-Match must reject a stale ETag (expected HTTP 412, got " + stale.status + ")");
    }
    const current = get();
    const currentETag = ((current.headers && current.headers.etag) || "").trim();
    if (!ok(current) || current.body !== updated || !isStrongETag(currentETag) || currentETag === etag) {
      throw new Error(prefix + ": rejecting a stale write must leave the newer contents and ETag intact");
    }
  } finally {
    try {
      davRequest(ctx, cfg, { method: "DELETE", url });
    } catch (_) {
      // Best effort on a disposable file; never mask the verification result.
    }
  }
}

function makeSnapshotID() {
  const d = new Date();
  const pad = (n) => String(n).padStart(2, "0");
  const stamp =
    `${d.getUTCFullYear()}${pad(d.getUTCMonth() + 1)}${pad(d.getUTCDate())}T` +
    `${pad(d.getUTCHours())}${pad(d.getUTCMinutes())}${pad(d.getUTCSeconds())}Z`;
  const rand = Math.floor(Math.random() * 0xffffff)
    .toString(16)
    .padStart(6, "0");
  return `${stamp}-${rand}`;
}

function findSnapshot(index, versionId) {
  const target = String(versionId || "").trim();
  if (!target) return null;
  const list = Array.isArray(index.snapshots) ? index.snapshots : [];
  for (const snap of list) {
    if (snap && snap.id === target) return snap;
  }
  // Support unique prefix lookup (e.g. shortened IDs shown in UI/CLI).
  const matches = list.filter((snap) => snap && typeof snap.id === "string" && snap.id.startsWith(target));
  return matches.length === 1 ? matches[0] : null;
}

function downloadAndExtractSnapshot(ctx, cfg, snap, stagingDir, tempName) {
  const relFile = snap.file || `${SNAPSHOTS_DIR}/${snap.id}.zip`;
  const url = joinRemoteURL(cfg.serverUrl, remoteRelPath(cfg, relFile), false);
  const zipPath = ctx.path.join(ctx.workDir, tempName);
  ctx.fs.mkdir(ctx.workDir);
  try {
    const resp = davRequest(ctx, cfg, {
      method: "GET",
      url,
      saveTo: zipPath,
      timeoutMs: TRANSFER_TIMEOUT_MS,
    });
    if (resp.status < 200 || resp.status >= 300) {
      throw new Error(formatHttpError(`Download snapshot ${snap.id}`, resp.status, resp.body));
    }
    ctx.archive.extractZip(zipPath, stagingDir);
  } finally {
    if (ctx.fs.exists(zipPath)) {
      ctx.fs.remove(zipPath);
    }
  }
}

// ---------- Plugin Definition ----------

export default defineSync({
  apiVersion: 1,
  id: "webdav-sync",
  name: "WebDAV",
  description: {
    en: "Sync and version your skill library via a WebDAV server that supports conditional writes.",
    "zh-CN": "通过支持条件写入的 WebDAV 服务跨设备同步与备份技能库。",
  },
  icon: "cloud",
  authMode: "config",
  supportsVersions: true,
  configSchema: [
    {
      key: "server_url",
      label: { en: "Server URL", "zh-CN": "服务器地址" },
      placeholder: "https://dav.jianguoyun.com/dav/",
      kind: "url",
      required: true,
    },
    {
      key: "remote_path",
      label: { en: "Remote folder", "zh-CN": "远端目录" },
      placeholder: "kitter-sync",
      kind: "text",
      default: "kitter-sync",
      required: false,
    },
    {
      key: "username",
      label: { en: "Username", "zh-CN": "用户名" },
      placeholder: { en: "user@example.com", "zh-CN": "账号或邮箱" },
      kind: "text",
      required: false,
    },
    {
      key: "password",
      label: { en: "Password", "zh-CN": "密码 / 应用密码" },
      placeholder: { en: "App password", "zh-CN": "推荐使用应用专用密码" },
      kind: "password",
      secret: true,
      required: false,
    },
    {
      key: "insecure_tls",
      label: { en: "Allow self-signed TLS", "zh-CN": "允许自签名 HTTPS 证书" },
      kind: "toggle",
      default: "false",
      required: false,
    },
  ],

  status(ctx) {
    const cfg = getConfig(ctx);
    if (!cfg.serverUrl) {
      return { state: "disconnected", remoteLabel: "" };
    }
    return {
      state: "idle",
      remoteLabel: buildRemoteLabel(cfg.serverUrl, cfg.remotePath),
    };
  },

  connect(ctx, inputCfg) {
    const cfg = getConfig(ctx, inputCfg);
    if (!cfg.serverUrl) {
      throw new Error("server_url is required to connect WebDAV");
    }
    if (cfg.embeddedPass && !ctx.secrets.get("password")) {
      ctx.secrets.set("password", cfg.embeddedPass);
    }

    probeServer(ctx, cfg);
    ensureRemoteDirs(ctx, cfg, remoteRootSegments(cfg, [SNAPSHOTS_DIR]));

    return {
      remoteLabel: buildRemoteLabel(cfg.serverUrl, cfg.remotePath),
      config: {
        server_url: cfg.serverUrl,
        remote_path: cfg.remotePath,
        username: cfg.username,
        insecure_tls: cfg.insecureTls ? "true" : "false",
      },
    };
  },

  disconnect(ctx) {
    for (const name of ["pull.zip", "push.zip", "restore.zip"]) {
      const p = ctx.path.join(ctx.workDir, name);
      if (ctx.fs.exists(p)) {
        ctx.fs.remove(p);
      }
    }
    ctx.secrets.delete("password");
    return { ok: true };
  },

  pull(ctx, stagingDir) {
    const cfg = getConfig(ctx);
    if (!cfg.serverUrl) {
      throw new Error("WebDAV sync is not connected");
    }
    const { exists, index } = readRemoteIndex(ctx, cfg);
    if (!exists || !index.latest) {
      return { revision: "", empty: true };
    }
    const snap = findSnapshot(index, index.latest) || index.snapshots[0];
    if (!snap) {
      return { revision: "", empty: true };
    }
    downloadAndExtractSnapshot(ctx, cfg, snap, stagingDir, "pull.zip");
    return { revision: snap.id, empty: false };
  },

  push(ctx, bundleDir, meta) {
    const cfg = getConfig(ctx);
    if (!cfg.serverUrl) {
      throw new Error("WebDAV sync is not connected");
    }

    ensureRemoteDirs(ctx, cfg, remoteRootSegments(cfg, [SNAPSHOTS_DIR]));

    let remote = readRemoteIndex(ctx, cfg);
    let condition = indexWriteCondition(remote);
    verifyConditionalWrites(ctx, cfg);

    const contentHash = ctx.fs.hashDir(bundleDir);
    const device = (meta && meta.deviceName) || ctx.deviceName || "Kitter";
    const message = (meta && meta.message) || `sync from ${device}`;
    const snapId = makeSnapshotID();
    const relFile = `${SNAPSHOTS_DIR}/${snapId}.zip`;
    const zipPath = ctx.path.join(ctx.workDir, "push.zip");

    ctx.fs.mkdir(ctx.workDir);
    try {
      ctx.archive.createZip(bundleDir, zipPath);
      const putUrl = joinRemoteURL(cfg.serverUrl, remoteRelPath(cfg, relFile), false);
      const putResp = davRequest(ctx, cfg, {
        method: "PUT",
        url: putUrl,
        headers: { "Content-Type": "application/zip" },
        bodyFile: zipPath,
        timeoutMs: TRANSFER_TIMEOUT_MS,
      });
      if (putResp.status < 200 || putResp.status >= 300) {
        throw new Error(formatHttpError(`Upload snapshot ${snapId}`, putResp.status, putResp.body));
      }
    } finally {
      if (ctx.fs.exists(zipPath)) {
        ctx.fs.remove(zipPath);
      }
    }

    const nowSec = Math.floor(Date.now() / 1000);
    const entry = {
      id: snapId,
      file: relFile,
      content_hash: contentHash,
      message,
      device_name: device,
      created_at: nowSec,
    };
    // Upload once. On a conflict, merge against the new index, not the stale one.
    let pruned;
    for (let attempt = 0; attempt < MAX_INDEX_WRITE_ATTEMPTS; attempt++) {
      if (attempt > 0) {
        remote = readRemoteIndex(ctx, cfg);
        condition = indexWriteCondition(remote);
      }
      const nextList = [entry, ...remote.index.snapshots.filter((s) => s && s.id !== snapId)];
      if (writeRemoteIndex(ctx, cfg, {
        schema: 1,
        latest: snapId,
        updated_at: Math.floor(Date.now() / 1000),
        snapshots: nextList.slice(0, MAX_SNAPSHOTS),
      }, condition)) {
        pruned = nextList.slice(MAX_SNAPSHOTS);
        break;
      }
    }
    if (!pruned) throw new Error("WebDAV sync index kept changing; try syncing again");

    for (const old of pruned) {
      if (!old) continue;
      const oldRel = old.file || `${SNAPSHOTS_DIR}/${old.id}.zip`;
      try {
        davRequest(ctx, cfg, {
          method: "DELETE",
          url: joinRemoteURL(cfg.serverUrl, remoteRelPath(cfg, oldRel), false),
        });
      } catch (_) {
        // Best-effort pruning; never fail a completed sync.
      }
    }

    return { revision: snapId, changed: true };
  },

  listVersions(ctx) {
    const cfg = getConfig(ctx);
    if (!cfg.serverUrl) {
      return [];
    }
    const { exists, index } = readRemoteIndex(ctx, cfg);
    if (!exists || !Array.isArray(index.snapshots)) {
      return [];
    }
    return index.snapshots.slice(0, 50).map((s) => ({
      id: String(s.id || ""),
      message: String(s.message || ""),
      device_name: String(s.device_name || ""),
      created_at: Number(s.created_at || 0),
    }));
  },

  restoreVersion(ctx, versionId, stagingDir) {
    const cfg = getConfig(ctx);
    if (!cfg.serverUrl) {
      throw new Error("WebDAV sync is not connected");
    }
    const ver = String(versionId || "").trim();
    if (!ver) {
      throw new Error("versionId is required");
    }
    const { exists, index } = readRemoteIndex(ctx, cfg);
    if (!exists || !index.snapshots.length) {
      throw new Error("Remote WebDAV store has no snapshots");
    }
    const snap = findSnapshot(index, ver);
    if (!snap) {
      throw new Error(`Snapshot ${ver} not found on WebDAV server`);
    }
    downloadAndExtractSnapshot(ctx, cfg, snap, stagingDir, "restore.zip");
    return { revision: snap.id, empty: false };
  },
});
