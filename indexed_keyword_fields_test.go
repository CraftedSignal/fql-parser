package fql

import "testing"

// Bracket field paths are part of the parser's Event Search dialect. A full
// field/operator lookahead must take priority over contextual NOT, just as it
// does for AND and OR, including when the keyword starts an indexed path.
func TestIndexedNOTFieldIsNotUnaryNegation(t *testing.T) {
	for _, field := range []string{"NOT[0]", "not[]", "NoT[0].name"} {
		for _, prefix := range []string{"", "a:1 ", "a:1 OR ", "a:1 AND ", "!"} {
			query := prefix + field + ":'value'"
			t.Run(query, func(t *testing.T) {
				parsed, err := Parse(query)
				if err != nil {
					t.Fatalf("indexed keyword field rejected: %v", err)
				}
				canonical := parsed.String()
				if _, err := Parse(canonical); err != nil {
					t.Fatalf("canonical %q: %v", canonical, err)
				}
				for _, result := range []*ParseResult{ExtractConditions(query), ExtractConditions(canonical)} {
					if len(result.Errors) != 0 || len(result.Conditions) == 0 {
						t.Fatalf("extraction: %+v", result)
					}
					condition := result.Conditions[len(result.Conditions)-1]
					if condition.Field != field || condition.Negated != (prefix == "!") || condition.Value != "value" {
						t.Fatalf("field interpreted as negation: %+v", condition)
					}
				}
				semantic := AnalyzeQuery(query)
				if len(semantic.Errors) != 0 || semantic.Conditions[len(semantic.Conditions)-1].Field != field {
					t.Fatalf("semantic: %+v", semantic)
				}
			})
		}
	}
}

func TestNOTBeforeIndexedKeywordField(t *testing.T) {
	for _, query := range []string{"NOT NOT[0]:'value'", "NOT (NOT[0]:'value')"} {
		parsed, err := Parse(query)
		if err != nil {
			t.Fatal(err)
		}
		for _, input := range []string{query, parsed.String()} {
			result := ExtractConditions(input)
			if len(result.Errors) != 0 || len(result.Conditions) != 1 || result.Conditions[0].Field != "NOT[0]" || !result.Conditions[0].Negated {
				t.Fatalf("unary NOT lost: %+v", result)
			}
		}
	}
	for _, query := range []string{"NOT[0]:", "NOT[]", "NOT [0]:1", "NOT[0]:1 OR"} {
		if _, err := Parse(query); err == nil {
			t.Errorf("malformed query accepted: %q", query)
		}
	}
}
