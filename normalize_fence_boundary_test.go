package fql

import (
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeFencePreservesAuthoredSuffix(t *testing.T) {
	for _, suffix := range []string{`+other:'y'`, ` | timerange(24h)`, "\n+other:'y'", "\n| timerange(24h)", "\nnot a closing boundary"} {
		query := "```fql\nfield:'x'\n```" + suffix
		if got := NormalizeQuery(query); got != query {
			t.Fatalf("fence normalization discarded authored suffix: got %q want %q", got, query)
		}
	}
}

func TestNormalizeFenceRequiresStandaloneBoundaries(t *testing.T) {
	for _, query := range []string{
		"```fql\nfield:'a```b'", "```fql\nfield:'a```b'\nother:'y'",
		"```fql\nfield:'x'\n```extra", "```fql\nfield:'unfinished\n```", "```field:'x'```", "````fql\nfield:'x'\n```",
	} {
		if got := NormalizeQuery(query); got != query {
			t.Errorf("non-boundary fence text changed: got %q want %q", got, query)
		}
	}
}

func TestNormalizeCleanFencePreservesLiteralAndPublicModels(t *testing.T) {
	for _, ending := range []string{"\n", "\r", "\r\n"} {
		body := "field:'漢🙂```x" + ending + "```" + ending + "y' + other:'z' | timerange(24h)"
		query := "```fql" + ending + body + ending + "  ```"
		normalized := NormalizeQuery(query)
		if normalized != body || NormalizeQuery(normalized) != body {
			t.Fatalf("clean fence changed interior: %q want %q", normalized, body)
		}
		q, err := Parse(normalized)
		if err != nil {
			t.Fatal(err)
		}
		roundtrip, err := Parse(q.String())
		if err != nil {
			t.Fatal(err)
		}
		p, s := ExtractConditions(normalized), AnalyzeQuery(normalized)
		if len(p.Errors)+len(s.Errors) != 0 || len(p.Conditions) != 2 || len(p.Pipes) != 1 || !strings.Contains(p.Conditions[0].Value, "```") || !reflect.DeepEqual(p.Conditions, s.Conditions) {
			t.Fatalf("normalized API models differ: %+v/%+v", p, s)
		}
		if got := ExtractConditions(roundtrip.String()); !reflect.DeepEqual(got.Conditions, p.Conditions) {
			t.Fatalf("roundtrip changed fenced literals: %+v/%+v", got, p)
		}
	}
}

func TestNormalizedMalformedFenceRetainsSuffixModels(t *testing.T) {
	for _, suffix := range []string{`+other:'y'`, ` | timerange(24h)`} {
		query := NormalizeQuery("```fql\nfield:'x'\n```" + suffix)
		parsed, err := Parse(query)
		if err != nil {
			t.Fatal(err)
		}
		extracted, semantic := ExtractConditions(query), AnalyzeQuery(query)
		if len(extracted.Errors)+len(semantic.Errors) != 0 || !reflect.DeepEqual(extracted.Conditions, semantic.Conditions) || !reflect.DeepEqual(extracted.Pipes, semantic.Pipes) {
			t.Fatalf("suffix APIs disagree: %+v/%+v", extracted, semantic)
		}
		if strings.HasPrefix(suffix, "+") {
			found := false
			for _, c := range extracted.Conditions {
				found = found || c.Field == "other" && c.Value == "y"
			}
			if !found {
				t.Fatalf("authored condition disappeared: %+v", extracted)
			}
		} else if len(parsed.Pipes) != 1 || len(extracted.Pipes) != 1 || extracted.Pipes[0].Name != "timerange" {
			t.Fatalf("authored pipe disappeared: %+v/%+v", parsed, extracted)
		}
	}
	query := NormalizeQuery("```fql\nfield:'unfinished\n```")
	if _, err := Parse(query); err == nil {
		t.Fatal("unterminated quoted input was silently repaired")
	}
	p, s := ExtractConditions(query), AnalyzeQuery(query)
	if len(p.Errors) == 0 || len(s.Errors) == 0 || !p.ExpressionIncomplete || !s.ExpressionIncomplete || s.Expression != nil {
		t.Fatalf("malformed literal claimed complete: %+v/%+v", p, s)
	}
}
