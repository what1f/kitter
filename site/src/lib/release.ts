export type AssetKey = 'macos-arm64' | 'macos-x86_64' | 'windows-x86_64' | 'linux-x86_64';
export type CliKey = 'cli-macos-arm64' | 'cli-macos-x86_64' | 'cli-windows-x86_64' | 'cli-linux-x86_64';

export interface ReleaseInfo {
  tag: string;
  htmlUrl: string;
  assets: Record<AssetKey, string>;
  cliAssets: Record<CliKey, string>;
  sizes: Partial<Record<AssetKey | CliKey, number>>;
}

const REPO = 'https://github.com/what1f/kitter';
export const FALLBACK_VERSION = '2.1.0';

export function cliKeyFor(asset: AssetKey): CliKey {
  return `cli-${asset}`;
}

export function buildFallbackRelease(version = FALLBACK_VERSION): ReleaseInfo {
  const tag = version.startsWith('v') ? version : `v${version}`;
  const clean = tag.slice(1);
  return {
    tag,
    htmlUrl: `${REPO}/releases/tag/${tag}`,
    assets: {
      'macos-arm64': `${REPO}/releases/download/${tag}/kitter-${clean}-arm64.dmg`,
      'macos-x86_64': `${REPO}/releases/download/${tag}/kitter-${clean}-amd64.dmg`,
      'windows-x86_64': `${REPO}/releases/download/${tag}/kitter-setup-${clean}-amd64.exe`,
      'linux-x86_64': `${REPO}/releases/download/${tag}/kitter-${clean}-linux-amd64.tar.gz`,
    },
    cliAssets: {
      'cli-macos-arm64': `${REPO}/releases/download/${tag}/Kitter-${clean}-cli-macos-arm64.tar.gz`,
      'cli-macos-x86_64': `${REPO}/releases/download/${tag}/Kitter-${clean}-cli-macos-x86_64.tar.gz`,
      'cli-windows-x86_64': `${REPO}/releases/download/${tag}/Kitter-${clean}-cli-windows-x86_64.zip`,
      'cli-linux-x86_64': `${REPO}/releases/download/${tag}/Kitter-${clean}-cli-linux-x86_64.tar.gz`,
    },
    sizes: {},
  };
}

const DESKTOP_PATTERNS: [AssetKey, RegExp][] = [
  ['macos-arm64', /^(?:kitter-.*-arm64|Kitter-.*-macos-arm64)\.dmg$/],
  ['macos-x86_64', /^(?:kitter-.*-amd64|Kitter-.*-macos-x86_64)\.dmg$/],
  ['windows-x86_64', /^(?:kitter-setup-.*-amd64|Kitter-.*-desktop-windows-x86_64)\.exe$/],
  ['linux-x86_64', /^(?:kitter-.*-linux-amd64|Kitter-.*-desktop-linux-x86_64)\.tar\.gz$/],
];

const CLI_PATTERNS: [CliKey, RegExp][] = [
  ['cli-macos-arm64', /^Kitter-.*-cli-macos-arm64\.tar\.gz$/],
  ['cli-macos-x86_64', /^Kitter-.*-cli-macos-x86_64\.tar\.gz$/],
  ['cli-windows-x86_64', /^Kitter-.*-cli-windows-x86_64\.zip$/],
  ['cli-linux-x86_64', /^Kitter-.*-cli-linux-x86_64\.tar\.gz$/],
];

export function parseGitHubRelease(payload: unknown): ReleaseInfo | null {
  if (!payload || typeof payload !== 'object') return null;
  const data = payload as { tag_name?: unknown; html_url?: unknown; assets?: unknown };
  if (typeof data.tag_name !== 'string' || !data.tag_name.trim() || !Array.isArray(data.assets)) return null;

  const tag = data.tag_name.trim();
  const base = buildFallbackRelease(tag);
  const assets: Record<AssetKey, string> = { ...base.assets };
  const cliAssets: Record<CliKey, string> = { ...base.cliAssets };
  const sizes: Partial<Record<AssetKey | CliKey, number>> = {};
  let matched = 0;

  for (const item of data.assets) {
    if (!item || typeof item !== 'object') continue;
    const { name, browser_download_url, size } = item as {
      name?: unknown;
      browser_download_url?: unknown;
      size?: unknown;
    };
    if (typeof name !== 'string' || typeof browser_download_url !== 'string') continue;

    for (const [key, pattern] of DESKTOP_PATTERNS) {
      if (pattern.test(name)) {
        assets[key] = browser_download_url;
        if (typeof size === 'number' && size > 0) sizes[key] = size;
        matched += 1;
      }
    }
    for (const [key, pattern] of CLI_PATTERNS) {
      if (pattern.test(name)) {
        cliAssets[key] = browser_download_url;
        if (typeof size === 'number' && size > 0) sizes[key] = size;
      }
    }
  }

  if (matched === 0) return null;
  return {
    tag,
    htmlUrl: typeof data.html_url === 'string' && data.html_url ? data.html_url : `${REPO}/releases/tag/${tag}`,
    assets,
    cliAssets,
    sizes,
  };
}
