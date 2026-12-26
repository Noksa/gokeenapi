---
inclusion: manual
---

# Release Procedure

Use when the user asks to create a release, cut a new version, or publish changes.

CI workflow conventions: `github-actions-workflow.md`. Local checks: `tech.md`.

## Versioning

- Patch (`v1.x.Y+1`): bug fixes, docs, non-breaking additions (new commands, new flags)
- Minor (`v1.X+1.0`): significant new feature sets or API changes
- Never bump manually — determine from commits since last tag

## Step 1 — Review the exact release commit

Fetch `main`, identify the previous published release, and review the full
commit range and diff through the commit you intend to tag.

```bash
git fetch origin main
gh release list --exclude-drafts --limit 3
git log <previous-tag>..<release-sha> --oneline
git diff --stat <previous-tag>..<release-sha>
gh run list --workflow=ci.yml --branch main --commit <release-sha> --limit 1
gh run watch <ci-run-id> --exit-status
```

CI must pass on that exact `main` commit, including the Trivy security check.

## Step 2 — Prepare and verify the release draft

**Required before pushing any release tag.** Create or update the GitHub
release draft for the version. Its target must be the exact commit SHA to tag,
and its notes must cover all changes shipping since the previous release.
If the release SHA changes, review the range again and refresh both the
draft target and its notes. Review the saved draft against that range before
pushing the tag.

Write the notes to a temporary file and pass it with `--notes-file`.

```bash
# Create a draft for a new version.
gh release create <version> --draft --target <release-sha> --title <version> --notes-file <notes-file>

# Refresh a draft that already exists.
gh release edit <version> --draft --target <release-sha> --title <version> --notes-file <notes-file>

gh release view <version> --json tagName,isDraft,targetCommitish,body
```

Fetch the previous release notes as style reference:
```bash
gh release view <last-tag> --json body --jq '.body'
```

Follow the same structure:
```markdown
## 🚀 New Features

### <Feature name> (`<command>`, `<alias>`)
<Short description. What it does, when to use it.>

\```shell
# Usage example
\```

**Requirements:** <if any>

## 🐛 Bug Fixes

- **<Component>** — <what was fixed>

## 💥 Breaking Changes
None.   ← or describe them

--------
Full Changelog: https://github.com/Noksa/gokeenapi/compare/<prev-tag>...<new-tag>
```

Rules:
- Only include sections that have content — omit empty ones
- New commands always get their own `###` subsection with aliases and a shell example
- Bug fixes are bullet points: `- **Component** — description`
- Breaking changes: list them explicitly or write `None.`

## Step 3 — Push the tag

Push only after the CI and draft checks above pass.

```bash
git tag <version> <release-sha>
git push origin refs/tags/<version>
```

The `v*` tag triggers `.github/workflows/release.yml`. It validates the draft,
builds the six binary archives with Go 1.26 and pushes the multi-arch Docker
image. Once the archives are built and the image push succeeds, it uploads the
archives to the verified draft and publishes it with its prepared notes.

**Docker tags produced per release:**

| Tag | Example | When |
|-----|---------|------|
| `stable` | `noksa/gokeenapi:stable` | Every non-prerelease tag |
| `X.Y.Z` | `noksa/gokeenapi:1.7.1` | Every stable tag |
| `X.Y` | `noksa/gokeenapi:1.7` | Every stable tag |

Prerelease tags such as `v1.7.2-beta.1` produce only the full version tag.

## Step 4 — Verify publication

```bash
gh run list --workflow=release.yml --commit <release-sha> --limit 1
gh run watch <release-run-id> --exit-status
gh release view <version> --json isDraft,body,assets
docker buildx imagetools inspect noksa/gokeenapi:<image-version>
```

Check that the published release has the prepared notes and all six archives,
and that the image contains both `linux/amd64` and `linux/arm64`.

## Checklist

- [ ] `make lint` and `make test` pass locally.
- [ ] CI is green on the exact `main` commit selected for this release.
- [ ] Before pushing the tag, verify the draft version, exact target SHA, and notes covering the full release range.
- [ ] Push the tag for the verified SHA and wait for the release workflow.
- [ ] Verify the published notes, six archives, and both Docker image platforms.
