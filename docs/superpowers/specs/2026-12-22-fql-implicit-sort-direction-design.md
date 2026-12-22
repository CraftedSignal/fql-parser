# FQL implicit sort direction design

## Intent

Make the FQL sort parsers accept sort keys with no direction, matching the
pinned CrowdStrike FalconPy Workflows documentation, which says omitted
direction defaults to descending. The current parsers reject a bare key such
as `hostname`.

## Scope and constraints

- Apply the rule to both `ParseSortExpression` and `ParseSortSpecification`
  through their shared key parser.
- Keep explicit `.asc`, `.desc`, `|asc`, and `|desc` behavior unchanged.
- For an omitted direction, expose `Direction: SortDescending` and an empty
  `Separator`; keep each exact authored key in `Source`.
- Have `String()` render a missing separator as the canonical `.desc` form,
  so parsed structured values render valid explicit syntax.
- Preserve existing JSON output for inputs with explicit separators.
- Keep existing bounds, cancellation checks, key ordering, prefix behavior,
  and atomic error results.
- The source establishes syntax and a documented default; this change does
  not claim endpoint execution or field-eligibility guarantees.

## Approaches considered

1. **Extend the shared key parser (recommended).** Both public APIs share the
   documented omitted-direction behavior and one parser implementation. The
   tradeoff is that the legacy single-key API accepts additional inputs.
2. **Handle omission only in `ParseSortSpecification`.** This limits the
   behavior change but makes two FQL sort entry points disagree despite
   sharing the same documented sort-key syntax.
3. **Leave omission unsupported.** This avoids changing the API but retains a
   verified discrepancy with the pinned SDK documentation.

## Parsing and rendering

Recognize `.asc` and `.desc` as explicit dot-direction suffixes and preserve
the existing pipe-direction validation whenever `|` occurs. If neither form
applies, parse the entire segment as a property and use descending direction
with no authored separator. This resolves the ambiguity in favor of a valid
dotted property path: for example, `host.ASC` is a descending property path,
not an invalid attempt to spell an uppercase direction. `Source` remains the
exact original spelling; `String()` renders current structured fields and
uses `.` when `Separator` is empty.

## Verification

Add independent expected cases for bare single and multiple keys, prefixed
keys, nested property paths, exact `Source`, empty `Separator`, descending
direction, and canonical rendering. Include ambiguity controls for exact
`.asc`/`.desc` suffixes, other dotted paths, and malformed pipe directions.
Update malformed-input cases only where they are now valid property paths
under the omitted-direction rule. Run the FQL package suite and the
repository's end-to-end parser checks.

## Evidence

The pinned FalconPy Workflows SDK source at commit
`4cf8fb3424351c49cab9024c96fe24343cc8c0a4` gives the example
`name.desc,time.asc` and states that omitted direction defaults to descending.
The current `parseSortKey` rejects inputs without a property-direction
separator.
