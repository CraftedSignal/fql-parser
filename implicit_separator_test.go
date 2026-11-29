package fql

import (
	"reflect"
	"strings"
	"testing"
)

// Classic FQL joins constraints with + or comma. This parser also supports
// whitespace-adjacent terms, but must not invent AND inside glued operands.
// https://developer.crowdstrike.com/api-reference/falcon-query-language/#filtering-using-multiple-properties-and-conditions
func TestImplicitAndRequiresSourceSeparator(t *testing.T) {
	for _, query := range []string{
		`hostname:'prod*'junk`, `hostname:'prod*'other:'x'`,
		`hostname:'prod*'"other"`, `hostname:'prod*''other'`,
		`hostname:['prod*']other:'x'`, `hostname:[]other:'x'`,
		`(hostname:'prod*')other:'x'`, `(hostname:'prod*')(other:'x')`,
		`hostname:'prod*'(other:'x')`, `hostname:'prod*'!other:'x'`,
		`hostname:'prod*'NOT other:'x'`, `hostname:'prod*'AND:'x'`,
		`'first''second'`, `first'second'`, `hostname:'café'other:'x'`,
	} {
		t.Run(query, func(t *testing.T) {
			if _, err := Parse(query); err == nil {
				t.Error("Parse silently inserted AND")
			}
			if _, err := ParseExpression(query); err == nil {
				t.Error("ParseExpression silently inserted AND")
			}
			for api, errors := range map[string][]string{"extract": ExtractConditions(query).Errors, "analyze": AnalyzeQuery(query).Errors} {
				if len(errors) == 0 {
					t.Errorf("%s silently inserted AND", api)
				} else if !strings.Contains(strings.Join(errors, " "), "separator") {
					t.Errorf("%s missing separator diagnostic: %v", api, errors)
				}
			}
		})
	}
}

func TestImplicitAndSeparatorControls(t *testing.T) {
	for _, space := range []string{" ", "\t", "\r\n", "\f", "\u00a0", "\u2003", "\u3000"} {
		for _, pair := range [][2]string{
			{`hostname:'prod*'`, `other:'x'`}, {`hostname:'café'`, `other:'x'`}, {`hostname:['prod*']`, `other:'x'`},
			{`(hostname:'prod*')`, `(other:'x')`}, {`hostname:'prod*'`, `(other:'x')`},
			{`hostname:'prod*'`, `!other:'x'`}, {`hostname:'prod*'`, `NOT other:'x'`},
			{`hostname:'prod*'`, `AND:'x'`}, {`'first'`, `'second'`},
		} {
			assertSeparatorRoundTrip(t, pair[0]+space+pair[1])
		}
	}
	// Explicit operators supply the separator; their existing punctuation and
	// keyword adjacency to quoted values and parentheses remains supported.
	for _, query := range []string{
		`hostname:'prod*'+other:'x'`, `hostname:'prod*',other:'x'`,
		`(hostname:'prod*')+(other:'x')`, `(hostname:'prod*'),(other:'x')`,
		`hostname:'prod*'AND other:'x'`, `hostname:'prod*'OR other:'x'`,
		`(hostname:'prod*')AND(other:'x')`, `(hostname:'prod*')OR(other:'x')`,
		`hostname:*'prod*'`, `n:+42`, `n:1e+3`, `hostname:'prod*'|timerange(24h)`,
	} {
		assertSeparatorRoundTrip(t, query)
	}
}

func assertSeparatorRoundTrip(t *testing.T, query string) {
	t.Helper()
	q, err := Parse(query)
	if err != nil {
		t.Fatalf("valid %q: %v", query, err)
	}
	if _, err := ParseExpression(query); err != nil && !strings.Contains(query, "|") {
		t.Fatalf("valid expression %q: %v", query, err)
	}
	extracted, semantic := ExtractConditions(query), AnalyzeQuery(query)
	if len(extracted.Errors)+len(semantic.Errors) != 0 {
		t.Fatalf("valid %q: %v / %v", query, extracted.Errors, semantic.Errors)
	}
	round, err := Parse(q.String())
	if err != nil || round.String() != q.String() {
		t.Fatalf("roundtrip %q: %v", query, err)
	}
	canonical := AnalyzeQuery(q.String())
	if !reflect.DeepEqual(withoutSemanticSource(semantic).Conditions, withoutSemanticSource(canonical).Conditions) || !reflect.DeepEqual(semantic.Searches, canonical.Searches) || !reflect.DeepEqual(semantic.Pipes, canonical.Pipes) {
		t.Fatalf("semantic roundtrip %q changed", query)
	}
}
