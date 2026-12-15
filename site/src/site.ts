import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { buildFallbackRelease, FALLBACK_VERSION, parseGitHubRelease, type ReleaseInfo } from './lib/release';

export const repo = 'https://github.com/what1f/kitter';
export const download = `${repo}/releases/latest`;
export const pluginDocs = `${repo}/blob/main/docs/agent-plugins.md`;
export const latestReleaseApi = 'https://api.github.com/repos/what1f/kitter/releases/latest';

function readAppVersion(): string {
  try {
    const raw = JSON.parse(readFileSync(resolve(process.cwd(), '..', 'mygo.json'), 'utf8')) as { version?: unknown };
    if (typeof raw.version === 'string' && raw.version.trim()) return raw.version.trim();
  } catch {
    // Fall back when built outside repo root.
  }
  return FALLBACK_VERSION;
}

export async function getLatestRelease(): Promise<ReleaseInfo> {
  const fallback = buildFallbackRelease(readAppVersion());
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
