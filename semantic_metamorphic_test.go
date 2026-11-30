package fql_test

import (
	"encoding/json"
	"reflect"
	"testing"

	fql "github.com/craftedsignal/fql-parser"
)

// Source records the lexical spelling, including whitespace in lists. Retain
// every semantic operand attribute while excluding this formatting artifact.
func semanticOperand(o *fql.Operand) *fql.Operand {
	if o == nil {
		return nil
	}
	result := *o
	result.Source = ""
	if o.Items != nil {
		result.Items = make([]fql.Operand, len(o.Items))
		for i := range o.Items {
			result.Items[i] = *semanticOperand(&o.Items[i])
		}
	}
	return &result
}

func semanticConditions(conditions []fql.Condition) []fql.Condition {
	out := make([]fql.Condition, len(conditions))
	for i, condition := range conditions {
		out[i] = condition
		out[i].RHS = semanticOperand(condition.RHS)
	}
	return out
}

// Groups alone are transparent; operator and child order, including explicit
// negation and each condition's operand kind, remain part of the comparison.
func withoutGroups(t *testing.T, e *fql.SemanticExpression) *fql.SemanticExpression {
	t.Helper()
	if e == nil {
		t.Fatal("missing expression")
	}
	if e.Operator == "group" {
		if len(e.Children) != 1 || e.Condition != nil || e.Search != nil {
			t.Fatalf("invalid group wrapper: %#v", e)
		}
		return withoutGroups(t, e.Children[0])
	}
	out := *e
	if e.Condition != nil {
		condition := semanticConditions([]fql.Condition{*e.Condition})[0]
		out.Condition = &condition
	}
	if e.Children != nil {
		out.Children = make([]*fql.SemanticExpression, len(e.Children))
		for i, child := range e.Children {
			out.Children[i] = withoutGroups(t, child)
		}
	}
	return &out
}

func roundTrip[T any](t *testing.T, input *T) *T {
	t.Helper()
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var output T
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return &output
}

func TestFQLSemanticMetamorphisms(t *testing.T) {
	cases := []struct {
		name, base, operator string
		variants             []string
		count                int
	}{
		{"single wildcard", `hostname:'prod*'`, "condition", []string{` ( hostname:'prod*' ) `, `((hostname:'prod*'))`}, 1},
		{"and with negation", `hostname:'g*'+platform_name:!'Linux'`, "and", []string{` (hostname:'g*') + (platform_name:!'Linux') `, `((hostname:'g*'+platform_name:!'Linux'))`}, 2},
		{"or", `hostname:'a*',platform_name:'Windows'`, "or", []string{`(hostname:'a*'), (platform_name:'Windows')`, `((hostname:'a*',platform_name:'Windows'))`}, 2},
		{"nested", `(hostname:'g*'+platform_name:'Windows'),(hostname:!'x*'+platform_name:'Linux')`, "or", []string{`((hostname:'g*') + (platform_name:'Windows')) , ((hostname:!'x*')+(platform_name:'Linux'))`, ` ( (hostname:'g*' + platform_name:'Windows') , (hostname:!'x*' + platform_name:'Linux') ) `}, 4},
		{"typed operands", `(platform_name:['Windows','Linux']+featured:true),posts.count:>10`, "or", []string{`((platform_name:['Windows', 'Linux']) + (featured:true)), (posts.count:>10)`, ` ( (platform_name:['Windows','Linux'] + featured:true), posts.count:>10 ) `}, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			baseFlat := fql.ExtractConditions(tc.base)
			base := fql.AnalyzeQuery(tc.base)
			if len(baseFlat.Errors) != 0 || len(base.Errors) != 0 {
				t.Fatalf("invalid baseline: extraction %v, analysis %v", baseFlat.Errors, base.Errors)
			}
			wantFlat := semanticConditions(baseFlat.Conditions)
			wantConditions := semanticConditions(base.Conditions)
			wantTree := withoutGroups(t, base.Expression)
			if len(wantFlat) != tc.count || len(wantConditions) != tc.count || wantTree.Operator != tc.operator {
				t.Fatalf("incomplete baseline: flat=%d semantic=%d operator=%q", len(wantFlat), len(wantConditions), wantTree.Operator)
			}
			if tc.name == "typed operands" {
				for i, expected := range []struct {
					field string
					kind  fql.OperandKind
					value string
				}{
					{"platform_name", fql.OperandList, ""},
					{"featured", fql.OperandBool, "true"},
					{"posts.count", fql.OperandNumber, "10"},
				} {
					actual := wantFlat[i]
					if actual.Field != expected.field || actual.RHS == nil || actual.RHS.Kind != expected.kind || actual.RHS.Value != expected.value {
						t.Fatalf("unexpected typed operand %d: %#v", i, actual)
					}
				}
				items := wantFlat[0].RHS.Items
				if len(items) != 2 || items[0].Kind != fql.OperandString || items[0].Value != "Windows" || items[1].Kind != fql.OperandString || items[1].Value != "Linux" {
					t.Fatalf("unexpected list items: %#v", items)
				}
			}
			for _, query := range append([]string{tc.base}, tc.variants...) {
				t.Run(query, func(t *testing.T) {
					flat := fql.ExtractConditions(query)
					result := fql.AnalyzeQuery(query)
					if len(flat.Errors) != 0 || len(result.Errors) != 0 {
						t.Fatalf("errors: extraction %v, analysis %v", flat.Errors, result.Errors)
					}
					for _, got := range []*fql.ParseResult{flat, roundTrip(t, flat)} {
						if actual := semanticConditions(got.Conditions); !reflect.DeepEqual(actual, wantFlat) {
							t.Errorf("extracted conditions differ:\n got %#v\nwant %#v", actual, wantFlat)
						}
					}
					for _, got := range []*fql.SemanticQuery{result, roundTrip(t, result)} {
						if actual := semanticConditions(got.Conditions); !reflect.DeepEqual(actual, wantConditions) {
							t.Errorf("semantic conditions differ:\n got %#v\nwant %#v", actual, wantConditions)
						}
						if actual := withoutGroups(t, got.Expression); !reflect.DeepEqual(actual, wantTree) {
							t.Errorf("Boolean expression differs:\n got %#v\nwant %#v", actual, wantTree)
						}
					}
				})
			}
		})
	}
}

func TestFQLSemanticFingerprintDistinguishesMeaning(t *testing.T) {
	pairs := [][2]string{
		{`hostname:'a'+platform_name:'Windows'`, `hostname:'a',platform_name:'Windows'`},
		{`hostname:'a'`, `hostname:!'a'`},
		{`platform_name:'Windows'`, `platform_name:['Windows']`},
		{`featured:true`, `featured:'true'`},
	}
	for _, pair := range pairs {
		a, b := fql.AnalyzeQuery(pair[0]), fql.AnalyzeQuery(pair[1])
		if len(a.Errors) != 0 || len(b.Errors) != 0 {
			t.Fatalf("invalid control %q %q: %v / %v", pair[0], pair[1], a.Errors, b.Errors)
		}
		if reflect.DeepEqual(withoutGroups(t, a.Expression), withoutGroups(t, b.Expression)) {
			t.Errorf("distinct queries have the same fingerprint: %q and %q", pair[0], pair[1])
		}
	}
}
