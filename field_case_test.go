package fql

import (
	"reflect"
	"testing"
)

// Falcon's FQL guide says property keys are typically case-sensitive:
// https://developer.crowdstrike.com/api-reference/falcon-query-language/
func TestFieldIdentityPreservesCase(t *testing.T) {
	query := `hostname:'one',Hostname:'two',hostname:'three'`
	extracted, semantic := ExtractConditions(query), AnalyzeQuery(query)
	for name, got := range map[string]*ParseResult{"extract": extracted, "semantic": {Conditions: semantic.Conditions, Fields: semantic.Fields, Errors: semantic.Errors}} {
		if len(got.Errors) != 0 {
			t.Fatalf("%s: %v", name, got.Errors)
		}
		if !reflect.DeepEqual(got.Fields, []string{"hostname", "Hostname"}) {
			t.Errorf("%s fields = %v", name, got.Fields)
		}
		if len(got.Conditions) != 3 || got.Conditions[0].Field != "hostname" || got.Conditions[1].Field != "Hostname" || got.Conditions[2].Field != "hostname" {
			t.Errorf("%s collapsed distinct properties: %+v", name, got.Conditions)
		}
	}
	conditions := []Condition{{Field: "hostname", Value: "x"}, {Field: "Hostname", Value: "x"}, {Field: "hostname", Value: "x"}}
	if got := DeduplicateConditions(conditions); !reflect.DeepEqual(got, conditions[:2]) {
		t.Errorf("deduplication collapsed distinct properties: %+v", got)
	}
	same := ExtractConditions(`hostname:'one',hostname:'two'`)
	if len(same.Errors) != 0 || len(same.Conditions) != 1 || !reflect.DeepEqual(same.Conditions[0].Alternatives, []string{"one", "two"}) {
		t.Errorf("identical-property OR no longer merged: %+v", same)
	}
}

func TestParsePreservesAuthoredPropertySpelling(t *testing.T) {
	const query = `PLATFORM_NAME:'windows'`
	parsed, err := Parse(query)
	if err != nil {
		t.Fatalf("Parse(%q): %v", query, err)
	}
	condition, ok := parsed.Expr.(*ConditionExpr)
	if !ok {
		t.Fatalf("parsed expression = %T, want *ConditionExpr", parsed.Expr)
	}
	if condition.Field != "PLATFORM_NAME" {
		t.Errorf("AST field = %q, want authored spelling PLATFORM_NAME", condition.Field)
	}
	if got := parsed.String(); got != query {
		t.Errorf("Parse(...).String() = %q, want authored spelling %q", got, query)
	}
}
