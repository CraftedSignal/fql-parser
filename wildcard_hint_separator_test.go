package fql

import (
	"reflect"
	"testing"
)

// A wildcard hint directly precedes a quoted value. A separated quote is a
// second search term under this parser's whitespace-conjunction extension.
func TestWildcardHintRequiresAdjacentQuotedValue(t *testing.T) {
	for _, separator := range []string{" ", "\t", "\r\n", "\u00a0", "\u2003"} {
		for _, term := range []string{`'needle'`, `"needle"`} {
			query := `hostname:*` + separator + term
			t.Run(query, func(t *testing.T) {
				q, err := Parse(query)
				if err != nil {
					t.Fatalf("Parse: %v", err)
				}
				if _, err := ParseExpression(query); err != nil {
					t.Fatalf("ParseExpression: %v", err)
				}
				for _, source := range []string{query, q.String()} {
					parsed, semantic := ExtractConditions(source), AnalyzeQuery(source)
					if len(parsed.Errors) != 0 || len(semantic.Errors) != 0 {
						t.Fatalf("%q: errors %v / %v", source, parsed.Errors, semantic.Errors)
					}
					if len(parsed.Conditions) != 1 || parsed.Conditions[0].Operator != ":" || parsed.Conditions[0].Value != "*" || !reflect.DeepEqual(parsed.Searches, []string{"needle"}) {
						t.Errorf("%q: extraction = %+v", source, parsed)
					}
					if len(semantic.Conditions) != 1 || semantic.Conditions[0].Operator != ":" || semantic.Conditions[0].Value != "*" || !reflect.DeepEqual(semantic.Searches, []string{"needle"}) {
						t.Errorf("%q: semantics = %+v", source, semantic)
					}
					if e := semantic.Expression; e == nil || e.Operator != "and" || len(e.Children) != 2 || e.Children[0].Operator != "condition" || e.Children[1].Operator != "search" || e.Children[1].Search == nil || e.Children[1].Search.Term != "needle" {
						t.Errorf("%q: lost conjunction with search: %+v", source, e)
					}
				}
			})
		}
	}
}

func TestAdjacentWildcardHintStillAppliesToQuotedValue(t *testing.T) {
	for _, query := range []string{`hostname:*'needle*'`, `hostname:*"needle*"`} {
		r := AnalyzeQuery(query)
		if len(r.Errors) != 0 || len(r.Conditions) != 1 || r.Conditions[0].Operator != ":*" || r.Conditions[0].Value != "needle*" || len(r.Searches) != 0 || r.Expression == nil || r.Expression.Operator != "condition" {
			t.Errorf("%q: adjacent hint changed: %+v", query, r)
		}
	}
}
