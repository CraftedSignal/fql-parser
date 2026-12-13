# Ordered FQL Sort Specification Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans. Steps use checkbox tracking.

**Goal:** Parse complete ordered FQL API sort parameters with source-preserving typed metadata.

**Architecture:** Add one root specification and prefix-free keys. Reuse a single
key grammar for old and new public wrappers; preserve existing single-key behavior.

**Tech Stack:** Existing Go module and testing/native fuzzing; no new dependencies.

**Spec:** [Design](../specs/2026-12-13-sort-specification-design.md)

## Global Constraints

- Whole authored input limit4096bytes; each property path depth64; existing constants.
- Exact zero aggregate results on every failure, including late context failure.
- Existing public API/JSON/filter/semantic behavior and fuzz input bounds remain.
- No endpoint schema/execution claim, new target/framework/workflow or invented lint gate.

## Review Focus

- Root prefix after key reordering: mutation/String and exact retained Source test.
- Bad final key after valid keys: exact zero result, no partial output or source.
- Aggregate4097bytes despite individually valid keys: whole-input boundary test.
- Cancellation after first key or final check: calibrated phase controls, no sleeps.
- Native callback replacement: actual shared-parser path and accurate coverage claims.

## Task 1: Implement the complete typed parameter and its existing-target coverage

**Files:** `sort.go`, new `sort_specification_test.go`, existing `sort_test.go`
(keep old assertions), `fuzz_test.go`, `README.md`, `docs/FUZZING.md`,
`.github/parser-contract.json`, this plan and its design.

**Interfaces:** Produce `SortKey`, `SortSpecification`, both String methods,
`ParseSortSpecification` and `ParseSortSpecificationContext` exactly as specified.
Consume the existing direction/separator types, bounds, context and key grammar.

- [x] Write public RED assertions: `name.desc,time.asc` has exact ordered
  name/desc/dot and time/asc/dot keys and exact root/key Source. Add the typed
  representation/minimal stub only as needed for a behavioral RED run.
- [x] Exhaust simple/nested property, asc/desc, dot/pipe and prefix axes with
  independent expected arrays; include ordered pairs, duplicates and three keys.
- [x] Implement the shared key parser and aggregate wrapper. Preserve existing
  wrapper behavior/tests. Run focused `go test . -run 'Sort' -count=1` to green,
  then one early `go test ./... -count=1` integration checkpoint.
- [x] Add current-field mutation/reordering/globalprefix and JSON assertions.
  The expected render after swapping the first two keys of
  `sort:Posts.Count|desc,time.asc,Posts.Count.asc`, making new key0 desc and
  clearing prefix is `time.desc,Posts.Count|desc,Posts.Count.asc`.
- [x] Add atomic malformed-position/prefix/comma/whitespace/UTF8/direction cases.
  Keep old single-key multi-key rejection tests active.
- [x] Add whole-input bounds:4086letter property + `.asc,b.asc` is4096;
  one extra letter rejects. Prefixed case uses4081letters. Later key depth64
  accepts,65 rejects. Nil/pre-canceled/late-canceled cases return exact zero;
  demonstrate first-key completion and final-check reachability before cancellation.
- [x] Route only existing `FuzzFQLParser` sort block through the new aggregate and
  shared key parser, preserving its sort/render stability, filter block, bounds
  and semantic target. Add documented multi-key seed and independent typed seed
  controls; do not make renderer output the expected metadata oracle.
- [x] Update README, fuzz coverage claims and scoped contract hashes. Run focused
  tests, gofmt/diff, contract checker; record no configured repository lint gate.
- [x] Commit/freeze clean HEAD/tree with compact RED/GREEN/checkpoint/reachability
  evidence. Independent frozen review precedes final expensive gates/publication.
- [ ] After review authorization only: final full root once, one changed-target
  native60s/parallel2 run and exact-head hosted checks/final CodeQL. Expected-head
  squashmerge includes `[defer release]`; explicit fetched-main tree proof follows.
