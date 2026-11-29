package fql

import "testing"

func TestDanglingNOTIsReportedByAllQueryAPIs(t *testing.T) {
	for _, query := range []string{
		`NOT`, `not`, `a:'on' AND NOT`, `a:'on' OR NOT`, `a:'on'+NOT`, `a:'on',NOT`, `a:'on' NOT`, `NOT NOT`, `!NOT`,
		`(NOT)`, `(a:'on' AND NOT)`, `NOT()`, `NOT OR a:'on'`, `a:'on' AND NOT | timerange(24h)`,
	} {
		t.Run(query, func(t *testing.T) {
			if _, err := Parse(query); err == nil {
				t.Error("Parse accepted missing NOT operand")
			}
			if _, err := ParseExpression(query); err == nil {
				t.Error("ParseExpression accepted missing NOT operand")
			}
			if result := ExtractConditions(query); len(result.Errors) == 0 {
				t.Error("extraction accepted missing NOT operand")
			}
			if result := AnalyzeQuery(query); len(result.Errors) == 0 {
				t.Error("analysis accepted missing NOT operand")
			}
		})
	}
}

func TestNOTFieldAndNegationContextsRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		query, field string
		negated      bool
	}{
		{`NOT:'on'`, "NOT", false}, {`NOT[0]:'on'`, "NOT[0]", false}, {`!NOT:'on'`, "NOT", true},
		{`a:'on' AND NOT[]:'on'`, "NOT[]", false}, {`a:'on' OR NOT[0].name:'on'`, "NOT[0].name", false},
		{`NOT a:'on'`, "a", true}, {`NOT NOT a:'on'`, "a", false}, {`NOT !a:'on'`, "a", false},
		{`a:'on' AND NOT b:'on'`, "b", true}, {`a:'on' OR NOT b:'on'`, "b", true}, {`a:'on' NOT b:'on'`, "b", true},
	} {
		parsed, err := Parse(tc.query)
		if err != nil {
			t.Fatalf("%q: %v", tc.query, err)
		}
		for _, query := range []string{tc.query, parsed.String()} {
			if _, err := Parse(query); err != nil {
				t.Fatalf("roundtrip %q: %v", query, err)
			}
			extracted, semantic := ExtractConditions(query), AnalyzeQuery(query)
			for name, result := range map[string]struct {
				conditions []Condition
				errors     []string
			}{"extract": {extracted.Conditions, extracted.Errors}, "analyze": {semantic.Conditions, semantic.Errors}} {
				if len(result.errors) != 0 || len(result.conditions) == 0 {
					t.Fatalf("%s %q: %+v", name, query, result)
				}
				condition := result.conditions[len(result.conditions)-1]
				if condition.Field != tc.field || condition.Negated != tc.negated {
					t.Fatalf("%s %q: condition=%+v", name, query, condition)
				}
			}
		}
	}
}

func TestNOTSearchAndValueContextsRemainAvailable(t *testing.T) {
	for _, query := range []string{`'NOT'`, `"NOT"`, `NOT 'NOT'`, `NOT ordinary`, `ordinary`, `NOTHING`, `!"NOT"`, `a:NOT`, `a:'NOT'`} {
		parsed, err := Parse(query)
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		for _, input := range []string{query, parsed.String()} {
			if _, err := Parse(input); err != nil {
				t.Fatalf("roundtrip %q: %v", input, err)
			}
			if result := ExtractConditions(input); len(result.Errors) != 0 {
				t.Fatalf("extract %q: %v", input, result.Errors)
			}
			if result := AnalyzeQuery(input); len(result.Errors) != 0 {
				t.Fatalf("analyze %q: %v", input, result.Errors)
			}
		}
	}
}
