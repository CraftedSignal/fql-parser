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
		`hostname:*'host*'`, `hostname:* 'host*'`,
		`NOT (f:'a',f:'b')`, `first 'second'`,
		`name:['Linux','Windows']+score:>=10`,
		`x:'a\'b'+y:"c\\d"`, `a[0]:true OR b:-2.5e+3`,
		`a:1 | f(x)`, `a:1 | f()`, `a:1 | f('(', nested(x))`,
	} {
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
		if !reflect.DeepEqual(withoutASTSource(q), withoutASTSource(round)) {
			t.Fatalf("%q rendered %q changed AST: %#v != %#v", s, canonical, q, round)
		}
		before, after := withoutSemanticSource(AnalyzeQuery(s)), withoutSemanticSource(AnalyzeQuery(canonical))
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("%q rendered %q changed semantics: %#v != %#v", s, canonical, before, after)
		}
	})
}
