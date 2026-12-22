package fql

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestParseSortExpressionAcceptsDocumentedSingleSortForms(t *testing.T) {
	tests := []struct {
		name, input, property string
		direction             SortDirection
		separator             SortSeparator
		prefixed              bool
	}{
		{name: "nested numeric underscore", input: "posts.post2_count.desc", property: "posts.post2_count", direction: SortDescending, separator: SortDot},
		{name: "ascending", input: "hostname.asc", property: "hostname", direction: SortAscending, separator: SortDot},
		{name: "descending pipe", input: "posts.count|desc", property: "posts.count", direction: SortDescending, separator: SortPipe},
		{name: "documented prefix", input: "sort:hostname.asc", property: "hostname", direction: SortAscending, separator: SortDot, prefixed: true},
		{name: "authored case retained", input: "sort:Posts.Count|desc", property: "Posts.Count", direction: SortDescending, separator: SortPipe, prefixed: true},
		{name: "bare key defaults descending", input: "hostname", property: "hostname", direction: SortDescending},
		{name: "bare nested key defaults descending", input: "author.name", property: "author.name", direction: SortDescending},
		{name: "prefixed bare key defaults descending", input: "sort:hostname", property: "hostname", direction: SortDescending, prefixed: true},
		{name: "terminal lowercase suffix takes precedence", input: "host.asc", property: "host", direction: SortAscending, separator: SortDot},
		{name: "uppercase suffix remains property", input: "host.ASC", property: "host.ASC", direction: SortDescending},
		{name: "extra suffix remains property", input: "host.asc.extra", property: "host.asc.extra", direction: SortDescending},
		{name: "uppercase hostname suffix remains property", input: "hostname.ASC", property: "hostname.ASC", direction: SortDescending},
		{name: "long uppercase direction remains property", input: "hostname.ASCENDING", property: "hostname.ASCENDING", direction: SortDescending},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseSortExpression(tt.input)
			if err != nil {
				t.Fatalf("ParseSortExpression(%q): %v", tt.input, err)
			}
			wantString := tt.input
			if tt.separator == "" {
				wantString += ".desc"
			}
			if got.Source != tt.input || got.Property != tt.property || got.Direction != tt.direction || got.Separator != tt.separator || got.Prefixed != tt.prefixed || got.String() != wantString {
				t.Fatalf("result = %+v, string %q", got, got.String())
			}
		})
	}
}

func TestParseSortExpressionRejectsMalformedExpressions(t *testing.T) {
	for _, input := range []string{
		"", ".asc", "1host.asc", "host-name.asc", "host..name.asc", "host..name|desc", "host._name.asc", "host.|asc", "host:asc", "sort:", "sort:sort:host.asc", "SORT:hostname.asc", "host. asc", "host.asc ", "höst.asc", "host.αsc", "host,other.asc", "host.asc,other.desc",
	} {
		t.Run(input, func(t *testing.T) {
			if _, err := ParseSortExpression(input); err == nil {
				t.Fatalf("ParseSortExpression(%q) unexpectedly succeeded", input)
			}
		})
	}
}

func TestParseSortExpressionBareKeyJSONAndCanonicalString(t *testing.T) {
	got, err := ParseSortExpression("sort:hostname")
	if err != nil {
		t.Fatal(err)
	}
	want := SortExpression{Source: "sort:hostname", Property: "hostname", Direction: SortDescending, Prefixed: true}
	if got != want || got.String() != "sort:hostname.desc" {
		t.Fatalf("got %#v, String() %q; want %#v and canonical dot rendering", got, got.String(), want)
	}
	raw, err := json.Marshal(got)
	const expectedJSON = `{"source":"sort:hostname","property":"hostname","direction":"desc","separator":"","prefixed":true}`
	if err != nil || string(raw) != expectedJSON {
		t.Fatalf("JSON = %s, %v; want %s", raw, err, expectedJSON)
	}
}

func TestParseSortExpressionSourceSurvivesJSONRoundTrip(t *testing.T) {
	input := "sort:Posts.Count|desc"
	got, err := ParseSortExpression(input)
	if err != nil {
		t.Fatalf("ParseSortExpression: %v", err)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var decoded SortExpression
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if decoded.String() != input || decoded.Source != input {
		t.Fatalf("after JSON round trip: String() = %q, Source = %q, want %q", decoded.String(), decoded.Source, input)
	}
	if !strings.Contains(string(encoded), `"separator":"|"`) || !strings.Contains(string(encoded), `"direction":"desc"`) {
		t.Fatalf("JSON should encode readable separator and direction strings: %s", encoded)
	}
}

func TestParseSortExpressionBoundsInputAndPathDepth(t *testing.T) {
	atByteLimit := strings.Repeat("a", MaxSortExpressionSize-4) + ".asc"
	if _, err := ParseSortExpression(atByteLimit); err != nil {
		t.Fatalf("expression at byte limit rejected: %v", err)
	}
	atDepthLimit := strings.TrimSuffix(strings.Repeat("a.", MaxSortPropertyDepth-1), ".") + ".a.asc"
	if _, err := ParseSortExpression(atDepthLimit); err != nil {
		t.Fatalf("property at depth limit rejected: %v", err)
	}
	if _, err := ParseSortExpression(strings.Repeat("a", MaxSortExpressionSize+1) + ".asc"); err == nil {
		t.Fatal("oversized sort expression unexpectedly succeeded")
	}
	deep := strings.TrimSuffix(strings.Repeat("a.", MaxSortPropertyDepth+1), ".") + ".asc"
	if _, err := ParseSortExpression(deep); err == nil {
		t.Fatal("overdeep property unexpectedly succeeded")
	}
}

func TestParseSortExpressionHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ParseSortExpressionContext(ctx, "hostname.asc"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestParseSortExpressionChecksContextWhileScanning(t *testing.T) {
	ctx := &cancelAfterErrChecks{Context: context.Background(), cancelAfter: 3}
	if _, err := ParseSortExpressionContext(ctx, strings.Repeat("a", 128)+".asc"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled during parse", err)
	}
}

func TestSortExpressionStringRendersCurrentFields(t *testing.T) {
	if got, want := (SortExpression{Property: "host"}).String(), "host"; got != want {
		t.Fatalf("incomplete expression String() = %q, want %q", got, want)
	}
	manual := SortExpression{Property: "Posts.Count", Direction: SortAscending, Separator: SortPipe, Prefixed: true}
	if got, want := manual.String(), "sort:Posts.Count|asc"; got != want {
		t.Fatalf("manual String() = %q, want %q", got, want)
	}

	parsed, err := ParseSortExpression("sort:Posts.Count|asc")
	if err != nil {
		t.Fatalf("ParseSortExpression: %v", err)
	}
	parsed.Direction = SortDescending
	if got, want := parsed.String(), "sort:Posts.Count|desc"; got != want {
		t.Fatalf("mutated String() = %q, want %q", got, want)
	}
	if parsed.Source != "sort:Posts.Count|asc" {
		t.Fatalf("Source changed after field mutation: %q", parsed.Source)
	}
}
