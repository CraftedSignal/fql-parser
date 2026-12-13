# Ordered FQL sort specifications

The standalone sort API deliberately supports one key. CrowdStrike's pinned
[Workflows SDK](https://github.com/CrowdStrike/falconpy/blob/4cf8fb3424351c49cab9024c96fe24343cc8c0a4/src/falconpy/workflows.py#L1173)
documents the full parameter `name.desc,time.asc`. Add structural support for
that feature without claiming endpoint schema eligibility or sort execution.
The [general guide](https://developer.crowdstrike.com/api-reference/falcon-query-language/#using-fql-in-a-sort)
documents dot directions and endpoint-dependent pipe separators.

## Approach

Root's delegated implementation choice: add `SortSpecification` containing one
root prefix and ordered `[]SortKey`. Adding a key list to `SortExpression`
would create competing authorities; a slice of the existing type would attach
the root prefix to a key. Keep the existing single-key API and JSON unchanged.
Both APIs consume one private prefix-free key parser, never parallel grammars.

## Public contract

- `SortKey` exposes `Source`, `Property`, `Direction SortDirection`, and
  `Separator SortSeparator`, with lowercase matching JSON names.
- `SortSpecification` exposes `Source`, `Prefixed bool`, and `Keys []SortKey`,
  with JSON names `source`, `prefixed`, and `keys`.
- `ParseSortSpecification(string) (SortSpecification, error)` and
  `ParseSortSpecificationContext(context.Context, string) (SortSpecification, error)`
  parse one or more comma-separated keys. Only one leading lowercase `sort:`
  prefix is accepted. Existing key grammar, case and whitespace rules apply.
- Root Source retains the exact full input; key Source retains its exact segment
  after removing the root prefix. These are exported, caller-writable metadata.
  Parsing/rendering and mutations to other fields never rewrite Source.
- Each type's `String() string` renders current structured fields. The root
  writes its prefix once and keys in current slice order. Rendering is mechanical,
  not validation: zero root renders empty, prefixed empty root renders `sort:`.
- Preserve authored property spelling, separators, duplicate keys and order.
  Mixed separators/duplicates are representation policy, not endpoint acceptance.
- Existing `MaxSortExpressionSize` 4096 bounds the ENTIRE input including prefix
  and commas before key allocation. `MaxSortPropertyDepth` 64 applies per key.
  No arbitrary key cap or filter-property-count rule is introduced.
- Normalize nil context; check cancellation before validation, per key, during
  existing component scans and before publishing the result. Every error returns
  exactly `SortSpecification{}` with nil Keys, including invalid later keys.
  Context errors remain recognizable with `errors.Is`.
- Existing single-key acceptance/results/String/JSON/limits and multi-key rejection
  remain unchanged. Filter, semantic and pipeline behavior remain unchanged.

## Evidence and scope

Independent authored field arrays certify order and source metadata, with mutation,
JSON, malformed later keys, aggregate byte limits, per-key depth and late
cancellation controls. Keep the old tests. The existing native target may call
this aggregate API instead of the old wrapper only if it reaches the same shared
key parser. Describe shared grammar coverage accurately; preserve filter and
semantic-target assertions. No new dependency, fuzz target, or workflow is needed.
