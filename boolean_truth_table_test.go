package fql

import "testing"

// Falcon's classic filter syntax uses + for AND and comma for OR. This
// bounded oracle tests present string fields using independent truth functions;
// it deliberately does not assign endpoint-specific meaning to list operands.
// https://developer.crowdstrike.com/api-reference/falcon-query-language/
func TestBooleanSemanticTruthTables(t *testing.T) {
	cases := []struct {
		name, query string
		want        func(a, b, c bool) bool
	}{
		{"and before or", `a:'on'+b:'on',c:'on'`, func(a, b, c bool) bool { return a && b || c }},
		{"or before trailing and", `a:'on',b:'on'+c:'on'`, func(a, b, c bool) bool { return a || b && c }},
		{"grouped disjunction", `(a:'on',b:'on')+c:'on'`, func(a, b, c bool) bool { return (a || b) && c }},
		{"grouped conjunction", `a:'on'+(b:'on',c:'on')`, func(a, b, c bool) bool { return a && (b || c) }},
		{"negated field", `!a:'on'+b:'on'`, func(a, b, c bool) bool { return !a && b }},
		{"negated group", `!(a:'on'+b:'on'),c:'on'`, func(a, b, c bool) bool { return !a || !b || c }},
		{"negative disjunction", `!(a:'on',b:'on')+c:'on'`, func(a, b, c bool) bool { return !a && !b && c }},
		{"double negative", `NOT NOT a:'on'`, func(a, b, c bool) bool { return a }},
		{"de morgan or", `NOT a:'on' OR NOT b:'on'`, func(a, b, c bool) bool { return !a || !b }},
		{"keyword precedence", `a:'on' OR b:'on' AND c:'on'`, func(a, b, c bool) bool { return a || b && c }},
		{"implicit and", `a:'on' b:'on',c:'on'`, func(a, b, c bool) bool { return a && b || c }},
		{"contradiction", `a:'on'+!a:'on'`, func(a, b, c bool) bool { return false }},
		{"tautology", `a:'on',!a:'on'`, func(a, b, c bool) bool { return true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := Parse(tc.query)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.query, err)
			}
			canonical := parsed.String()
			for _, text := range []string{tc.query, canonical} {
				result := AnalyzeQuery(text)
				if len(result.Errors) != 0 {
					t.Fatalf("analyze %q: %v", text, result.Errors)
				}
				for bits := 0; bits < 8; bits++ {
					fields := map[string]bool{"a": bits&1 != 0, "b": bits&2 != 0, "c": bits&4 != 0}
					got := evaluateBooleanOracle(t, result.Expression, fields)
					want := tc.want(fields["a"], fields["b"], fields["c"])
					if got != want {
						t.Fatalf("query %q assignment %03b: got %v want %v", text, bits, got, want)
					}
				}
			}
		})
	}
}

// TestRetainedProviderGuidePositiveEqualityAlternatives independently checks
// the guide's documented filter using present scalar strings. The expected
// rows come from the prose "Groups that are dev or test, and are also moderate
// impact" and its positive equality/Boolean operator definitions, not from
// parser conditions or a normalized rendering.
// Source: testdata/provider-guide.md:170 (pinned CrowdStrike provider guide).
func TestRetainedProviderGuidePositiveEqualityAlternatives(t *testing.T) {
	query := `(environment:'dev',environment:'test')+business_impact:'moderate'`
	rows := []struct {
		environment, impact string
		want                bool
	}{
		{"dev", "moderate", true},
		{"dev", "low", false},
		{"test", "moderate", true},
		{"test", "low", false},
		{"prod", "moderate", false},
		{"prod", "low", false},
	}
	result := AnalyzeQuery(query)
	if len(result.Errors) != 0 || result.ExpressionIncomplete || result.Expression == nil {
		t.Fatalf("analysis errors=%v incomplete=%t expression=%#v", result.Errors, result.ExpressionIncomplete, result.Expression)
	}
	if result.Expression.Operator != "and" || len(result.Expression.Children) != 2 {
		t.Fatalf("expression=%#v, want grouped OR followed by AND", result.Expression)
	}
	for _, row := range rows {
		values := map[string]string{
			"environment":     row.environment,
			"business_impact": row.impact,
		}
		got := evaluateRetainedStringEquality(t, result.Expression, values)
		if got != row.want {
			t.Errorf("environment=%q business_impact=%q: got %t want %t", row.environment, row.impact, got, row.want)
		}
	}
}

func evaluateRetainedStringEquality(t *testing.T, expression *SemanticExpression, values map[string]string) bool {
	t.Helper()
	if expression == nil {
		t.Fatal("nil expression")
		return false
	}
	switch expression.Operator {
	case "condition":
		condition := expression.Condition
		if condition == nil || condition.Operator != ":" || condition.Negated || len(condition.Alternatives) != 0 || len(expression.Children) != 0 {
			t.Fatalf("expected a positive scalar string equality leaf, got %#v", expression)
		}
		actual, ok := values[condition.Field]
		if !ok {
			t.Fatalf("unexpected equality field %q", condition.Field)
		}
		return actual == condition.Value
	case "group":
		if len(expression.Children) != 1 {
			t.Fatalf("group has %d children, want 1", len(expression.Children))
		}
		return evaluateRetainedStringEquality(t, expression.Children[0], values)
	case "and", "or":
		if len(expression.Children) < 2 {
			t.Fatalf("%s has %d children, want at least 2", expression.Operator, len(expression.Children))
		}
		got := expression.Operator == "and"
		for _, child := range expression.Children {
			value := evaluateRetainedStringEquality(t, child, values)
			if expression.Operator == "and" {
				got = got && value
			} else {
				got = got || value
			}
		}
		return got
	default:
		t.Fatalf("unexpected expression operator %q", expression.Operator)
		return false
	}
}

func evaluateBooleanOracle(t *testing.T, e *SemanticExpression, fields map[string]bool) bool {
	t.Helper()
	if e == nil {
		t.Fatal("missing expression")
		return false
	}
	switch e.Operator {
	case "condition":
		if e.Condition == nil || e.Condition.Operator != ":" || e.Condition.Value != "on" || len(e.Condition.Alternatives) != 0 || len(e.Children) != 0 {
			t.Fatalf("unexpected condition %#v", e)
		}
		value, ok := fields[e.Condition.Field]
		if !ok {
			t.Fatalf("unexpected field %q", e.Condition.Field)
		}
		if e.Condition.Negated {
			return !value
		}
		return value
	case "group", "not":
		if len(e.Children) != 1 {
			t.Fatalf("%s requires one child", e.Operator)
		}
		result := evaluateBooleanOracle(t, e.Children[0], fields)
		if e.Operator == "not" {
			return !result
		}
		return result
	case "and", "or":
		if len(e.Children) < 2 {
			t.Fatalf("%s requires multiple children", e.Operator)
		}
		result := e.Operator == "and"
		for _, child := range e.Children {
			value := evaluateBooleanOracle(t, child, fields)
			if e.Operator == "and" {
				result = result && value
			} else {
				result = result || value
			}
		}
		return result
	default:
		t.Fatalf("unsupported expression operator %q", e.Operator)
		return false
	}
}
