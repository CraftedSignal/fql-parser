package fql

import (
	"reflect"
	"strings"
	"testing"
)

// Invalid operands must not consume syntax owned by an enclosing group or
// pipeline. The AST and both extraction APIs promise useful partial results.
func TestMissingOperandPreservesRecoveryBoundaries(t *testing.T) {
	for _, input := range []string{
		`broken: | head()`,
		`broken:,valid:1 | head()`,
		`(broken:) + valid:1 | head()`,
		`broken:[one | head()`,
		`(broken:[one) + valid:1 | head()`,
		`(broken:[one,) + valid:1 | head()`,
	} {
		t.Run(input, func(t *testing.T) {
			q, err := Parse(input)
			if err == nil {
				t.Fatal("expected malformed operand diagnostic")
			}
			if !reflect.DeepEqual(q.Pipes, []Pipe{{Name: "head"}}) {
				t.Errorf("lost pipeline: %#v", q.Pipes)
			}
			extracted, analyzed := ExtractConditions(input), AnalyzeQuery(input)
			if len(extracted.Errors) == 0 || len(analyzed.Errors) == 0 {
				t.Fatal("public API omitted diagnostics")
			}
			if !reflect.DeepEqual(extracted.Errors, analyzed.Errors) {
				t.Errorf("diagnostics differ: %v / %v", extracted.Errors, analyzed.Errors)
			}
			if len(extracted.Searches) > 0 || len(analyzed.Searches) > 0 {
				t.Errorf("syntax leaked as search: %v / %v", extracted.Searches, analyzed.Searches)
			}
			if !reflect.DeepEqual(extracted.Pipes, []PipeInfo{{Name: "head", Stage: 1}}) || !reflect.DeepEqual(extracted.Pipes, analyzed.Pipes) {
				t.Errorf("public APIs lost pipeline: %v / %v", extracted.Pipes, analyzed.Pipes)
			}
			if strings.Contains(input, "valid:1") {
				if len(extracted.Conditions) != 2 || extracted.Conditions[1].Field != "valid" {
					t.Fatalf("lost following condition: %#v", extracted.Conditions)
				}
				filter := strings.Split(input, " | ")[0]
				expr, exprErr := ParseExpression(filter)
				if exprErr == nil || !reflect.DeepEqual(expr, q.Expr) {
					t.Errorf("expression API recovery differs: %#v / %#v, %v", expr, q.Expr, exprErr)
				}
			}
		})
	}
}
