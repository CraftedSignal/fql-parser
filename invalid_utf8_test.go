package fql

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestQueryAPIsRejectInvalidUTF8(t *testing.T) {
	for _, query := range []string{
		"\xff",                      // bare search
		"name:'\xff'",               // quoted value
		"na\xffme:'value'",          // field
		"name:'value' | eval(\xff)", // pipe arguments
	} {
		t.Run(query, func(t *testing.T) {
			parsed, err := Parse(query)
			if err == nil || parsed == nil {
				t.Fatalf("Parse = (%#v, %v), want partial query and UTF-8 error", parsed, err)
			}
			if parsed.Expr != nil {
				t.Fatalf("Parse returned expression for invalid UTF-8: %#v", parsed.Expr)
			}

			expression, err := ParseExpression(query)
			if err == nil || expression != nil {
				t.Fatalf("ParseExpression = (%#v, %v), want no expression and UTF-8 error", expression, err)
			}

			extracted := ExtractConditions(query)
			if len(extracted.Errors) == 0 || !extracted.ExpressionIncomplete || len(extracted.Conditions) != 0 {
				t.Fatalf("ExtractConditions published invalid input: %#v", extracted)
			}

			analyzed := AnalyzeQuery(query)
			if len(analyzed.Errors) == 0 || !analyzed.ExpressionIncomplete || analyzed.Expression != nil || len(analyzed.Conditions) != 0 {
				t.Fatalf("AnalyzeQuery published invalid input: %#v", analyzed)
			}
		})
	}
}

func TestSortAPIsRejectInvalidUTF8(t *testing.T) {
	for _, input := range []string{"na\xffme.asc", "name.a\xffc"} {
		t.Run(input, func(t *testing.T) {
			if parsed, err := ParseSortExpression(input); err == nil || parsed.Source != "" {
				t.Fatalf("ParseSortExpression = (%#v, %v), want UTF-8 error", parsed, err)
			}
			if parsed, err := ParseSortExpressionContext(context.Background(), input); err == nil || parsed.Source != "" {
				t.Fatalf("ParseSortExpressionContext = (%#v, %v), want UTF-8 error", parsed, err)
			}
		})
	}
}

func TestInvalidUTF8ValidationPreservesCancellationAndSizePrecedence(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ParseSortExpressionContext(ctx, "name.\xff"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled sort parse error = %v, want context.Canceled", err)
	}

	tooLarge := strings.Repeat("a", MaxInputSize+1) + "\xff"
	if _, err := Parse(tooLarge); err == nil || !strings.Contains(err.Error(), "input too large") {
		t.Fatalf("oversized query error = %v, want size error to take precedence", err)
	}
	if expression, err := ParseExpression(tooLarge); err == nil || expression != nil || !strings.Contains(err.Error(), "input too large") {
		t.Fatalf("oversized expression = (%#v, %v), want no expression and size error", expression, err)
	}
	if _, err := ParseSortExpression(strings.Repeat("a", MaxSortExpressionSize+1) + "\xff"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("oversized sort error = %v, want size error to take precedence", err)
	}
	classified, err := ClassifyClassicAPIPropertyLimit(context.Background(), "name:\xff")
	if err != nil || classified.Status != ClassicAPIPropertyLimitParseError {
		t.Fatalf("property limit classification = (%#v, %v), want parse-error status", classified, err)
	}
	if _, ok := SyntacticExactEventTypeConstraint("event_simpleName:['ProcessRollup2']\xff"); ok {
		t.Fatal("exact event-type helper certified invalid UTF-8")
	}
}

func TestValidUnicodeAndReplacementCharacterRemainValid(t *testing.T) {
	for _, query := range []string{"naïve:'雪'", "name:'�'"} {
		t.Run(query, func(t *testing.T) {
			analyzed := AnalyzeQuery(query)
			if len(analyzed.Errors) != 0 || analyzed.ExpressionIncomplete || analyzed.Expression == nil || len(analyzed.Conditions) != 1 {
				t.Fatalf("AnalyzeQuery rejected valid Unicode: %#v", analyzed)
			}
		})
	}
	if got := NormalizeQuery("name:'雪�'"); got != "name:'雪�'" {
		t.Fatalf("NormalizeQuery changed valid Unicode: %q", got)
	}
	if parsed, err := ParseSortExpression("hostname.asc"); err != nil || parsed.Property != "hostname" {
		t.Fatalf("ParseSortExpression rejected a valid property: (%#v, %v)", parsed, err)
	}
	invalid := "name:'\xff'"
	if got := NormalizeQuery(invalid); got != invalid {
		t.Fatalf("NormalizeQuery rewrote invalid bytes: got %q, want original bytes", got)
	}
}
