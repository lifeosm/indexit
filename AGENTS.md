# Agent guide

## Features

A larger feature goes from its issue to the code to the user guide.

- **The issue comes first.** Before you implement it, its issue in
  `.github/issues/IDX-N.md` states the expected behavior, the limits and the
  acceptance criteria. When the requirements change, update the issue before
  the code. The issue sets the requirements: don't rewrite it to fit a defect
  or a limit of the implementation.
- **The guide finishes it.** A feature is done when `docs/content/` describes
  it for users: what it does, how to use it, and an example of the result.
  Update the command's page or add one; mention only the flags and limits
  needed to use it, and check the examples against the code and `--help`. The
  guide changes in the product commit ([ground rules](#ground-rules)); what a
  guide may claim is in
  [docs/README.md](docs/README.md#keep-the-release-accurate).
- A guide stands on its own: no development history, implementation plans,
  test reports, internals or promises of unreleased behavior.

## Local services

`indexit` is a local service. It listens on loopback only, on `127.0.0.1` and
`::1`, and answers at `http://indexit.localhost:17840/`; `brew services` runs it
as the user, without root.

## Issues and the board

The issues are mirrored in `.github/issues/` and laid out on the board
`.github/roadmap/IDX-P1.md` by the `projects:maintainer` skill. The board
lives only in that file, with no project on GitHub. Its columns
are the standard ones: Backlog, Todo, In progress, Idle, Done and Won't do;
the rule under each says which `state` and `stateReason` it takes, and
`maintainer.py lint` checks them.

- A new issue goes to Backlog, or to Todo once it is picked for the near
  work.
- Taking an issue into work moves its card to In progress; a pause or a block
  moves it to Idle.
- A closed issue moves to Done when completed and to Won't do when not
  planned.
- A new card is `maintainer.py boards add IDX-P1 --column "<column>"
  --cards IDX-<n> --yes`. `add` refuses a card already on the board, so a
  move cuts the card's line from its column and puts it at the end of the
  new one, ticked (`- [x]`) once the issue is closed. Either edits only the
  board file, `maintainer.py lint` checks it, and it is staged with the
  commit that changes the issue's state, or with the next
  `chore(project): sync the issue mirror`.

## Releasing

<!-- hub:presentation v1 -->
### How the hubs present this project

The OctoLab hubs (Go modules, skills, the Homebrew tap, install scripts) build this project's card from what this repository publishes. Nothing is written by hand in the hubs, so keep these in order.

Once:

- **Repository description** — one line, `<emoji> <what it is>.` Every hub shows it.
- **Website** — the https address of the project's site, if it has one.
- **Topics** — declare the axes with topics of the form `<axis>--<value>`: one `kind--<kind>` (a template repository needs none: the Template flag says it), one `theme--<theme>`, at most one `family--<family>`, optionally one `series--<slug>` within that family, and `status--<status>` when the project is not active. An archived project is declared by the Archived flag. The prefixes `kind--`, `theme--`, `family--`, `series--`, `status--` are reserved. Values are open; the ones in use today are:
  - kinds: `cli`, `app`, `action`, `service`, `library`, `research`, `catalog`, `template`, `site`
  - themes: `agents`, `dev-workflow`, `knowledge`, `productivity`, `go-toolkit`, `platform`
  - families: `octolab`, `tact`, `sparkle`, `hugs`, `lifeos`
  - statuses: `experimental`, `legacy`
- **Project guides** — `.github/hugs.json` may hold `{"guides":{"human":"docs/","agent":"docs/agents/"}}`. Supply either path or both, relative to the HTTPS website. Remove or adapt this file when creating a project from a template. Activate guides or series only once every target showcase accepts them.
- **README** — open it with `# Name` and a paragraph about the project before the first subheading. The hubs take the title from that heading and the description from that paragraph. For them to get both: the heading is a `#` line, not `<h1>` and not an underlined title, and not a generic word (`Tool`, `Service`, `Module`, `Library`, `Template`, `Project`); the paragraph stands outside a quote, is not set wholly in bold or italics, and is at most 400 characters. A quote, badges and a bold line in the header are fine, but none of them becomes the description.
- **`docs/public/thumb.png`** — PNG, 2400×1260 or 1200×630, at most 2 MiB. Use the same file as the site's `og:image`.
- **`docs/public/icon.svg`** — a square mark, at most 64 KiB, no scripts and no external references.

For every release:

- If the project publishes a GitHub release, title it `<tag> — Slogan.` with a slogan of at most 48 characters, the same as the heading of the release note. The hubs show the slogan as "what is new". A project released by a tag alone needs nothing here.
- Before creating the tag, run `command: check` of every hub action this repository uses and fix what it refuses; read its warnings.
- The release publishes to every hub this repository uses in one run: `cd.yml` calls `.github/workflows/cd.hub.yml` after the release is built. The `check` steps run in CI on every pull request and push to `main`.

Between releases the hubs do not follow this repository: a change of the description, website or topics reaches them only when the project publishes again. To update the cards without a new release, run the `Hubs` workflow (`.github/workflows/cd.hub.yml`) by hand; an empty tag means the latest stable release.
<!-- /hub:presentation -->

<!-- hub:brew v1 -->
### Homebrew tap

`cd.hub.yml` publishes this project's Formula or Cask to the Homebrew tap that `catalog-repository` names with `octomation/brew-action` (`command: publish`) after the release is built, on stable tags only; on a prerelease tag it does nothing. The card in the tap holds facts only: the site of the tap (Hugs) makes the page and the `brew` commands from them.

- GoReleaser writes the package file: `brews` (or `homebrew_casks`) with `skip_upload: true`. The release job keeps `dist/homebrew` as the artifact `homebrew`; the `brew` job of `cd.hub.yml` downloads it and passes the file as the `formula` (or `cask`) input. Every `url` downloads an asset of the tag's GitHub release, and its `sha256` is that asset's checksum.
- A service: the Formula's `service do` block (from `service:` of the `brews` entry), with its address `http://<name>.localhost:<port>/` in `caveats`, or the `service-url` input. Set `service-open` only when the address alone shows nothing (such as `<binary> service open`).
- The axes must agree with the package: `kind--service` for a Formula with a `service do` block, `kind--app` for a Cask with an `app`. `check` runs locally with zero network calls from `event-file` (or `repository-file`) and refuses a mismatch when given the package file (`package-checked: true`).
- The `link` step writes the link of this channel to `.hub-links/brew.json`: the tap, the name, the tag, Formula or Cask and whether it runs a service, read from `.goreleaser.yml` at the tag. The job `links` merges the files of every channel into one list (`jq -s . .hub-links/*.json`), and `publish` keeps the links of the other showcases as its neighbours. Nothing to set by hand.
- To publish again without a release (a new description, topics, neighbours), run the `Hubs` workflow by hand with the tag, or empty for the latest: the run has no artifact, and `publish` takes the package file of that version from the tap. An older tag writes only its entry in the tap's history.
- When `publish` is refused because the tap does not admit this repository, its message carries the command for an owner of the tap's organization (`PUB_BREW`, keyed by the repository id). Once it has run, rerun the failed job. A name another repository holds in the tap is refused by the tap itself: choose another name.
<!-- /hub:brew -->

<!-- hub:install v1 -->
### Install script

The release publishes this project's `install.sh` to the install hub with `octomation/install-action`: the job `install` of `.github/workflows/cd.hub.yml` (`command: publish`), after the step `Link install` wrote the facts of the card for the other hubs (`.hub-links/install.json`). The hub serves the script from its own site.

- Keep `.goreleaser.yml` at `version: 2`, with one archive layout from release to release. The action makes the script from `.goreleaser.yml` at the tag and checks every archive against the assets and the checksums file of the published release: keep the checksums file in the release.
- Set inputs only when needed, the same in `check`, `link` and `publish`: `since` (the oldest release the script installs), `version-command` (one of the binaries and plain arguments that print the version, such as `<binary> version`), `notice` (one line the hub shows by the command).
- `check` runs in CI (`hub-check`) with zero network calls from `event-file` (`${{ github.event_path }}`), parsing `.goreleaser.yml` directly without `cue` or catalog reads; `PUB_INSTALL` admission and `ownership.yml` stay enforced by `publish` and `vet`. To execute `version-command` locally against a snapshot build, run `goreleaser release --snapshot --clean`, then `npx -y github:octomation/install-action#c1f6e7e84fda32832e4e9ea0ec20ddca15bcd870 verify-dist --dist dist --path . # v0.6.0` with the same inputs.
- Publishing a released tag again (the `Hubs` workflow by hand, with the tag; empty is the latest stable release) rewrites the record from the repository as it is now; an older tag adds its version to the hub's history and leaves the current script as it is.
- When `publish` is refused because the hub does not admit this repository, its message carries the command for an owner of the hub's organization (`PUB_INSTALL`, one key per repository, whatever installers it publishes). Once it has run, rerun the failed job. When it is refused because the installer name is held by another repository in the hub's `ownership.yml`, set the input `name` to another name, or ask a maintainer of the hub to move the line.
<!-- /hub:install -->

<!-- hub:skills v1 -->
### Agent skills

This project's agent skills are published to the skills hub with `octomation/skills-action`: the `skills` job of `.github/workflows/cd.hub.yml` publishes the released tag, the step `Link skills` there tells the other channels of the release what this one publishes, and the `Check skills` step of the CI job `hub-check` checks every pull request. The hub serves the skills as a Claude Code plugin marketplace and shows a card per tool.

- Keep the skill in `skills/<tool>/SKILL.md`, extra skills in `skills/<name>/`; `metadata.version` equals the release tag without `v`, and `metadata.tool-version-range` names the tool versions the skill works with.
- Give every skill `metadata.summary`: one line of at most 160 characters for people, next to the description for agents; and `metadata.platforms` (`macos linux windows`, separated by spaces): the tool's platforms for the main skill, the same or fewer for an extra skill.
- The inputs of the channel (`extra-skills`, `platforms`, `embedded` with `binary`, `mcp`, `guide`) are the same in `Check skills` and the `skills` job, and `extra-skills` in `Link skills` too; change them everywhere. `catalog-repository` names the hub in `Link skills` and the `skills` job; `Check skills` takes `event-file: ${{ github.event_path }}` and makes zero network calls; `publish` writes only to a hub whose `hugs.json` is of the type `skills`.
- A release that was published keeps its skills: to change them, release a new version. Running `Hubs` by hand with the tag of the version the hub holds writes its card again from the repository and the release and keeps the published skills; with an older tag the hub published, it writes that version's file in the history of the hub and leaves the card and the skills, and an older version the hub never published is refused. Either run may also write this repository's line for the plugin name in the hub's `ownership.yml`.
- When `publish` is refused because the hub does not admit this repository, its message carries the command for an owner of the hub's organization (`PUB_SKILLS`, one key per repository, whatever tools and skills it publishes). Once it has run, rerun the failed job. When it is refused because the plugin name, the tool, is held by another repository in the hub's `ownership.yml`, name the tool otherwise, or ask the hub's maintainer to move the line; the first publication claims a free name. An extra skill may share its name with a skill of another plugin.
<!-- /hub:skills -->

<!-- hub:vanity v1 -->
### Go module showcase

`octomation/vanity-action` publishes this Go module to the vanity showcase `octolab/vanity` from `.github/workflows/cd.hub.yml`: the step `Link vanity` gives the other channels of the release the module's facts (its path and its packages main), the job `vanity` publishes the stable tag with the facts of the other channels. The showcase serves the import path on its site and shows a card and a page per version.

- Keep `go.mod` at the repository root with a module path under the host of the showcase's site, and tag releases `vX.Y.Z`, annotated and signed; from v2 on the module path ends in `/vN`. A prerelease tag, or a release marked a draft or a prerelease, is skipped. A module outside that host is skipped with a warning.
- Set inputs only when needed, the same in the regions `hub:link:vanity`, `hub:publish:vanity` and `hub:check:vanity`: `name` (the module's name in the showcase when it is not the repository name: kebab-case segments joined by `/`, such as `ecosystem/tablo`) and `packages` (`all`, `root`, or `auto`: all in a public repository, the root only otherwise).
- A command lives in the module root or in `cmd/<name>`: the card lists those packages named `main`, and every package of the module, as the entry does. The site of the showcase makes the page and the commands from them.
- Before every tag, run `check` with that tag: `gh api repos/<owner>/<repo> | npx --yes github:octomation/vanity-action#d4f69ef39b6f3463c762a035594d705ad144cdd1 check --repository-file - --tag vX.Y.Z --packages all # v0.5.0`. `check` makes zero network calls from local JSON inputs (`event-file` or `repository-file`); CI runs it on every pull request and push to `main` with `event-file: ${{ github.event_path }}` and the next local patch; that run is in addition, not instead.
- To update the card without a release, run the `Hubs` workflow by hand: the same tag is published again, the card and its version file follow what GitHub tells now. An older tag adds or fixes the file of that version only.
- When `publish` is refused because the showcase does not admit this repository, its message carries the command for an owner of the showcase's organization (`PUB_VANITY`, one key per repository, whatever modules it publishes). Once it has run, rerun the failed job. When it is refused because the module name belongs to another repository in the showcase, set the input `name` to another name.
<!-- /hub:vanity -->

<!-- hub:changelog v1 -->
### Changelog

Each stable release announces itself in the changelogs `octolab/changelog` and `octopot/kamil.samigullin.info` with `octomation/changelog-action`: the job `changelog` of the release workflow writes one announcement of the tag in each after the release is published, and the step `Link changelog` of `.github/workflows/cd.hub.yml` gives the other hubs the facts of the announcement in `octolab/changelog`, the changelog they link to (`.hub-links/changelog.json`). The showcase builds its feed and its pages from the announcements.

- The job `changelog` announces in every row of its list, `strategy.matrix.include`: add a row `- { owner: <owner>, repo: <name> }` to announce in one more changelog, delete its row to stop. Connect keeps the list and makes sure it holds `octolab/changelog`, the changelog the other hubs link to: to stop announcing there, connect with another `--catalog-repository` first, then delete its row. Each row is a job of its own: a rerun of the failed jobs runs only the changelogs that failed again, and `gh run rerun --job <job-id>` one of them, its `databaseId` in `gh run view <run-id> --json jobs`.
- Write the note of every release at `docs/content/changelog/vX.Y.Z.md`, or where the input `note` points: its first heading is `# vX.Y.Z — Slogan.`, the slogan at most 48 characters and the same as the title of the GitHub release. Front matter is optional: a `title` equal to the heading and a one-line `description` of at most 400 characters.
- The picture is `docs/public/thumb.png` of the common block: without it, or with one that fails, the announcement goes out without a picture.
- Set inputs only when needed, the same in the job `changelog` and the regions `hub:link:changelog` and `hub:check:changelog`: `notes-url` (the page of the note on the project's site, `{tag}` for the tag), `project` (the name in the changelog when it is not the repository name) and `note`.
- Before every tag, write its note and run `gh api repos/<owner>/<name> | npx --yes github:octomation/changelog-action#76d4071177d0a99efe8cc3e584a1cac0d59d0aa5 preview --tag vX.Y.Z --repository-file - --notes-url 'https://indexit.octolab.org/changelog/{tag}/' # v0.6.0`; fix what it refuses and read its warnings. `preview` and the job `hub-check` of CI run locally with zero network calls from explicit JSON inputs (`--repository-file` / `event-file`) and read no changelog repository.
- Release from an annotated tag `vX.Y.Z` signed with a key GitHub verifies: the announcement refuses a lightweight or unverified tag, and an immutable release made from one keeps it.
- An announcement is written once: a rerun of the same release leaves it as it is; it writes a commit only to claim the name in the changelog's `ownership.yml` when the name has no line there yet, or to rewrite its own line's `owner/repo` label after a rename or transfer. When the announcement fails after the release is out, rerun the failed jobs of the run: `gh run rerun <run-id> --failed`.
- When the announcement is refused because the changelog does not admit this repository, its message carries the command for an owner of the changelog's organization (`PUB_CHANGELOG`, one key per repository, whatever projects it announces). Once it has run, rerun the failed job. When it is refused because the name is held by another repository in the changelog's `ownership.yml`, set the input `project` to another name, or ask a maintainer of the changelog to move the line.
<!-- /hub:changelog -->

A release is a curated note plus a signed tag. A stable release also publishes
the agent skill to the [octolab/skills](https://github.com/octolab/skills)
catalog. A prerelease (`vX.Y.Z-rcN`) is a release too: it has its own note and
tag and is frozen once published. GoReleaser publishes it as a prerelease that
never becomes *Latest* and leaves the tap as it is, and the catalog keeps
stable releases only. Pipeline mechanics, secrets and hooks are in
[.github/workflows/README.md](.github/workflows/README.md); docs conventions
are in [docs/README.md](docs/README.md#keep-the-release-accurate).

### Ground rules

- The agent brings the shells, the maintainer fires: the agent prepares each
  step in full and hands over one command; the maintainer reviews it, commits,
  tags and pushes. Nothing else waits for him.
- A change is a series of commits planned up front, each bound to its issue
  (`, issue #N` while it is in progress, `, closes #N` on the commit that
  finishes it). The agent stages one self-contained commit at a time, writes
  its message to a file outside the repository and gives
  `git contrib < <file>`: `type(scope): summary`, then, when it helps, a body
  wrapped at 72 columns. An intermediate state the working tree no longer has
  is staged from blobs (`git hash-object -w` and `git update-index
  --cacheinfo`), leaving the tree as it is. Tests and linters run on the end
  state, not on each commit.
- What can be verified mechanically the agent does without asking: the checks
  before the release, the release commit, the note, the image and the tag
  annotation, the checks after the push with the upgrade of this Mac, the
  issue mirror and the board, `.github/self-control.md`
  and the cleanup. It asks only for decisions: scope, wording the owner cares
  about, a criterion to change.
- Product changes first, release commit last: `chore(release): prepare vX.Y.Z`.
  A guide that explains new behavior changes with the product commit, and so
  does the agent skill in `skills/indexit/`; `go test ./skills` keeps its
  examples and command reference in step with the CLI, and
  `go generate ./skills` rewrites the reference.
- The CLI is the source of truth for what the docs, the notes and the skill
  claim.
- A published release is frozen: its tag, annotation, image and catalog entry
  stay as tagged. Its note may still get pictures or wording that keep it true
  to the tag. A missed fix ships in the next patch, or in the next candidate
  before the final tag.
- A release that changes stored data, configuration or URLs ships with the
  way to move to it, and the agent moves this Mac with it: it backs up the
  data directory and the configuration, migrates them, rewrites the owner's
  notes that carry the old URLs, checks that the running service serves the
  photographs at the new URLs, and removes the backup once the owner
  confirms.

### Before you start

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

### 1. Changelog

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

### 2. Social preview image

`docs/public/thumb.png` is the shared card for the site and Hugs. Keep it
version-neutral, 1200×630 and at most 2 MiB. Update it when the site's visual
identity or slogan changes.

### 3. Tag annotation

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

### 4. Tag, check, push

For a prerelease, record the stable channels first:

```sh
gh release view --json tagName -q .tagName
gh api repos/octolab/homebrew-tap/contents/Formula/indexit.rb -q .sha
```

Then the maintainer runs one line, which the agent hands over with the
release commit:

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

### 5. After the push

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
  [.github/self-control.md](.github/self-control.md).

### When `cd` fails

- **Before the GitHub release exists** (the tag checks, tests or the build;
  `gh release view vX.Y.Z` finds no release): nothing is published. Delete
  the tag with `git push --delete origin vX.Y.Z && git tag -d vX.Y.Z`, fix the
  cause on `main` or in your signing setup, and go back to step 4.
- **A prerelease reached a stable channel** (*Latest* or the tap changed):
  restore the previous stable release as *Latest* and the Formula, then
  file an issue before the next candidate.
- **A Hubs job failed after the release was published**: keep the release and
  tag. Retry the failed job from the CD run. See
  [Hubs](.github/workflows/README.md#hubs) for the Formula artifact and manual
  recovery. An existing changelog announcement remains frozen.
- **Other failures after the release exists**: the release stays frozen. Ship
  a correction to the published artifacts in the next patch.

### 6. Self-control and cleanup

[.github/self-control.md](.github/self-control.md) holds the checks that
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
