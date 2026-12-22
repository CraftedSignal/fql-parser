# FQL implicit sort direction design

## Intent

Make the FQL sort parsers accept sort keys with no direction, matching the
pinned CrowdStrike FalconPy Workflows documentation, which says omitted
direction defaults to descending. The current parsers reject a bare key such
as `hostname`.

## Scope and constraints

- Apply the rule to both `ParseSortExpression` and `ParseSortSpecification`
  through their shared key parser. FalconPy directly documents the default for
  Workflows sort specifications; applying it to the legacy single-expression
  API is an intentional library-wide compatibility policy, not a separately
  documented endpoint guarantee.
- Keep explicit `.asc`, `.desc`, `|asc`, and `|desc` behavior unchanged.
- For an omitted direction, expose `Direction: SortDescending` and an empty
  `Separator`; keep each exact authored key in `Source`.
- Have `String()` render a missing separator as the canonical `.desc` form,
  so parsed structured values render valid explicit syntax.
- Preserve existing JSON output for inputs with explicit separators.
- For newly accepted bare keys, retain the struct's existing unconditional
  JSON shape and emit `"separator":""` alongside the descending direction.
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

Recognize an exact lowercase terminal `.asc` or `.desc` as a direction suffix;
suffix precedence always wins. Preserve existing pipe-direction validation
whenever `|` occurs. If neither form applies, parse the entire segment as a
property and use descending direction with no authored separator. Thus
`host.asc` means property `host` ascending, while `host.ASC` means property
`host.ASC` descending; the grammar cannot express a descending bare property
whose final component is exactly lowercase `asc` or `desc`. `Source` remains
the exact original spelling. Both `SortKey.String()` and legacy
`SortExpression.String()` render an empty separator as `.` so the canonical
form remains valid explicit syntax.

## Verification

Add independent expected cases for bare single and multiple keys, prefixed
keys, nested property paths, exact `Source`, empty `Separator`, descending
direction, canonical rendering, and the empty-separator JSON shape. Include
the `host.asc`/`host.ASC` precedence pair, other dotted paths, and malformed
pipe directions.
Update malformed-input cases only where they are now valid property paths
under the omitted-direction rule. Run the FQL package suite and the
repository's end-to-end parser checks.

## Evidence

The pinned FalconPy Workflows SDK source at commit
`4cf8fb3424351c49cab9024c96fe24343cc8c0a4` gives the example
`name.desc,time.asc` and states that omitted direction defaults to descending.
The current `parseSortKey` rejects inputs without a property-direction
separator.
