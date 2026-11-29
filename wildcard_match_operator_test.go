package fql

import (
	"reflect"
	"strings"
	"testing"
)

// CrowdStrike documents ~* and ~*! as case-insensitive wildcard operators.
// https://github.com/CrowdStrike/terraform-provider-crowdstrike/blob/main/docs/guides/falcon-query-language.md
func TestClassicCaseInsensitiveWildcardOperators(t *testing.T) {
	for _, op := range []string{":~*", ":~*!"} {
		for _, prefix := range []string{"", "!", "NOT "} {
			query := prefix + `name` + op + `'*PROD*'`
			q, err := Parse(query)
			if err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			if _, err := ParseExpression(query); err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{query, q.String()} {
				r := ExtractConditions(text)
				if len(r.Errors) != 0 || len(r.Searches) != 0 || len(r.Conditions) != 1 {
					t.Fatalf("%s: %+v", text, r)
				}
				c := r.Conditions[0]
				if c.Field != "name" || c.Operator != op || c.Value != "*PROD*" || !c.CaseInsensitive || c.Negated != (prefix != "") || c.Bracketed || c.RHS == nil || c.RHS.Kind != OperandString || c.RHS.Value != "*PROD*" {
					t.Errorf("%s: %+v", text, c)
				}
				s := AnalyzeQuery(text)
				if len(s.Errors) != 0 || !reflect.DeepEqual(s.Conditions, r.Conditions) || s.Expression == nil {
					t.Errorf("semantic %s: %+v", text, s)
				}
				leaf := s.Expression
				wantNegated := prefix != ""
				if leaf.Operator == "not" {
					if prefix != "NOT " || len(leaf.Children) != 1 {
						t.Fatalf("lost NOT: %+v", leaf)
					}
					leaf = leaf.Children[0]
					wantNegated = false
				}
				if leaf.Condition == nil || leaf.Condition.Operator != op || !leaf.Condition.CaseInsensitive || leaf.Condition.Negated != wantNegated {
					t.Errorf("leaf %s: %+v", text, leaf)
				}
			}
		}
	}
}

func TestWildcardOperatorNegativeOrIsNotMerged(t *testing.T) {
	for _, op := range []string{":~*!", ":!~", ":!"} {
		r := ExtractConditions(`name` + op + `'*A*',name` + op + `'*B*'`)
		s := AnalyzeQuery(`name` + op + `'*A*',name` + op + `'*B*'`)
		if len(r.Errors) != 0 || len(r.Conditions) != 2 || len(r.Conditions[0].Alternatives) != 0 || len(s.Errors) != 0 || s.Expression == nil || s.Expression.Operator != "or" || len(s.Expression.Children) != 2 {
			t.Errorf("%s: %+v semantic %+v", op, r, s)
		}
	}
}

func TestWildcardOperatorBoundaries(t *testing.T) {
	for _, tc := range []struct {
		q, op, value string
		searches     int
	}{
		{`name:~* 'term'`, ":~", "*", 1},
		{`name:~*`, ":~", "*", 0},
		{`name:~* !'term'`, ":~", "*", 1},
		{`name:~'term'`, ":~", "term", 0},
		{`name:*'*term*'`, ":*", "*term*", 0},
		{`name:~'*term*'`, ":~", "*term*", 0},
	} {
		r := ExtractConditions(tc.q)
		if len(r.Errors) != 0 || len(r.Conditions) != 1 || r.Conditions[0].Operator != tc.op || r.Conditions[0].Value != tc.value || len(r.Searches) != tc.searches {
			t.Errorf("%s: %+v", tc.q, r)
		}
	}
	for _, q := range []string{`name:~*! 'term'`, `name:~**'term'`, `name:~*!`, `name:~*['term']`} {
		if _, err := Parse(q); err == nil {
			t.Errorf("accepted malformed operator %s", q)
		}
	}
	// Existing input and group-depth bounds apply before/around new operators.
	if r := ExtractConditions(strings.Repeat(" ", MaxInputSize) + `name:~*'x'`); len(r.Errors) == 0 {
		t.Fatal("input bound bypassed")
	}
	if r := AnalyzeQuery(strings.Repeat("(", MaxDepth+1) + `name:~*!'x'` + strings.Repeat(")", MaxDepth+1)); len(r.Errors) == 0 {
		t.Fatal("depth bound bypassed")
	}
}

func TestWildcardOperatorBooleanTruthTables(t *testing.T) {
	cases := []struct {
		query string
		want  func(bool, bool) bool
	}{
		{`name:~*'*A*',name:~*'*B*'`, func(a, b bool) bool { return a || b }},
		{`name:~*!'*A*',name:~*!'*B*'`, func(a, b bool) bool { return !a || !b }},
		{`name:~*!'*A*'+name:~*!'*B*'`, func(a, b bool) bool { return !a && !b }},
		{`NOT (name:~*!'*A*',name:~*!'*B*')`, func(a, b bool) bool { return a && b }},
	}
	var evaluate func(*SemanticExpression, string) bool
	evaluate = func(e *SemanticExpression, value string) bool {
		switch e.Operator {
		case "condition":
			c := e.Condition
			match := strings.Contains(strings.ToLower(value), strings.ToLower(strings.Trim(c.Value, "*")))
			if c.Operator == ":~*!" {
				match = !match
			} else if c.Operator != ":~*" {
				t.Fatalf("unexpected operator %s", c.Operator)
			}
			return match != c.Negated
		case "not":
			return !evaluate(e.Children[0], value)
		case "group":
			return evaluate(e.Children[0], value)
		case "or":
			return evaluate(e.Children[0], value) || evaluate(e.Children[1], value)
		case "and":
			return evaluate(e.Children[0], value) && evaluate(e.Children[1], value)
		default:
			t.Fatalf("unexpected expression %+v", e)
			return false
		}
	}
	for _, tc := range cases {
		q, err := Parse(tc.query)
		if err != nil {
			t.Fatal(err)
		}
		for _, query := range []string{tc.query, q.String()} {
			s := AnalyzeQuery(query)
			if len(s.Errors) != 0 || s.Expression == nil {
				t.Fatal(s)
			}
			for _, value := range []string{"none", "a", "B", "aB"} {
				a, b := strings.Contains(strings.ToLower(value), "a"), strings.Contains(strings.ToLower(value), "b")
				if got := evaluate(s.Expression, value); got != tc.want(a, b) {
					t.Errorf("%s on %s: got %v", query, value, got)
				}
			}
		}
	}
}
