# FQL Implicit Sort Direction Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Accept a valid bare property as a descending FQL sort key in both public sort APIs while preserving source and canonical rendering.

**Architecture:** Extend shared `parseSortKey` so exact lowercase `.asc` and `.desc` suffixes retain precedence, pipe syntax retains current validation, and other valid property paths default to descending with an empty authored separator. Make both renderers supply the canonical dot when separator is empty.

**Tech Stack:** Go; existing FQL parser and JSON API.

**Spec:** `docs/superpowers/specs/2026-12-22-fql-implicit-sort-direction-design.md`

## Global Constraints

- FalconPy directly documents omitted direction for Workflows sort specifications; use for `ParseSortExpression` is an intentional library-wide compatibility policy.
- Preserve existing explicit `.asc`, `.desc`, `|asc`, and `|desc` behavior and explicit-input JSON.
- Bare keys expose `Direction: SortDescending`, `Separator: ""`, and exact `Source`; JSON includes `"separator":""`.
- Exact lowercase terminal `.asc` and `.desc` always take suffix precedence.
- Keep input/depth bounds, context checks, key ordering, prefix behavior, and atomic errors.
- Do not claim endpoint execution, field eligibility, coercion, or null/missing semantics.

## Review Focus

- `host.asc` means property `host`, ascending; `host.ASC` means property `host.ASC`, descending.
- Explicit pipe direction still rejects malformed trailing syntax.
- `SortExpression.String()` and `SortKey.String()` both render empty separator as `.`.
- Authored `Source` remains unchanged after parse and rendering.
- Existing explicit JSON stays byte-for-byte unchanged.

---

### Task 1: Shared sort-key omission and rendering

**Files:**
- Modify: `sort.go`
- Test: `sort_test.go`
- Test: `sort_specification_test.go`

**Interfaces:** Existing `ParseSortExpression`, `ParseSortSpecification`, `parseSortKey`, `SortExpression.String`, and `SortKey.String` APIs remain unchanged.

- [ ] **Step 1: Write failing public-API tests.** Add independent expected values for bare `hostname`, `author.name`, `sort:hostname`, and `sort:hostname,author.name` through the relevant APIs, including `Source`, descending direction, empty separator, and exact JSON. Assert the legacy single-key API still rejects multiple keys. Add the `host.asc`/`host.ASC` precedence pair and retain `host.asc.extra`, `hostname.ASC`, and `hostname.ASCENDING` as valid descending bare property paths; preserve explicit separator cases.
- [ ] **Step 2: Run focused RED.** Run `go test ./... -run 'TestParseSortExpression|TestSortSpecification' -count=1`. Expected: new bare-key and renderer assertions fail because the parser rejects separator-free keys.
- [ ] **Step 3: Implement the minimum shared rule.** In `parseSortKey`, recognize exact lowercase dot-direction suffixes first; retain pipe validation; otherwise validate the whole segment as a property and return descending with `Separator == ""`. In both renderers, use `.` when separator is empty.
- [ ] **Step 4: Run focused GREEN and full suite.** Run the focused command, then `go test ./... -count=1`.
- [ ] **Step 5: Commit the FQL change** with message `feat: accept implicit fql sort direction`.
