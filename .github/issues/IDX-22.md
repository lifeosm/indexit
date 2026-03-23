---
code: IDX-22
id: I_kwDOSVi84s8AAAABsthSZQ
databaseId: 7295488613
number: 179
url: https://github.com/lifeosm/indexit/issues/179
title: "apple: sync selected Health history from Octopus"
issueType: Feature
labels: []
assignees:
  - kamilsk
milestone: "[[IDX-M2]]"
parent: null
issueFields: {}
state: OPEN
stateReason: null
duplicateOf: null
createdAt: 2026-12-26T18:18:01Z
updatedAt: 2026-12-27T10:28:03Z
lastEditedAt: null
closedAt: null
---

# apple: sync selected Health history from Octopus

## Motivation

Bring the selected history of body mass, sleep stages, and overnight readings from Octopus to indexit over the home network. Keep a local, queryable history and apply subsequent changes through the same pairing. Octopus is the source of Apple Health samples for indexit.

## PoC

```sh
indexit apple health receive --listen 192.168.1.20:17844 --pair
indexit apple health list --metric BodyMass
```

Scan the terminal pairing code with Octopus, select the metrics, and sync. Inspect the received samples with the Health CLI and TUI.

## Acceptance criteria

- [ ] The loopback frontpage links to independent Telegram and Apple sections. From Apple Health, pair with a renewable one-time QR on a chosen private address. Once enabled, the separate HTTPS receiver waits for paired devices and restores its approved address after service restarts. The user can disable it explicitly. The dashboard remains on loopback. Existing Telegram photograph URLs and service configuration remain compatible.
- [ ] An explicit receiver provides authenticated TLS on the chosen local address. Pair by scanning a short-lived, single-use invitation that identifies the Mac certificate. Unpaired and revoked devices cannot submit health samples.
- [ ] Accept only selected HealthKit types. Commit each bounded batch atomically with its receipt, reject gaps or different data at an accepted sequence, and acknowledge identical retries. Use the original sample identifiers for upserts and removals.
- [ ] Select a history period before import independently of HealthKit permissions. Backfill the available portion of that period and apply incremental insertions, corrections, and removals. Resume across receiver downtime and lost responses. Preserve distinct sources and represent missing history as unavailable. Preserve saved samples and pairing credentials when extending an existing import to earlier dates.
- [ ] Retry a batch after interrupted request upload without advancing its sequence. Slow CLI output allows the receiver to accept subsequent writes and process revocation.
- [ ] Browse samples from Octopus by default. List families, metrics, sources, units and dates. Filter and inspect individual sample IDs. Export from the CLI and TUI to stdout or private files in JSONL, TSV and Markdown with optional front matter. Provide a fictional demo without a paired iPhone.
- [ ] A first-time Octopus user can choose metrics and an import window in one setup flow, connect to the intended Mac, confirm the scope, and see the result. A returning user can inspect sync status and retry from the existing pairing. The Apple Health guide shows the first and subsequent receiver commands and how to verify which metrics arrived.
- [ ] Verify on a physical iPhone over the LAN and on synthetic data. Check retry after interruption and refusal after revocation.

## Out of scope

Apple Sleep Score extraction, daytime vitals, external servers and health writes on iOS. Importing Apple Health ZIP or XML exports ([[IDX-19]]).
