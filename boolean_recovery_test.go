package fql

import (
	"reflect"
	"strings"
	"testing"
)

func TestBooleanOperandRecoveryPreservesOwners(t *testing.T) {
	for _, filter := range []string{
		`a:1 +`, `a:1 OR`, `NOT`, `!`,
		`a:1 + + b:2`, `a:1 + , b:2`, `a:1 + OR b:2`,
		`a:1 AND AND b:2`, `a:1 OR OR b:2`, `a:1 + NOT OR b:2`,
		`(a:1 + ) + b:2`, `(a:1 OR ) + b:2`, `(NOT ) + b:2`,
		`((a:1 + )) + b:2`, `a:1 AND NOT`,
	} {
		t.Run(filter, func(t *testing.T) {
			input := filter + ` | head()`
			q, err := Parse(input)
			if err == nil {
				t.Fatal("missing malformed Boolean operand diagnostic")
			}
			if !reflect.DeepEqual(q.Pipes, []Pipe{{Name: "head"}}) {
				t.Fatalf("lost enclosing pipe: %#v", q.Pipes)
			}
			expr, exprErr := ParseExpression(filter)
			if exprErr == nil || !reflect.DeepEqual(expr, q.Expr) {
				t.Fatalf("expression/query recovery differs: %#v / %#v, %v", expr, q.Expr, exprErr)
			}
			extracted, semantic := ExtractConditions(input), AnalyzeQuery(input)
			if len(extracted.Errors) == 0 || !reflect.DeepEqual(extracted.Errors, semantic.Errors) {
				t.Fatalf("diagnostics differ: %v / %v", extracted.Errors, semantic.Errors)
			}
			if len(extracted.Searches) > 0 || len(semantic.Searches) > 0 {
				t.Fatalf("syntax became free text: %v / %v", extracted.Searches, semantic.Searches)
			}
			if !reflect.DeepEqual(extracted.Pipes, []PipeInfo{{Name: "head", Stage: 1}}) || !reflect.DeepEqual(extracted.Pipes, semantic.Pipes) {
				t.Fatalf("public APIs lost pipe: %v / %v", extracted.Pipes, semantic.Pipes)
			}
			if strings.Contains(filter, "b:2") {
				var found bool
				for _, c := range extracted.Conditions {
					if c.Field == "b" && c.Value == "2" {
						found = true
					}
				}
				if !found {
					t.Fatal("lost following valid condition")
				}
			}
			if strings.HasPrefix(filter, "(") && strings.HasSuffix(filter, "+ b:2") {
				and, ok := q.Expr.(*AndExpr)
				if !ok || len(and.Terms) != 2 {
					t.Fatalf("following condition moved inside group: %#v", q.Expr)
				}
				if _, ok := and.Terms[0].(*GroupExpr); !ok {
					t.Fatalf("lost authored group: %#v", and.Terms[0])
				}
				if c, ok := and.Terms[1].(*ConditionExpr); !ok || c.Field != "b" {
					t.Fatalf("wrong outer conjunction: %#v", and.Terms)
				}
			}
		})
	}
}
