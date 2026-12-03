package fql

import (
	"reflect"
	"testing"
)

func TestFlatProjectionAppliesDeMorganConnectors(t *testing.T) {
	cases := []struct {
		name, query string
		want        []Condition
	}{
		{
			name:  "negated disjunction",
			query: `!(a:'x',b:'x')`,
			want: []Condition{
				{Field: "a", Operator: ":", Value: "x", Negated: true},
				{Field: "b", Operator: ":", Value: "x", Negated: true, LogicalOp: "AND"},
			},
		},
		{
			name:  "negated conjunction with negative operator",
			query: `NOT (a:'x'+b:!'x')`,
			want: []Condition{
				{Field: "a", Operator: ":", Value: "x", Negated: true},
				{Field: "b", Operator: ":!", Value: "x", Negated: true, LogicalOp: "OR"},
			},
		},
		{
			name:  "nested negation parity",
			query: `NOT (a:'x'+NOT (b:'x',c:'x'))`,
			want: []Condition{
				{Field: "a", Operator: ":", Value: "x", Negated: true},
				{Field: "b", Operator: ":", Value: "x", LogicalOp: "OR"},
				{Field: "c", Operator: ":", Value: "x", LogicalOp: "OR"},
			},
		},
		{
			name:  "double negation parity",
			query: `NOT NOT (a:'x',b:'x')`,
			want: []Condition{
				{Field: "a", Operator: ":", Value: "x"},
				{Field: "b", Operator: ":", Value: "x", LogicalOp: "OR"},
			},
		},
		{
			name:  "same field OR remains merged",
			query: `!(f:'x',f:'y')`,
			want: []Condition{
				{Field: "f", Operator: ":", Value: "x", Negated: true, Alternatives: []string{"x", "y"}},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			flat := ExtractConditions(tc.query)
			analyzed := AnalyzeQuery(tc.query)
			if len(flat.Errors) != 0 || len(analyzed.Errors) != 0 {
				t.Fatalf("unexpected errors: flat=%v analyzed=%v", flat.Errors, analyzed.Errors)
			}
			if got := legacyConditions(flat.Conditions); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ExtractConditions projection = %#v, want %#v", got, tc.want)
			}
			if got := legacyConditions(analyzed.Conditions); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("AnalyzeQuery projection = %#v, want %#v", got, tc.want)
			}
			if analyzed.Expression == nil {
				t.Fatal("AnalyzeQuery omitted the complete expression")
			}
			for bits := 0; bits < 8; bits++ {
				fields := map[string]string{}
				for i, field := range []string{"a", "b", "c"} {
					if bits&(1<<i) != 0 {
						fields[field] = "x"
					} else {
						fields[field] = "other"
					}
				}
				if tc.name == "same field OR remains merged" {
					fields["f"] = []string{"x", "y", "other"}[bits%3]
				}
				want := evalSemanticBoolean(t, analyzed.Expression, fields)
				if got := evalFlatBoolean(t, flat.Conditions, fields); got != want {
					t.Fatalf("flat projection differs from expression at assignment %03b: got %v want %v", bits, got, want)
				}
			}
		})
	}
}

func evalSemanticBoolean(t *testing.T, expression *SemanticExpression, fields map[string]string) bool {
	t.Helper()
	if expression == nil {
		t.Fatal("nil semantic expression")
	}
	switch expression.Operator {
	case "condition":
		if expression.Condition == nil {
			t.Fatal("condition node has no condition")
		}
		return evalConditionValue(*expression.Condition, fields)
	case "not", "group":
		if len(expression.Children) != 1 {
			t.Fatalf("%s node has %d children", expression.Operator, len(expression.Children))
		}
		value := evalSemanticBoolean(t, expression.Children[0], fields)
		if expression.Operator == "not" {
			return !value
		}
		return value
	case "and", "or":
		result := expression.Operator == "and"
		for _, child := range expression.Children {
			value := evalSemanticBoolean(t, child, fields)
			if expression.Operator == "and" {
				result = result && value
			} else {
				result = result || value
			}
		}
		return result
	default:
		t.Fatalf("unexpected semantic operator %q", expression.Operator)
		return false
	}
}

func evalFlatBoolean(t *testing.T, conditions []Condition, fields map[string]string) bool {
	t.Helper()
	if len(conditions) == 0 {
		t.Fatal("empty flat projection")
	}
	// Flat projection has no parentheses, so evaluate its advertised connector
	// sequence with the parser's AND-before-OR precedence.
	orTerms := []bool{}
	andTerm := evalConditionValue(conditions[0], fields)
	for _, condition := range conditions[1:] {
		value := evalConditionValue(condition, fields)
		switch condition.LogicalOp {
		case "AND":
			andTerm = andTerm && value
		case "OR":
			orTerms = append(orTerms, andTerm)
			andTerm = value
		default:
			t.Fatalf("unexpected flat connector %q", condition.LogicalOp)
		}
	}
	orTerms = append(orTerms, andTerm)
	for _, term := range orTerms {
		if term {
			return true
		}
	}
	return false
}

func evalConditionValue(condition Condition, fields map[string]string) bool {
	value := fields[condition.Field] == condition.Value
	if condition.Alternatives != nil {
		value = false
		for _, alternative := range condition.Alternatives {
			value = value || fields[condition.Field] == alternative
		}
	}
	if condition.Operator == ":!" {
		value = !value
	}
	if condition.Negated {
		value = !value
	}
	return value
}
