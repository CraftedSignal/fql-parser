# fql-parser

A dependency-free Go lexer/parser for CrowdStrike Falcon Query Language (FQL) —
the `field:[operator]value` filter syntax used by Falcon Event Search and the
Falcon platform APIs.

Part of the CraftedSignal query-parser family (`kql-parser`, `leql-parser`,
`spl-parser`, `sigma-parser`, `eql-parser`) and shares its API shape:
`ExtractConditions` for structured condition extraction, `Parse` for a
round-tripping AST, `NormalizeQuery` for cleaning pasted text.

## Dialect scope

This library targets **classic FQL**: `field:'value'` conditions, `+` (AND) and
`,` (OR) connectives, `!` negation, `[...]` value lists, `~` text matches,
comparison operators, parenthesized groups, `| command(args)` pipes, plus
Event Search conveniences (space-adjacent implicit AND, `=` as an equality
spelling, `AND`/`OR`/`NOT` keywords). Implicit AND requires whitespace
between terms; glued operands such as `hostname:'prod*'junk` produce a
diagnostic rather than silently becoming a comparison plus free-text search.

Quote keyword spellings such as `'NOT'` for literal free-text searches. An
unquoted `NOT` requires a following operand. Keyword field names (including
indexed paths) and comparison values remain supported, such as `NOT[0]:'on'`
and `status:NOT`.

LogScale / CrowdStrike Query Language (CQL) — the pipe-based Humio language —
is a different, much larger language and is **out of scope**.

