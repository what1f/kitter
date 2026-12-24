# Releasing Kitter

Update `mygo.json`, the application/CLI version constants, website fallback version, and both changelogs first.

To release a new version without pushing a tag yourself, push a commit to `main` whose **exact subject** is `release: vX.Y.Z` (for example, `release: v2.1.2`). The subject must match the version in `mygo.json`. The workflow checks the changelog, creates a lightweight tag at that commit, builds the existing desktop and CLI packages, and publishes the draft release only after all builds succeed.

Ordinary pushes to main skip the release jobs. For a manually pushed `v*` tag, the existing release workflow continues to work.

If a build fails, rerun the failed jobs or the entire release workflow. An existing tag is accepted only when it references the same commit, and an already published release is not rebuilt by a full workflow rerun. Do not force-move a tag.

The workflow uses the repository's `GITHUB_TOKEN` with contents write permission. Tag creation and release builds run in the same workflow; no additional PAT or GitHub CLI login is required.
