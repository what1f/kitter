import { __native } from "kitter-native";

export function defineAgent(def) {
  return def;
}

export const catalog = {
  xml() {
    return { format: "xml" };
  },
  xmlEscape: __native.xmlEscape,
  truncate: __native.truncate,
  byteLength: __native.byteLength,
};

export const standard = {
  skills({ project = [], user = [], envPaths, ...overrides } = {}) {
    return {
      roots: { project, user, envPaths },
      validate: "agentskills",
      visibility: "frontmatter",
      collision: "firstWins",
      catalog: catalog.xml(),
      ...overrides,
    };
  },
  roots(ctx, { project = [], user = [], envPaths } = {}) {
    return __native.roots({ project, user, envPaths }, ctx);
  },
};

const SCAN_PRESETS = {
  recursive: {
    mode: "recursive",
    includeHidden: false,
    skipNodeModules: true,
    respectIgnoreFiles: false,
    includeRootManifest: true,
  },
  directChildren: {
    mode: "direct_children",
    includeHidden: true,
    skipNodeModules: false,
    respectIgnoreFiles: false,
    includeRootManifest: true,
  },
  providerChildren: {
    mode: "direct_children",
    includeHidden: false,
    skipNodeModules: false,
    respectIgnoreFiles: false,
    includeRootManifest: false,
  },
  dimRecursive: {
    mode: "recursive",
    includeHidden: true,
    skipNodeModules: false,
    respectIgnoreFiles: false,
    includeRootManifest: false,
    maxDepth: 11,
    maxDirectories: 2000,
    maxEntries: 20000,
  },
  piIgnored: {
    mode: "recursive",
    includeHidden: true,
    skipNodeModules: true,
    respectIgnoreFiles: true,
    includeRootManifest: true,
  },
};

function normalizeScan(scan) {
  if (scan === undefined || scan === null) {
    return scan;
  }
  if (typeof scan === "string") {
    const preset = SCAN_PRESETS[scan];
    return preset ? { ...preset } : scan;
  }
  if (typeof scan === "object" && !Array.isArray(scan)) {
    const keys = Object.keys(scan);
    if (
      keys.length === 1 &&
      keys[0] === "recursive" &&
      scan.recursive !== null &&
      typeof scan.recursive === "object" &&
      !Array.isArray(scan.recursive)
    ) {
      return {
        ...SCAN_PRESETS.recursive,
        ...scan.recursive,
      };
    }
  }
  return scan;
}

export function __describe(def, path = "") {
  if (path === "skills.scan") {
    def = normalizeScan(def);
  }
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

export function __callHook(def, path, hasInput, input, ctx) {
  let value = def;
  for (const part of path.split(".")) {
    if (value === null || value === undefined || typeof value !== "object") {
      throw new TypeError(`hook path "${path}" is not resolvable`);
    }
    value = value[part];
  }
  if (typeof value !== "function") {
    throw new TypeError(`hook "${path}" is not a function`);
  }
  return hasInput ? value(input, ctx) : value(ctx);
}
