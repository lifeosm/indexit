---
code: IDX-20
id: I_kwDOSVi84s8AAAABt-eFlw
databaseId: 7380370839
number: 184
url: https://github.com/lifeosm/indexit/issues/184
title: "box: package and compare representations of one item"
issueType: Feature
labels: []
assignees:
  - kamilsk
milestone: null
parent: null
issueFields: {}
state: OPEN
stateReason: null
duplicateOf: null
createdAt: 2026-12-30T08:11:07Z
updatedAt: 2026-12-30T08:11:07Z
lastEditedAt: null
closedAt: null
---

# box: package and compare representations of one item

## Motivation

Keep a memo, timed subtitles, plain transcript and summary together. Carry just the text on a laptop and reconcile it with the full copy in cold storage without scanning the media.

## PoC

```sh
indexit box pack full.it index.md memo.m4a memo.txt memo.vtt
indexit box copy full.it copied.it --light
indexit box diff full.it copied.it
indexit box list copied.it | fx
indexit box cat copied.it
indexit box verify copied.it
indexit tui box copied.it
```

## Acceptance criteria

- [ ] Package a flat set of ordinary files in one versioned archive with a random UID, a default entry (index.md or explicit), sizes and SHA-256. Require the lowercase .it extension for every input and output archive, including the TUI. Validate the ZIP and indexit manifest independently of the extension. Existing prototype archives can be renamed without repacking. Reject ambiguous names, directories, symlinks and overwrites.
- [ ] A text-only copy skips media payloads, keeps the UID, records omissions with the original hashes and keeps the entry readable. Compare identity, inventory, hashes and presence via metadata. Verify all resident bytes separately.
- [ ] List files as JSONL or name-first TSV. Stream one selected member, defaulting to the entry. Navigate previews and intentional omissions in a TUI with explicit output to a pipe.
- [ ] Document and demonstrate a Voice Memos recording, local transcription, summary, full and light copies. Keep personal data out of version control and the visual report.

## Scope

Prototype for immutable snapshots. No Finder association, archive encryption, automatic sync, embedded speech model or MacWhisper project writer.
