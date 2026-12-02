package fql

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMalformedFilterWithholdsCompleteSemanticExpression(t *testing.T) {
	for _, query := range []string{
		`a:1 OR | head()`, `a:1 + + b:2 | head()`, `(a:1 + ) + b:2 | head()`,
		`a:[x, | head()`, `a:1) | head()`, strings.Repeat("x", MaxInputSize+1),
	} {
		extracted, semantic := ExtractConditions(query), AnalyzeQuery(query)
		if len(extracted.Errors) == 0 || len(semantic.Errors) == 0 || !extracted.ExpressionIncomplete || !semantic.ExpressionIncomplete || semantic.Expression != nil {
			t.Errorf("%q: extraction=%+v semantic=%+v", query, extracted, semantic)
		}
		if strings.Contains(query, `| head()`) && !strings.Contains(query, `a:1)`) && (len(extracted.Pipes) != 1 || len(semantic.Pipes) != 1) {
			t.Errorf("%q: lost independent pipe metadata", query)
		}
		data, err := json.Marshal(semantic)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), `"expression_incomplete":true`) {
			t.Errorf("%q: marker absent: %s", query, data)
		}
	}
}

func TestFilterCompletenessIndependentOfPipeDiagnostics(t *testing.T) {
	for _, query := range []string{`a:1 | ( bad`, `a:1 | f(unclosed`, `a:1 | f 'unterminated`} {
		extracted, semantic := ExtractConditions(query), AnalyzeQuery(query)
		if len(extracted.Errors) == 0 || extracted.ExpressionIncomplete || semantic.ExpressionIncomplete || semantic.Expression == nil {
			t.Errorf("%q: extraction=%+v semantic=%+v", query, extracted, semantic)
		}
	}
	for _, query := range []string{`a:1,b:2 | head()`, `'NOT'`, `a:1 + (b:2,c:3)`} {
		extracted, semantic := ExtractConditions(query), AnalyzeQuery(query)
		if len(extracted.Errors) != 0 || extracted.ExpressionIncomplete || semantic.ExpressionIncomplete || semantic.Expression == nil {
			t.Errorf("%q: extraction=%+v semantic=%+v", query, extracted, semantic)
		}
	}
}
