---
code: IDX-20
id: I_kwDOSVi84s8AAAABt-eFlw
databaseId: 7380370839
number: 184
url: https://github.com/lifeosm/indexit/issues/184
title: "box: edit .it containers and reconcile media projections"
issueType: Feature
labels: []
assignees:
  - kamilsk
milestone: null
parent: null
issueFields: {}
state: CLOSED
stateReason: COMPLETED
duplicateOf: null
createdAt: 2026-12-30T08:11:07Z
updatedAt: 2027-01-02T16:02:18Z
lastEditedAt: 2026-12-31T19:10:03Z
closedAt: 2027-01-02T16:02:18Z
---

# box: edit .it containers and reconcile media projections

## Motivation

Carry a recording, pictures, transcripts and editable notes together. Keep all media in cold storage and take a smaller working copy offline. Save notes, preview a specific file and bring changes back without losing a recording or silently overwriting a transcript.

## PoC

```sh
indexit box pack full.it index.md cover.jpg interview.mp4 transcript.md
indexit box copy full.it hot.it --light
indexit box list hot.it
indexit box put hot.it ideas.md
indexit box put hot.it index.md --replace
indexit box cat hot.it
indexit box extract hot.it cover.jpg preview.jpg
indexit box serve hot.it interview.mp4 --from full.it
indexit box diff full.it hot.it
indexit box sync full.it hot.it
indexit box sync full.it hot.it --apply
indexit box verify full.it
indexit tui box hot.it
```

## Acceptance criteria

- [x] Store ordinary flat files in a single versioned SQLite .it container with a random root UID, copy identity, default entry (index.md or explicit), per-file revision, size and SHA-256. Validate type, schema and names, reject symlinks, ambiguous names, unsafe paths and accidental overwrites. Use bounded chunks for multi-GiB inputs and transactions for changes.
- [x] Add and explicitly replace files, including stdin with an expected revision. Reject stale saves. Protect the entry. Extract one file, read a range, list JSONL or TSV, inspect metadata, preview in the TUI and verify resident data. Allow explicit reclamation of disk space.
- [x] Create a hot projection with the same root, readable entry and full inventory, retaining pictures and omitting audio/video or selected files. Distinguish omission, restoration, logical deletion and damage. Compare catalogs without reading media.
- [x] Play and seek large media over a temporary loopback URL with HTTP byte ranges, without extracting or buffering the whole item. Resolve omitted media only from a selected matching full copy. Fail clearly on missing, unrelated or stale sources.
- [x] Preview and apply a two-way reconciliation between a full container and its direct projection using common revisions. Propagate independent edits and additions. Never turn omissions into deletions. Require explicit deletion approval. Reject divergent edits, deletion versus edit and invalid payloads during transfer without losing either side. Repeating a successful sync is safe.
- [x] Document the CLI, a Voice Memos example, offline editing and playback. Include a linked ADR with alternatives, measurements, limitations and repeatable verification. Use synthetic fixtures only.

## Out of scope

Automatic cloud synchronization, multi-device history and automatic text merging, media transcoding, encryption, Finder integration and the Obsidian plugin itself.
