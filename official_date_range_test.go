package fql

import (
	"encoding/json"
	"reflect"
	"testing"
)

// CrowdStrike's provider guide illustrates a day as two ANDed comparisons on
// one property, not a list, OR union, or date arithmetic expression:
// https://github.com/CrowdStrike/terraform-provider-crowdstrike/blob/main/docs/guides/falcon-query-language.md#date-syntax
func TestOfficialBoundedDateRange(t *testing.T) {
	const query = `created_at:>='2026-02-08'+created_at:<'2026-02-09'`
	parsed, err := Parse(query)
	if err != nil {
		t.Fatal(err)
	}
	expression, err := ParseExpression(query)
	if err != nil || !reflect.DeepEqual(expression, parsed.Expr) {
		t.Fatalf("expression AST: %#v, %v", expression, err)
	}
	conjunction, ok := parsed.Expr.(*AndExpr)
	if !ok || len(conjunction.Terms) != 2 {
		t.Fatalf("range Boolean AST: %#v", parsed.Expr)
	}
	flat, semantic := ExtractConditions(query), AnalyzeQuery(query)
	if len(flat.Errors) != 0 || len(semantic.Errors) != 0 || len(flat.Conditions) != 2 || len(semantic.Conditions) != 2 || !reflect.DeepEqual(flat.Fields, []string{"created_at"}) || len(flat.Searches) != 0 || len(semantic.Searches) != 0 {
		t.Fatalf("range extraction: %+v / %+v", flat, semantic)
	}
	if semantic.Expression == nil || semantic.Expression.Operator != "and" || len(semantic.Expression.Children) != 2 {
		t.Fatalf("range tree: %+v", semantic.Expression)
	}
	for i, want := range []struct{ op, value, source string }{{":>=", "2026-02-08", `'2026-02-08'`}, {":<", "2026-02-09", `'2026-02-09'`}} {
		native, ok := conjunction.Terms[i].(*ConditionExpr)
		if !ok || native.Field != "created_at" || native.Operator != want.op || !native.Value.Quoted || native.Value.Source != want.source || native.Value.Scalar != want.value || native.Value.IsList() {
			t.Fatalf("range AST operand %d: %#v", i, conjunction.Terms[i])
		}
		leaf := semantic.Expression.Children[i]
		if leaf.Operator != "condition" || leaf.Condition == nil {
			t.Fatalf("range leaf %d: %+v", i, leaf)
		}
		for _, c := range []Condition{flat.Conditions[i], semantic.Conditions[i], *leaf.Condition} {
			if c.Field != "created_at" || c.Operator != want.op || c.Value != want.value || c.Negated || c.Bracketed || len(c.Alternatives) != 0 || c.RHS == nil || c.RHS.Kind != OperandString || c.RHS.Value != want.value || c.RHS.Source != want.source {
				t.Fatalf("range operand %d: %+v", i, c)
			}
		}
	}
	round, err := Parse(parsed.String())
	if err != nil || !reflect.DeepEqual(withoutASTSource(parsed), withoutASTSource(round)) || !reflect.DeepEqual(withoutSemanticSource(semantic), withoutSemanticSource(AnalyzeQuery(parsed.String()))) {
		t.Fatalf("canonical range changed semantics: %s (%v)", parsed.String(), err)
	}
	for _, value := range []any{flat, semantic} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		switch original := value.(type) {
		case *ParseResult:
			var decoded ParseResult
			if err := json.Unmarshal(encoded, &decoded); err != nil || !reflect.DeepEqual(original, &decoded) {
				t.Fatalf("extracted range JSON: %v", err)
			}
		case *SemanticQuery:
			var decoded SemanticQuery
			if err := json.Unmarshal(encoded, &decoded); err != nil || !reflect.DeepEqual(original, &decoded) {
				t.Fatalf("semantic range JSON: %v", err)
			}
		}
	}
	// An OR between the same bounds must not acquire the range's AND tree.
	alternate := AnalyzeQuery(`created_at:>='2026-02-08',created_at:<'2026-02-09'`)
	if len(alternate.Errors) != 0 || alternate.Expression == nil || alternate.Expression.Operator != "or" || reflect.DeepEqual(alternate.Expression, semantic.Expression) {
		t.Fatal("range conjunction lost Boolean identity")
	}
}
