import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { buildFallbackRelease, FALLBACK_VERSION, parseGitHubRelease, type ReleaseInfo } from './lib/release';

export const repo = 'https://github.com/what1f/kitter';
export const download = `${repo}/releases/latest`;
export const pluginDocs = `${repo}/blob/main/docs/agent-plugins.md`;
export const latestReleaseApi = 'https://api.github.com/repos/what1f/kitter/releases/latest';

function readCargoVersion(): string {
  try {
    const text = readFileSync(resolve(process.cwd(), '..', 'Cargo.toml'), 'utf8');
    const match = text.match(/^version\s*=\s*"([^"]+)"/m);
    if (match?.[1]) return match[1];
  } catch {
    // Fall back when built outside repo root.
  }
  return FALLBACK_VERSION;
}

export async function getLatestRelease(): Promise<ReleaseInfo> {
  const fallback = buildFallbackRelease(readCargoVersion());
  try {
    const response = await fetch(latestReleaseApi, {
      headers: { Accept: 'application/vnd.github+json' },
      signal: AbortSignal.timeout(2500),
    });
    if (!response.ok) return fallback;
    return parseGitHubRelease(await response.json()) ?? fallback;
  } catch {
    return fallback;
  }
}
