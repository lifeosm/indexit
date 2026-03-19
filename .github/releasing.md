# Releasing indexit

Run commands from the root of `lifeosm/indexit`. Follow the
[ground rules](../AGENTS.md#ground-rules) and the
[hub checks](../AGENTS.md#releasing). See the
[workflow guide](workflows/README.md) for the pipeline, secrets and hooks
and the [docs guide](../docs/README.md#keep-the-release-accurate) for site
conventions.

Each release has a curated note and a signed tag. Stable releases publish
through [Hubs](workflows/README.md#hubs). A candidate (`vX.Y.Z-rcN`) has its
own note and tag. GoReleaser marks it as a prerelease. *Latest*, the tap
and the skill catalog stay on the stable version.

- Prepare the product commits first and `chore(release): prepare vX.Y.Z`
  last. Keep the release messages in `.agents/release/vX.Y.Z/messages/`.
- Run the checks, prepare the note, image and tag annotation, then verify
  publication, upgrade this Mac for a stable release, update the issue
  mirror, board and self-control file, and clean up. Ask the owner about
  scope, wording and changes to acceptance criteria.
- A published release is frozen, including candidates. Keep its tag,
  annotation, image and catalog entry as published. Its note may still get
  pictures or wording that keep it true to the tag. Ship a missed fix in
  the next patch or candidate.
- When stored data, configuration or URLs change, ship migration instructions
  and migrate this Mac. Back up the data directory and configuration first.
  Rewrite the owner's notes that carry old URLs and verify that the running
  service serves photographs at the new URLs. Keep the backup until the
  owner confirms.

## Before you start

`git fetch` and reconcile `main` with `origin/main`, then:

```sh
for w in ci cd.docs tools doctor; do gh run list -w "$w.yml" -b main -L 1; done
gh run list -R octolab/skills -w ci.yml -b main -L 1
make doctor
(cd docs && npm ci)
```

- The latest `ci` and `cd.docs` runs on `main` are green.
- `tools` is green, or fails only on govulncheck advisories in `tools/` that
  have no fixed version (`Fixed in: N/A`): `cd` installs the tools but doesn't
  scan them.
- `doctor` is green: it mints the tap and catalog tokens from the OctoLab
  Releaser App and checks the admission variables with those tokens. If the App, its
  installations, the `OCTOLAB_RELEASER_*` secrets or `doctor.yml` changed
  since its last run, run it again:
  `make workflow-doctor REASON="before vX.Y.Z"` dispatches it on `main` and
  waits for the result; `REASON` is optional.
- `ci` in `octolab/skills` is green. Hubs checks the plugin name against
  the catalog ownership and the publisher verifies `PUB_SKILLS`.
- `make doctor` has no `fail`.

On the candidate commit:

```sh
make verify
make release-config-check
```

GoReleaser is not in the tools module: `make release-config-check` runs the
`goreleaser` on `PATH`.

`make release-config-check` accepts exactly the GoReleaser `brews`
deprecation and nothing else: `brews` ships the CLI and the macOS service as
one Formula. Existing Cask users need the one-time migration documented in
the local image guide. Published changelogs retain their original Cask
commands.

## 1. Changelog

The note covers everything that changed since the last stable release, not
only the issues of the milestone, and a final note after candidates also
counts from that stable tag. Read the whole range before writing:

```sh
base="$(git describe --tags --abbrev=0 --exclude='*-rc*')"
git log --oneline "$base"..HEAD
git diff --stat "$base"..HEAD -- . ':!docs' ':!tools' ':!.github' ':!AGENTS.md'
```

Go through every product change the second command lists: the code, the
dashboard, the agent skill, the release channels, and each dependency the
binary ships with (`go.mod`), whose own release notes say whether users see
a difference: a new Telegram layer in `gotd/td`, for one. Only what users get
goes into the note; tooling, CI, docs and the mirror stay out, however large.

Write `docs/content/changelog/vX.Y.Z.md`; it becomes the GitHub release:

```md
---
title: vX.Y.Z — Slogan.
description: "One sentence on what changed for the user."
date: "YYYY-MM-DD"
---

# vX.Y.Z — Slogan.

Lead paragraph: what the release does, in terms of commands and results.

## A section per user-facing change

- Short, concrete bullets.

[Explore messages →](/guide/telegram/messages/)

**Upgrade:** on macOS, run `brew update` followed by `brew upgrade --formula octolab/tap/indexit`. For a manual installation, use a [vX.Y.Z release archive](https://github.com/lifeosm/indexit/releases/tag/vX.Y.Z). Run `indexit version` to check the installed version.
```

- `date` is the day the release is published, in UTC.
- English; a short slogan ending with a period ("One message, one entry.").
- Only what users get: behavior and Telegram compatibility, no docs, tools or
  CI/CD. Explain jargon in user terms; no comparisons to release candidates.
- Links are site-relative with a trailing slash. Markdown and HTML, no MDX.
- After v0.2.0, end the **Upgrade:** paragraph with
  `If you use the agent skill, [replace it](/guide/agents/#keep-it-in-step) with the new binary’s copy.`
- A release that changes the service also says, in a bullet or the
  **Upgrade:** paragraph, to run `brew services restart octolab/tap/indexit`.

A prerelease note, `vX.Y.Z-rcN.md`, is short and self-contained: what to try,
what to report, and links only to pages that are already on the site, not to
the final note. Add it to `changelog/_meta.js` with `display: 'hidden'` and
give it no card. Of the list below, a prerelease changes only
`skills/indexit/SKILL.md`: the current version elsewhere stays the stable one.

Then, in the same release commit:

- `changelog/_meta.js`: the new entry on top, `'vX.Y.Z': 'vX.Y.Z — Slogan.'`.
- `changelog/index.mdx`: a new card `vX.Y.Z · LATEST`; the previous one
  becomes `· STABLE`.
- `docs/components/home/data.mjs`: a source the release ships becomes `ready`
  with a link to its guide. The home page takes the version from `_meta.js`.
- The current version in `README.md`, `docs/README.md`, both quick starts
  (archive names included) and all guides under `docs/content/guide/`,
  including catalog tags such as `indexit--vX.Y.Z`. In the content table of
  `docs/README.md`, the new note becomes the latest and the previous one
  gets its own row.
- `skills/indexit/SKILL.md`: `metadata.version` is the tag without `v`;
  `tool-version-range`, the `compatibility` line and the ranges in the skill's
  text become `>=0.Y.Z <0.(Y+1).0` before 1.0, `>=X.Y.Z <(X+1).0.0` after,
  and the exact tag without `v` for a prerelease, such as `=0.3.0-rc1`.
  `make release-check` rejects another version, `go test ./skills` mismatched
  ranges.

```sh
grep -rn 'X\.Y\.W' README.md docs/README.md docs/content docs/public skills  # only old notes, cards and "since" facts may remain
go test ./skills
node .github/scripts/release.mjs render vX.Y.Z --site-url https://indexit.octolab.org/ --out "$(mktemp -d)/notes.md"
(cd docs && TARGET=static SITE_URL=https://indexit.octolab.org/ npx next build)
```

Check the sidebar: All releases first, then version groups with the new note;
no prerelease note in it.

## 2. Social preview image

`docs/public/thumb.png` is the shared card for the site and Hugs. Keep it
version-neutral, 1200×630 and at most 2 MiB. Update it when the site's visual
identity or slogan changes.

## 3. Tag annotation

Follow the previous tag, `git tag -l --format='%(contents)' vX.Y.W`:

```text
vX.Y.Z — Slogan.

One or two sentences on what the release does, wrapped
at 72 columns.

- lowercase imperative bullets without trailing periods

Release notes: docs/content/changelog/vX.Y.Z.md
```

Same scope as the note. Write it to `.agents/release/vX.Y.Z/annotation.txt`:
`.agents/` is not tracked, so it never reaches a commit.

## 4. Tag, check, push

For a prerelease, record the stable channels first:

```sh
gh release view --json tagName -q .tagName
gh api repos/octolab/homebrew-tap/contents/Formula/indexit.rb -q .sha
```

After the owner commits, verify HEAD and hand over this command for the
owner to run on the release commit.

```sh
git tag -s vX.Y.Z -F .agents/release/vX.Y.Z/annotation.txt && git tag -v vX.Y.Z && make release-check TAG=vX.Y.Z && git push --atomic origin main vX.Y.Z
```

Run it on `main` with the release commit checked out: `make release-check`
checks the tag against the branch you are about to push, as the `pre-push`
hook does, together with tidy modules and the GoReleaser config.

`git tag -v` must report a good signature from a key GitHub knows for your
email: `cd` checks that GitHub verifies the tag before anything is published,
and the catalog publishes only from a verified tag.

If the push lock is set (`remote.origin.pushurl` is `no_push`), lift it for
this push only and set it again afterwards.

Never push the tag separately. A tag pushed by mistake can be deleted only
before the GitHub release exists; after that, ship the next patch.

## 5. After the push

The agent runs this section by itself once the push is done, the upgrade of
this Mac included, and reports what it saw.

```sh
gh run watch --exit-status "$(gh run list -w cd.yml -c "$(git rev-parse 'vX.Y.Z^{commit}')" -L 1 --json databaseId -q '.[0].databaseId')"
gh release view vX.Y.Z --json name,isPrerelease,assets -q '.name, .isPrerelease, .assets[].name'
gh api repos/octolab/homebrew-tap/commits/main -q '.commit.verification.verified, .commit.message'
gh api repos/octolab/skills/commits/indexit--vX.Y.Z -q '.commit.verification.verified, .commit.message'
gh run list -R octolab/skills -w ci.install.yml -b indexit--vX.Y.Z -L 1
```

- `cd` is green; for a prerelease, the Hubs workflow is skipped. If `gh run watch`
  says the run is not found, `cd` hasn't started yet: run the line again.
- The release has the note's title and body, four archives and
  `checksums.txt`.
- A stable release: the Formula commit for vX.Y.Z in the tap is verified,
  signed as the App.
- A prerelease: `isPrerelease` is `true`,
  `gh release view --json tagName -q .tagName` still names the previous stable
  release, and the Formula has the recorded `sha`.
- On the first Formula release, retire `Casks/indexit.rb` in `octolab/homebrew-tap`
  as a separate reviewed maintainer change, after the Formula is available.
  GoReleaser creates the Formula but does not delete the old Cask.
- A stable release only: the catalog tag `indexit--vX.Y.Z` points at a
  verified commit, and `ci (install)` there is green for that tag.
- `brew update && brew upgrade --formula octolab/tap/indexit && indexit version`
  shows vX.Y.Z.
- A stable release only: the catalog plugins are updated, then
  `indexit skill status --agent claude-code,codex --exact` passes:

  ```sh
  claude plugin marketplace update octolab && claude plugin update indexit@octolab
  codex plugin marketplace upgrade octolab && codex plugin add indexit@octolab
  ```

  The skill comes from the catalog, not from `indexit skill install`; `ci`
  checks that install on every change. A copy that `status` reports next to
  the plugin is a leftover: remove it, the agent would load both.
- The site shows the new changelog page and release band once `cd.docs`
  finishes for the release commit.
- On this Mac: `brew services restart octolab/tap/indexit` (or `start` when it
  was stopped), `/` answers, and the change of the release works with the
  installed binary. The photographs of the owner's notes are saved already,
  so they are served without Telegram: note the line count of
  `$(brew --prefix)/var/log/indexit.log`, request a few photographs with
  `curl -fsS -o /dev/null -w '%{http_code}\n' <URL>`, each answers `200`,
  and the lines added since have no `telegram: connecting`. A browser may
  show its cached copy without asking the service.
- Criteria ticked by the release commit go to GitHub
  (`maintainer.py sync --only <N> --yes`); the server fields it brings back
  and the board moves are the next `chore(project): sync the issue mirror`
  commit.
- What the owner has to see himself, such as a note in Obsidian or the
  dashboard in a browser, goes to
  [.github/self-control.md](self-control.md).

## When `cd` fails

- **Before the GitHub release exists** (the tag checks, tests or the build;
  `gh release view vX.Y.Z` finds no release): nothing is published. Delete
  the tag with `git push --delete origin vX.Y.Z && git tag -d vX.Y.Z`, fix the
  cause on `main` or in your signing setup, and go back to step 4.
- **A prerelease reached a stable channel** (*Latest* or the tap changed):
  restore the previous stable release as *Latest* and the Formula, then
  file an issue before the next candidate.
- **A Hubs job failed after the release was published**: keep the release and
  tag. Retry the failed job from the CD run. See
  [Hubs](workflows/README.md#hubs) for the Formula artifact and manual
  recovery. An existing changelog announcement remains frozen.
- **Other failures after the release exists**: the release stays frozen. Ship
  a correction to the published artifacts in the next patch.

## 6. Self-control and cleanup

[.github/self-control.md](self-control.md) holds the checks that
outlive a session: each item says when to look, what proves it and what to do
if it fails. The agent adds the checks a release leaves open, removes an item
once it is proven or filed as an issue, and keeps the follow-ups that still
need one. The file is public: no private paths, notes, secrets or names of
agent sessions. Its changes go with the commit they belong to, or with the
next `chore(project): sync the issue mirror` commit.

The drafts of a release live in `.agents/release/vX.Y.Z/` (plan, note,
annotation, migration). After the checks of step 5 the agent removes them,
its scratch services, builds and test folders, and any backup the owner has
confirmed.