Classic property/operator syntax follows the [official Falcon FQL guide](https://developer.crowdstrike.com/api-reference/falcon-query-language/):
`platform_name:!'Linux'`, `hostname:~'Server'`, `posts.count:>=10`, and
`hostname:*'prod*'`. The last form keeps the wildcard hint in Operator (`:*`)
and the quoted pattern in Value; the hint must touch the opening quote. Bare
`hostname:*` remains a value comparison, so `hostname:* 'term'` is that
comparison followed by an implicit-AND search term.
The [official CrowdStrike provider guide](https://github.com/CrowdStrike/terraform-provider-crowdstrike/blob/main/docs/guides/falcon-query-language.md)
also documents `name:~*'*PROD*'` and `name:~*!'*PROD*'` for
case-insensitive wildcard matching and its negation. These complete operators
must touch the quoted value; their raw spellings remain `:~*` and `:~*!`,
with `CaseInsensitive` set. They retain wildcard semantics rather than the
endpoint-dependent text matching of `:~`. Other combined hints, as in
`hostname:!*'prod*'` or inside a list, are reported as errors.
API endpoint restrictions can differ, especially for list combinations.

## Usage

```go
package main

import (
	"fmt"

	fql "github.com/craftedsignal/fql-parser"
)

func main() {
	result := fql.ExtractConditions(
		`event_simpleName:['ProcessRollup2'] + ImageFileName:'*\powershell.exe' + (CommandLine:'*-enc*', CommandLine:'*-encodedcommand*')`,
	)

	for _, c := range result.Conditions {
		fmt.Printf("%s %s %q negated=%v alternatives=%v\n",
			c.Field, c.Operator, c.Value, c.Negated, c.Alternatives)
	}
	// event_simpleName : "ProcessRollup2" negated=false alternatives=[ProcessRollup2]
	// ImageFileName : "*\\powershell.exe" negated=false alternatives=[]
	// CommandLine : "*-enc*" negated=false alternatives=[*-enc* *-encodedcommand*]

	fmt.Println(fql.GetEventTypeFromConditions(result)) // crowdstrike_processrollup2
}
```

AST access:

```go
q, err := fql.Parse(`(RemotePort:445, RemotePort:3389) | timerange(24h)`)
if err != nil {
	// err is non-nil for malformed input, but q still holds the partial AST.
}
fmt.Println(q.String()) // canonical re-rendering (round-trips)
```

## Semantics

- Operators are reported **raw** (`:`, `=`, `~`, `!:`, `!~`, `!=`, `>`, `>=`,
  `<`, `<=`, classic `:!`, `:~`, `:!~`, `:>`, `:>=`, `:<`, `:<=`, `:*`, `:~*`, and `:~*!`); only `!field` prefixes and `NOT` fold into `Condition.Negated`.
  Consumers decide semantic normalization.
- Flat conditions are a best-effort view of grouped Boolean expressions. Use
  `AnalyzeQuery.Expression` when exact grouping and negation matter; for example,
  `a:1+(b:2,c:3)` cannot be reconstructed from the flat condition connectors.
  Connectors within a negated AND/OR group are inverted according to De Morgan's
  laws, but flattening still loses the parentheses needed to reproduce arbitrary
  nested expressions.
  Both extraction and analysis set `ExpressionIncomplete` when the filter
  cannot be fully parsed or trailing input cannot be attributed safely. In that
  case analysis omits `Expression`; flat conditions remain best-effort and
  errors describe the problem. A diagnostic confined to a pipe command does
  not by itself invalidate an intact filter. Check `Errors` for all diagnostics.
  The new field on `ParseResult` and `SemanticQuery` may require callers using
  unkeyed Go struct literals to switch to keyed literals.
  Bracketed RHS values retain their AST list shape. Extracted conditions and
  semantic leaves set `Condition.Bracketed` directly from source brackets,
  including singleton and empty lists. Scalars and merged scalar ORs leave it
  false; quoted text containing brackets does not set it.
- `Condition.RHS` preserves authored operand syntax when parsing succeeds:
  `Kind` distinguishes quoted strings, numeric literals (signed integers, decimals
  and exponent forms), lowercase `true`/`false`, lowercase `null`, other bare words,
  and lists. `Source` is the
  exact operand text, including quote style, escapes, and internal list spacing.
  `Value` on a string is decoded; numbers retain their spelling, and null has
  an empty operand `Value`. Dates inside quotes remain strings. A nil `RHS` on
  a caller-created condition means syntax provenance is unknown. The legacy
  `Condition.Value` and `Alternatives` fields keep their prior projections.
- An authored bracket list has `RHS.Kind == OperandList` with its original
  `Source` and ordered `Items`. A merged scalar OR also has list kind, but its
  root `Source` is empty and each item retains its own source. The complete
  `AnalyzeQuery.Expression` keeps each original condition leaf and Boolean
  grouping. `Parse` exposes the same exact source in `Value.Source`; `String()`
  remains a canonical rendering and may change that source spelling.
- Positive same-field OR groups (`(f:'a', f:'b')`) and `[...]` lists surface as
  one condition with `Alternatives` when the field names match exactly. Field
  inventories also preserve distinct names with different case. The parser
  preserves property spelling as authored in `Parse`, `Condition.Field`, and
  field inventories; this is source retention, not a claim about server-side
  property identity. The [Falcon FQL guide](https://developer.crowdstrike.com/api-reference/falcon-query-language/)
  says uppercase property submissions are converted to lowercase, but also
  says property keys are typically case-sensitive; the guide notes that filter
  behavior can vary by API collection. This package preserves case distinctions
  in field-based merging and deduplication. Outer NOT may negate a positive OR
  union; individually negated leaves and negative operators keep separate OR
  conditions.
- `Bracketed` records syntax independently of the raw operator, `Negated`, and
  `CaseInsensitive`; it does not define universal list evaluation. The
  [Falcon FQL guide](https://developer.crowdstrike.com/api-reference/falcon-query-language/)
  documents singleton string brackets as case-sensitive exact matching, while
  supported filters and syntax vary by API collection. Other accepted bracket
  combinations, including empty lists, are preserved without assigning new
  endpoint semantics.
- `DeduplicateConditions` is an opt-in predicate identity helper. It preserves
  literal bytes and ordered alternatives, matching flags, bracket provenance,
  and pipe stage; field names retain case-sensitive identity. It ignores
  `LogicalOp` and keeps the first occurrence unchanged, so it is not a general
  Boolean expression simplifier. Returned conditions are shallow copies and
  share `Alternatives` slices and `RHS` with their first input occurrences.
- `GetEventTypeFromConditions` keeps its historical first-positive-equality,
  first-alternative heuristic; it does not prove a unique type across Boolean
  branches or alternatives. With typed `RHS`, only a direct string or bare name,
  or the first such item in a list, can name an event. Numbers, booleans, null,
  unknown kinds and unsupported selected operand shapes are skipped. The helper
  never searches later list items for a string. Explicit strings such as `'null'`
  remain strings, while native `null` cannot become `crowdstrike_null`. Typed
  values take precedence over legacy `Value`/`Alternatives`; a nil `RHS` retains
  their old behavior for manually constructed or older serialized results.
  Only the selected direct operand is inspected, without recursive traversal;
  supplied metadata and its source text are not authenticated. This distinction
  follows the [FQL guide's operand data types](https://developer.crowdstrike.com/api-reference/falcon-query-language/).
- `SyntacticExactEventTypeConstraint(query)` is a separate, conservative syntax
  helper returning `(name, true)` only when the error-free, pipe-free filter
  establishes one agreed constraint using `event_simpleName:['name']`.
  The field spelling must match exactly, the raw operator must be `:`, and the
  brackets must contain one quoted, nonempty/nonblank string without `*` or `?`.
  Bare names, scalar strings, multiple list items and other operators provide
  no evidence. AND retains agreeing evidence from its children; every OR branch
  must establish the same name. NOT provides no evidence, and conflicting AND
  names prevent a result even when nested. Unknown AND siblings do not erase an
  otherwise established constraint. The returned decoded string keeps its exact
  case and bytes, including surrounding whitespace; no `crowdstrike_` prefix is
  added. Parsing obeys `MaxInputSize` and `MaxDepth`.

  This reports filter syntax evidence based on the guide's documented
  [singleton-bracket exact-match form](https://developer.crowdstrike.com/api-reference/falcon-query-language/#exact-matches).
  It does not certify endpoint support, schema identity, satisfiability or a
  runtime output type. All pipes are rejected. Unknown results must not be
  treated as proof that no event-type constraint exists. For example,
  `event_simpleName:['DnsRequest']+DomainName:'example.com'` returns `DnsRequest`,
  while `event_simpleName:['DnsRequest'],DomainName:'example.com'` and scalar
  `event_simpleName:'DnsRequest'` return unknown. The legacy heuristic is unchanged.
- `ExtractConditions` never panics and never hangs: input size and nesting
  depth are bounded, extraction is wrapped in a recover guard, and parse
  problems are reported in `ParseResult.Errors` while extraction continues
  best-effort.

## Sort expressions

`ParseSortExpression(input)` parses one API sort parameter and returns a
`SortExpression` with a typed `Direction` (`SortAscending` or
`SortDescending`). It accepts the standard `property.asc` / `property.desc`
syntax, the documented `sort:` prefix (for example `sort:hostname.asc`), and
`property|direction` for APIs that accept the pipe separator. Nested property
paths such as `posts.count.desc` are supported. A valid property may omit its
direction; omitted direction defaults to descending, so `hostname` parses with
an empty authored separator and renders canonically as `hostname.desc`. Exact
lowercase terminal `.asc` and `.desc` suffixes take precedence as direction
tokens, while other valid dotted paths remain properties. The parser accepts
uppercase property spelling, matching the guide's stated property
normalization behavior. `Property`, `Separator`, `Prefixed`, and `Source`
retain authored input spelling and syntax. `String()` renders current
structured fields; after a field mutation it reflects that mutation while
`Source` remains the original text.

`ParseSortExpressionContext(ctx, input)` offers cancellation checks during
bounded parsing. Inputs are limited by `MaxSortExpressionSize` (4096 bytes) and
property paths by `MaxSortPropertyDepth` (64 components). The API parses exactly
one property with explicit or omitted direction; it does not validate whether a
particular endpoint supports that property, separator, or sort direction.
Filter parsing APIs and their behavior are unchanged.

`ParseSortSpecification(input)` parses a complete sort parameter with one or
more comma-separated keys, including `name.desc,time.asc` as documented in the
[CrowdStrike Workflows SDK](https://github.com/CrowdStrike/falconpy/blob/4cf8fb3424351c49cab9024c96fe24343cc8c0a4/src/falconpy/workflows.py#L1173).
It returns a `SortSpecification` with ordered `Keys []SortKey` and one root
`Prefixed` flag. Each key has `Property`, typed `Direction`, `Separator`, and
`Source`; root `Source` retains the full authored input, and key `Source` retains
its comma-delimited segment after removal of the optional leading `sort:`.
Property case, separators, duplicate keys and key order are preserved. For
example, `sort:Posts.Count|desc,time.asc` has two keys and one root prefix.

`SortKey.String()` and `SortSpecification.String()` render current structured
fields; reordering keys moves their rendering and clearing root `Prefixed`
removes the prefix. Rendering is mechanical, without validation: an empty
specification renders empty, and a prefixed empty specification renders `sort:`.
All `Source` fields are exported, caller-writable authored metadata; parsing and
changes to other fields never rewrite them.

`ParseSortSpecificationContext(ctx, input)` accepts nil context and checks
cancellation before validation, per key, during component scans and before
publishing a result. Every error returns the exact zero `SortSpecification`
with nil `Keys`, including errors in later keys. The existing 4096-byte limit
covers the entire parameter including prefix and commas; the 64-component
property depth limit applies separately to every key. The key grammar is shared
with `ParseSortExpression`, whose single-key cardinality and explicit-input
JSON shape remain unchanged. Both APIs now accept valid keys without direction;
this expands accepted input, and these keys expose an empty `Separator` in JSON
while rendering canonically with `.desc`.
The aggregate API retains mixed separators and duplicates as parser metadata;
it does not establish endpoint support, server ordering semantics, field
eligibility, normalization, or execution equivalence. Both sort APIs are
standalone; filter analysis and pipeline parsing do not consume them.

## Classic API property-count check

`ClassifyClassicAPIPropertyLimit(ctx, query)` is an opt-in check for the
20-property ceiling documented by the [CrowdStrike FQL guide](https://developer.crowdstrike.com/api-reference/falcon-query-language/#data-types-and-restrictions).
It examines field conditions in the parsed filter expression only; pipe
arguments are excluded. It reports `within_limit` when field occurrences are
at most 20, `exceeds_limit` when more than 20 case-insensitively distinct
documented classic property paths establish a lower bound above 20, and
`indeterminate` when repeated names or Event Search indexed/hash-prefixed paths
leave the property count ambiguous. The result exposes both `Occurrences` and
`DistinctClassicNames`. Parse errors are returned in `ParseErrors` with status
`parse_error`. The parser's input-size and nesting bounds (`MaxInputSize` and
`MaxDepth`) keep parsing finite; parsing itself is not context-interruptible.
The context is checked before and after parsing and during the AST walk.

This check does not claim that a complete query is valid. In particular, it
does not validate dialect compatibility, Event Search extensions, endpoint
schemas, operators, pipes, or collection-specific rules. Callers must perform
those checks separately. `Parse`, `ExtractConditions`, and `AnalyzeQuery` do
not apply this property-count check.

## Adopting bracket provenance

Both bracketed RHS values and merged scalar ORs still populate `Value` and
`Alternatives` as before. Consumers must explicitly read `Bracketed` to preserve
that distinction and the documented singleton string exact-match intent. Targets
that cannot preserve bracket intent should report the limitation; endpoint
restrictions and unsupported combinations need explicit handling. Consumers
reading only `Value` and `Alternatives` do not gain these matching semantics
automatically.

Bracketed condition JSON includes `"bracketed": true`, even when empty alternatives
are omitted. Parsed conditions also include `"rhs"`; non-bracketed conditions
omit the false bracket flag.
For legacy or manually built conditions, false only means no provenance was
supplied; do not infer brackets from `Alternatives`. External unkeyed Go
`Condition` struct literals may need updating; prefer keyed literals.

This parser metadata change requires separate consumer adoption. It does not
change endpoint evaluation or update downstream dependencies.

## Query corpus

Platform fixtures and documented classic-FQL API examples exercise Event Search
filters, nested and bracketed field paths, scalar and list values, comparisons,
negation, Boolean grouping, pipes, and wildcard matching. Tests assert parsed
AST and extraction results rather than counting template-generated queries.

## License

AGPL-3.0 — see [LICENSE](LICENSE).

`NormalizeQuery` strips complete outer three-backtick Markdown wrappers only
when the closing marker occupies the final line outside a quoted value.
Fence-looking text inside literals, unmatched markers, and markers followed by
query text remain present for parsing; normalization never discards an authored
suffix. Unknown opening info text retains its existing best-effort handling.
Parsing and extraction do not call normalization automatically.

## Real-query inventory and readiness

The fixed inventory in `.github/real-query-corpus.json` records the ten existing
`TestPlatformCorpus` occurrences and both public APIs. The source projections for both APIs are checked against independently reviewed
expectations. Four occurrences match current external publications; six have only
fixture provenance. Original capture versions remain unresolved for all ten.
Package extensions, including indexed paths, bare tilde and command pipes, are
not claims of vendor endpoint semantics.
The inventory gate checks the declared input hashes and complete result matrix;
it does not establish that the source contains every real-world FQL query.
Error-free results establish only this parser's token-EOF consumption, not
validation of raw pipe arguments or Falcon endpoint behavior.

With parser-testkit checked out at `f56fcbfbd81b05166f0feb9769914ab2c701f160`,
run the strict readiness gate (currently nonzero because original provenance remains unresolved):

```sh
mkdir -p compatibility
FQL_COMPATIBILITY_RESULTS=compatibility/results.jsonl go test -count=1 -run '^TestCompatibilityReport$' .
python3 /path/to/parser-testkit/scripts/compatibility_report.py --root . \
  --manifest .github/real-query-corpus.json --results compatibility/results.jsonl \
  --output compatibility/strict.json --revision "$(git rev-parse HEAD)" --gate strict
```

### Pinned provider-guide projection gate

The CI gate checks all 22 valid filter occurrences (19 distinct inputs) in the
[pinned CrowdStrike Terraform provider guide](https://github.com/CrowdStrike/terraform-provider-crowdstrike/blob/a8b500fff2c05505a5746c9992f87792a3c54ea0/docs/guides/falcon-query-language.md).
Both public APIs are compared against independently authored complete native JSON
projections, for 44 cells. The shared strict verifier independently compares each
complete raw result against the pinned expectation artifact and requires its pinned
review evidence. This checks source projection, not Falcon endpoint
acceptance, field support, coercion, or event matching. The guide's invalid
`!environment:'prod'` placement is separately retained as a mandatory two-API
profile control: the native dialect intentionally accepts unary `!`. Accounting
therefore covers 23 source occurrences and 46 API cells, with the control outside
the valid-subset gate. The existing 10-query inventory retains unresolved
provenance and does not establish overall real-world correctness.
