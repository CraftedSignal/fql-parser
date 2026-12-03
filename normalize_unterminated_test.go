package fql

import "testing"

func TestNormalizeQueryPreservesUnterminatedLiteralWhitespace(t *testing.T) {
	for _, query := range []string{
		"a:'x ", "a:\"x ", "a:'x\\' \t", "a:\"x\\\" \t",
		"a:'x\u00a0\u2003\n", "a:\"x\u2003\t", "a:'x\\ ",
		"```fql\na:'x \n``` \t", "a:'x’ \t",
	} {
		t.Run(query, func(t *testing.T) {
			got := NormalizeQuery(" \t" + query)
			if got != query {
				t.Fatalf("literal text changed: got %q, want %q", got, query)
			}
			if again := NormalizeQuery(got); again != got {
				t.Fatalf("not idempotent: %q, then %q", got, again)
			}
			if _, err := Parse(got); err == nil {
				t.Fatal("unterminated literal accepted")
			}
			p, s := ExtractConditions(got), AnalyzeQuery(got)
			if len(p.Errors) == 0 || len(s.Errors) == 0 || !p.ExpressionIncomplete || !s.ExpressionIncomplete || s.Expression != nil {
				t.Fatalf("malformed literal claimed complete: %+v/%+v", p, s)
			}
		})
	}
}

func TestNormalizeQueryTrimsWhitespaceOutsideClosedLiterals(t *testing.T) {
	for _, test := range []struct{ query, want string }{
		{" \ta:'x ' \u2003\n", "a:'x '"},
		{" \ta:\"x\\\" \" \t", "a:\"x\\\" \""},
		{" a:‘x ’ \u2003", "a:'x '"},
		{" ```fql\na:'x '\n``` \t", "a:'x '"},
	} {
		if got := NormalizeQuery(test.query); got != test.want {
			t.Errorf("NormalizeQuery(%q) = %q, want %q", test.query, got, test.want)
		}
	}
}

func TestNormalizeQueryUnterminatedSmartLiteralIsIdempotent(t *testing.T) {
	query := " a:‘x\u00a0\u2003"
	got := NormalizeQuery(query)
	if want := "a:'x \u2003"; got != want {
		t.Fatalf("NormalizeQuery(%q) = %q, want %q", query, got, want)
	}
	if again := NormalizeQuery(got); again != got {
		t.Fatalf("not idempotent: %q, then %q", got, again)
	}
}
