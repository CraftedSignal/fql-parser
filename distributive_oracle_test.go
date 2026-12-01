package fql_test

import (
	"encoding/json"
	"testing"

	fql "github.com/craftedsignal/fql-parser"
)

// CrowdStrike defines + as AND, comma as OR, and parentheses as grouping:
// https://developer.crowdstrike.com/api-reference/falcon-query-language/#complex-expressions
// Factoring repeats a predicate across branches; unlike formatting-only
// metamorphisms, it changes tree shape and the number of authored conditions.
// Events below have present string fields, with no endpoint-specific lists,
// stemming, or missing/null-field behavior assumed.
func TestFactoredAndDistributedBooleanExpressions(t *testing.T) {
	cases := []struct {
		name     string
		forms    []string
		distinct string
		want     func(a, b, c bool) bool
	}{
		{"and over or", []string{`(a:'on'+(b:'on',c:'on'))`, `((a:'on'+b:'on'),(a:'on'+c:'on'))`}, `(a:'on'+(b:'on'+c:'on'))`, func(a, b, c bool) bool { return a && (b || c) }},
		{"or over and", []string{`(a:'on',(b:'on'+c:'on'))`, `((a:'on',b:'on')+(a:'on',c:'on'))`}, `(a:'on',(b:'on',c:'on'))`, func(a, b, c bool) bool { return a || (b && c) }},
		{"not-equal atom", []string{`(a:!'on'+(b:'on',c:'on'))`, `((a:!'on'+b:'on'),(a:!'on'+c:'on'))`}, `(a:!'on'+(b:'on'+c:'on'))`, func(a, b, c bool) bool { return !a && (b || c) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, query := range append(append([]string{}, tc.forms...), tc.distinct) {
				got := fql.AnalyzeQuery(query)
				if len(got.Errors) != 0 || got.Expression == nil {
					t.Fatalf("query %q: errors %v", query, got.Errors)
				}
				raw, err := json.Marshal(got)
				if err != nil {
					t.Fatal(err)
				}
				var decoded fql.SemanticQuery
				if err := json.Unmarshal(raw, &decoded); err != nil {
					t.Fatal(err)
				}
				different := false
				for _, view := range []*fql.SemanticQuery{got, &decoded} {
					for bits := 0; bits < 8; bits++ {
						a, b, c := bits&1 != 0, bits&2 != 0, bits&4 != 0
						actual := evalDistributed(t, view.Expression, map[string]bool{"a": a, "b": b, "c": c})
						want := tc.want(a, b, c)
						if query == tc.distinct {
							different = different || actual != want
							continue
						}
						if actual != want {
							t.Fatalf("query %q assignment %03b: got %t want %t", query, bits, actual, want)
						}
					}
				}
				if query == tc.distinct && !different {
					t.Fatalf("negative control %q is indistinguishable", query)
				}
			}
		})
	}
}

// Evaluate only documented classic equality and not-equal leaves in the
// public expression. The input map gives their equality truth values directly.
func evalDistributed(t *testing.T, e *fql.SemanticExpression, facts map[string]bool) bool {
	t.Helper()
	if e == nil {
		t.Fatal("missing expression")
	}
	switch e.Operator {
	case "condition":
		c := e.Condition
		if c == nil || c.RHS == nil || c.RHS.Kind != fql.OperandString || c.RHS.Value != "on" || c.Negated || c.Bracketed || c.CaseInsensitive || (c.Operator != ":" && c.Operator != ":!") {
			t.Fatalf("unexpected condition: %+v", c)
		}
		value, ok := facts[c.Field]
		if !ok {
			t.Fatalf("unexpected field %q", c.Field)
		}
		if c.Operator == ":!" {
			return !value
		}
		return value
	case "group":
		if len(e.Children) != 1 {
			t.Fatalf("invalid group: %+v", e)
		}
		return evalDistributed(t, e.Children[0], facts)
	case "and", "or":
		if len(e.Children) < 2 {
			t.Fatalf("invalid boolean group: %+v", e)
		}
		result := e.Operator == "and"
		for _, child := range e.Children {
			value := evalDistributed(t, child, facts)
			if e.Operator == "and" {
				result = result && value
			} else {
				result = result || value
			}
		}
		return result
	default:
		t.Fatalf("unexpected expression operator %q", e.Operator)
		return false
	}
}
