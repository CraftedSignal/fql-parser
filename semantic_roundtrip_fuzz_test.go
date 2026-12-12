package fql

import (
	"reflect"
	"testing"
)

// Source formatting can change on rendering, but the Boolean tree, typed
// operands and pipe metadata must remain equivalent after a parse/render cycle.
func FuzzSemanticRoundTrip(f *testing.F) {
	for _, s := range []string{
		`a:'x'+(b:1,c:['x','y'])`,
		`hostname:*'host*'`, `hostname:* 'host*'`, `name:~*'*PROD*'`, `name:~*!'*PROD*'`,
		`NOT (f:'a',f:'b')`, `NOT a:1`, `NOT NOT a:1`, `NOT NOT NOT !a:1`, `first 'second'`,
		`name:['Linux','Windows']+score:>=10`,
		`x:'a\'b'+y:"c\\d"`, `a[0]:true OR b:-2.5e+3`,
		`a:1 | f(x)`, `a:1 | f()`, `a:1 | f('(', nested(x))`,
	} {
		if _, err := Parse(s); err != nil {
			f.Fatalf("invalid seed %q: %v", s, err)
		}
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			return
		}
		q, err := Parse(s)
		if err != nil {
			return
		}
		canonical := q.String()
		round, err := Parse(canonical)
		if err != nil {
			t.Fatalf("%q rendered %q: %v", s, canonical, err)
		}
		q.Expr = normalizeASTNot(q.Expr)
		round.Expr = normalizeASTNot(round.Expr)
		if !reflect.DeepEqual(withoutASTSource(q), withoutASTSource(round)) {
			t.Fatalf("%q rendered %q changed AST: %#v != %#v", s, canonical, q, round)
		}
		before, after := AnalyzeQuery(s), AnalyzeQuery(canonical)
		if hasInternalExtractionFailure(before.Errors) || hasInternalExtractionFailure(after.Errors) {
			t.Fatalf("semantic round trip recovered an internal failure: before=%v after=%v", before.Errors, after.Errors)
		}
		before, after = withoutSemanticSource(before), withoutSemanticSource(after)
		before.Expression = normalizeSemanticNot(before.Expression)
		after.Expression = normalizeSemanticNot(after.Expression)
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("%q rendered %q changed semantics: %#v != %#v", s, canonical, before, after)
		}
	})
}

// NOT a:1 canonically renders as !a:1, which the parser represents as a
// negated leaf. Normalize only that equivalence and double NOT; retaining
// grouping and all other operators keeps the comparison sensitive to loss.
func normalizeASTNot(expr Expr) Expr {
	switch e := expr.(type) {
	case *NotExpr:
		e.X = normalizeASTNot(e.X)
		switch child := e.X.(type) {
		case *ConditionExpr:
			child.Negated = !child.Negated
			return child
		case *NotExpr:
			return child.X
		}
	case *GroupExpr:
		e.X = normalizeASTNot(e.X)
	case *AndExpr:
		for i := range e.Terms {
			e.Terms[i] = normalizeASTNot(e.Terms[i])
		}
	case *OrExpr:
		for i := range e.Terms {
			e.Terms[i] = normalizeASTNot(e.Terms[i])
		}
	}
	return expr
}

func normalizeSemanticNot(expr *SemanticExpression) *SemanticExpression {
	if expr == nil {
		return nil
	}
	for i := range expr.Children {
		expr.Children[i] = normalizeSemanticNot(expr.Children[i])
	}
	if expr.Operator == "not" && len(expr.Children) == 1 {
		child := expr.Children[0]
		if child.Operator == "condition" && child.Condition != nil {
			child.Condition.Negated = !child.Condition.Negated
			return child
		}
		if child.Operator == "not" && len(child.Children) == 1 {
			return child.Children[0]
		}
	}
	return expr
}
