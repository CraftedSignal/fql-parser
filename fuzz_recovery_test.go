package fql

import (
	"strings"
	"testing"
)

func hasInternalExtractionFailure(diagnostics []string) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic == "internal extraction failure" {
			return true
		}
	}
	return false
}

func TestFuzzRejectsRecoveredExtractionFailure(t *testing.T) {
	oldHook := extractHook
	t.Cleanup(func() { extractHook = oldHook })
	extractHook = func(string) { panic("forced fuzz detector control") }
	for name, diagnostics := range map[string][]string{
		"extract": ExtractConditions("a:1").Errors,
		"analyze": AnalyzeQuery("a:1").Errors,
	} {
		if !hasInternalExtractionFailure(diagnostics) {
			t.Errorf("%s: fuzz detector accepted recovered failure: %v", name, diagnostics)
		}
		if !hasInternalExtractionFailure(append([]string{"ordinary syntax error"}, diagnostics...)) {
			t.Errorf("%s: fuzz detector ignored a later internal-failure diagnostic", name)
		}
	}
}

func TestFuzzAllowsExpectedDiagnostics(t *testing.T) {
	for name, query := range map[string]string{
		"malformed":           `field:'unterminated`,
		"quoted failure text": `field:'internal extraction failure' AND`,
		"input limit":         strings.Repeat("x", MaxInputSize+1),
		"nesting limit":       strings.Repeat("NOT ", MaxDepth+1) + "a:1",
	} {
		for api, diagnostics := range map[string][]string{
			"extract": ExtractConditions(query).Errors,
			"analyze": AnalyzeQuery(query).Errors,
		} {
			if len(diagnostics) == 0 {
				t.Fatalf("%s/%s control has no expected diagnostic", name, api)
			}
			if hasInternalExtractionFailure(diagnostics) {
				t.Errorf("%s/%s mistaken for an internal failure: %v", name, api, diagnostics)
			}
		}
	}
	for _, diagnostics := range [][]string{nil, {`unexpected token "internal extraction failure"`}, {"internal extraction failure: quoted"}} {
		if hasInternalExtractionFailure(diagnostics) {
			t.Errorf("ordinary diagnostic mistaken for an internal failure: %v", diagnostics)
		}
	}
}
