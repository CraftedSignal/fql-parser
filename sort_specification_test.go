package fql

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// Literal fields are the oracle: a dropped, reordered, normalized or mistyped
// key must fail even if rendering and reparsing agree on the same mistake.
func TestSortSpecificationOrderedFields(t *testing.T) {
	input := "name.desc,time.asc"
	want := SortSpecification{Source: input, Keys: []SortKey{
		{Source: "name.desc", Property: "name", Direction: SortDescending, Separator: SortDot},
		{Source: "time.asc", Property: "time", Direction: SortAscending, Separator: SortDot},
	}}
	got, err := ParseSortSpecification(input)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, %v; want %#v", got, err, want)
	}
}

func TestSortSpecificationBareKeysUseDescendingAndCanonicalDot(t *testing.T) {
	input := "sort:hostname,author.name"
	want := SortSpecification{Source: input, Prefixed: true, Keys: []SortKey{
		{Source: "hostname", Property: "hostname", Direction: SortDescending},
		{Source: "author.name", Property: "author.name", Direction: SortDescending},
	}}
	got, err := ParseSortSpecification(input)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, %v; want %#v", got, err, want)
	}
	if got.String() != "sort:hostname.desc,author.name.desc" {
		t.Fatalf("String() = %q", got.String())
	}
	raw, err := json.Marshal(got)
	const expectedJSON = `{"source":"sort:hostname,author.name","prefixed":true,"keys":[{"source":"hostname","property":"hostname","direction":"desc","separator":""},{"source":"author.name","property":"author.name","direction":"desc","separator":""}]}`
	if err != nil || string(raw) != expectedJSON {
		t.Fatalf("JSON = %s, %v; want %s", raw, err, expectedJSON)
	}
	if _, err := ParseSortExpression(input); err == nil {
		t.Fatal("legacy single-key API accepted multiple keys")
	}
}

func TestSortSpecificationFiniteForms(t *testing.T) {
	keys := []SortKey{
		{"name.asc", "name", SortAscending, SortDot},
		{"name.desc", "name", SortDescending, SortDot},
		{"name|asc", "name", SortAscending, SortPipe},
		{"name|desc", "name", SortDescending, SortPipe},
		{"author.name.asc", "author.name", SortAscending, SortDot},
		{"author.name.desc", "author.name", SortDescending, SortDot},
		{"author.name|asc", "author.name", SortAscending, SortPipe},
		{"author.name|desc", "author.name", SortDescending, SortPipe},
	}
	for _, prefix := range []string{"", "sort:"} {
		for _, first := range keys {
			input := prefix + first.Source
			got, err := ParseSortSpecification(input)
			want := SortSpecification{Source: input, Prefixed: prefix != "", Keys: []SortKey{first}}
			if err != nil || !reflect.DeepEqual(got, want) || got.String() != input {
				t.Fatalf("single %q: %#v, %v; want %#v", input, got, err, want)
			}
			old, err := ParseSortExpression(input)
			legacy := SortExpression{Source: input, Property: first.Property, Direction: first.Direction, Separator: first.Separator, Prefixed: prefix != ""}
			if err != nil || old != legacy || old.String() != input {
				t.Fatalf("legacy %q: %#v, %v; want %#v", input, old, err, legacy)
			}
			for _, second := range keys {
				input := prefix + first.Source + "," + second.Source
				got, err := ParseSortSpecification(input)
				want := SortSpecification{Source: input, Prefixed: prefix != "", Keys: []SortKey{first, second}}
				if err != nil || !reflect.DeepEqual(got, want) || got.String() != input {
					t.Fatalf("pair %q: %#v, %v; want %#v", input, got, err, want)
				}
				if _, err := ParseSortExpression(input); err == nil {
					t.Fatalf("legacy accepted multiple keys %q", input)
				}
			}
		}
	}
}

func TestSortSpecificationMutationJSONAndMechanicalString(t *testing.T) {
	if got, want := (SortKey{Property: "host"}).String(), "host"; got != want {
		t.Fatalf("incomplete key String() = %q, want %q", got, want)
	}
	input := "sort:Posts.Count|desc,time.asc,Posts.Count.asc"
	want := SortSpecification{Source: input, Prefixed: true, Keys: []SortKey{
		{"Posts.Count|desc", "Posts.Count", SortDescending, SortPipe},
		{"time.asc", "time", SortAscending, SortDot},
		{"Posts.Count.asc", "Posts.Count", SortAscending, SortDot},
	}}
	got, err := ParseSortSpecification(input)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, %v; want %#v", got, err, want)
	}
	raw, err := json.Marshal(got)
	const expectedJSON = `{"source":"sort:Posts.Count|desc,time.asc,Posts.Count.asc","prefixed":true,"keys":[{"source":"Posts.Count|desc","property":"Posts.Count","direction":"desc","separator":"|"},{"source":"time.asc","property":"time","direction":"asc","separator":"."},{"source":"Posts.Count.asc","property":"Posts.Count","direction":"asc","separator":"."}]}`
	if err != nil || string(raw) != expectedJSON {
		t.Fatalf("JSON = %s, %v", raw, err)
	}
	var decoded SortSpecification
	if err := json.Unmarshal(raw, &decoded); err != nil || !reflect.DeepEqual(decoded, want) {
		t.Fatalf("JSON fields = %#v, %v", decoded, err)
	}
	got.Keys[0], got.Keys[1] = got.Keys[1], got.Keys[0]
	got.Keys[0].Direction = SortDescending
	if rendered := got.String(); rendered != "sort:time.desc,Posts.Count|desc,Posts.Count.asc" {
		t.Fatalf("prefixed render = %q", rendered)
	}
	got.Prefixed = false
	if rendered := got.String(); rendered != "time.desc,Posts.Count|desc,Posts.Count.asc" {
		t.Fatalf("render = %q", rendered)
	}
	if got.Source != input || got.Keys[0].Source != "time.asc" || got.Keys[1].Source != "Posts.Count|desc" || got.Keys[2].Source != "Posts.Count.asc" {
		t.Fatalf("source rewritten: %#v", got)
	}
	if (SortSpecification{}).String() != "" || (SortSpecification{Prefixed: true}).String() != "sort:" {
		t.Fatal("empty mechanical render")
	}
	manual := SortKey{Source: "metadata", Property: "Changed", Direction: SortAscending, Separator: SortPipe}
	if manual.String() != "Changed|asc" || manual.Source != "metadata" {
		t.Fatalf("manual key = %#v", manual)
	}
	// Source fields are caller-writable metadata, independent of rendering.
	got.Source = "caller"
	got.Keys[0].Source = "caller key"
	if got.String() != "time.desc,Posts.Count|desc,Posts.Count.asc" {
		t.Fatal("Source affected rendering")
	}
}

func TestSortSpecificationRejectsAtomically(t *testing.T) {
	for _, input := range []string{
		"", "sort:", ",name.asc", "name.asc,", "name.asc,,time.desc",
		"sort:sort:name.asc", "name.asc,sort:time.desc", "SORT:name.asc", " name.asc", "name.asc, time.desc", "name.asc,time.desc ",
		"name.asc,host..name.desc", "name.asc,host._name|asc", "name.asc,host.|asc", "name.asc,time||desc", "name.asc,time|desc.extra", "name.asc,1host.desc", "name.asc,höst.desc", "name.asc,na\xffme.asc",
	} {
		got, err := ParseSortSpecification(input)
		if err == nil || !reflect.DeepEqual(got, SortSpecification{}) {
			t.Errorf("%q: %#v, %v; want exact zero and error", input, got, err)
		}
	}
}

func TestSortSpecificationWholeInputAndPerKeyBounds(t *testing.T) {
	for _, prefix := range []string{"", "sort:"} {
		n := 4086 - len(prefix)
		input := prefix + strings.Repeat("a", n) + ".asc,b.asc"
		if len(input) != 4096 {
			t.Fatal("bad boundary fixture")
		}
		got, err := ParseSortSpecification(input)
		if err != nil || len(got.Keys) != 2 || got.Keys[0].Property != strings.Repeat("a", n) || got.Keys[1].Property != "b" {
			t.Fatalf("boundary %q: %#v, %v", prefix, got, err)
		}
		got, err = ParseSortSpecification(prefix + strings.Repeat("a", n+1) + ".asc,b.asc")
		if err == nil || !reflect.DeepEqual(got, SortSpecification{}) {
			t.Fatalf("oversize: %#v, %v", got, err)
		}
	}
	for _, depth := range []int{64, 65} {
		property := strings.Repeat("a.", depth-1) + "a"
		got, err := ParseSortSpecification("name.asc," + property + "|desc")
		if depth == 64 {
			if err != nil || len(got.Keys) != 2 || got.Keys[1].Property != property {
				t.Fatalf("depth64: %#v, %v", got, err)
			}
		} else if err == nil || !reflect.DeepEqual(got, SortSpecification{}) {
			t.Fatalf("depth65: %#v, %v", got, err)
		}
	}
}

// Record the actual production Err call sites, so calibrated cancellation
// demonstrates a completed first key and the final publication check.
type sortPhaseContext struct {
	context.Context
	calls    []string
	cancelAt int
}

func (c *sortPhaseContext) Err() error {
	pc, _, _, _ := runtime.Caller(1)
	name := runtime.FuncForPC(pc).Name()
	c.calls = append(c.calls, name[strings.LastIndexByte(name, '.')+1:])
	if c.cancelAt > 0 && len(c.calls) >= c.cancelAt {
		return context.Canceled
	}
	return nil
}

func TestSortSpecificationContextPhases(t *testing.T) {
	input := "name.asc,time.desc"
	if got, err := ParseSortSpecificationContext(nil, input); err != nil || len(got.Keys) != 2 {
		t.Fatalf("nil context: %#v, %v", got, err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, input := range []string{"", strings.Repeat("a", 4097), "na\xffme.asc"} {
		got, err := ParseSortSpecificationContext(canceled, input)
		if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(got, SortSpecification{}) {
			t.Fatalf("pre-cancel precedence: %#v, %v", got, err)
		}
	}
	calibration := &sortPhaseContext{Context: context.Background()}
	if _, err := ParseSortSpecificationContext(calibration, input); err != nil {
		t.Fatal(err)
	}
	want := []string{"ParseSortSpecificationContext", "ParseSortSpecificationContext", "parseSortKey", "ParseSortSpecificationContext", "parseSortKey", "ParseSortSpecificationContext"}
	if !reflect.DeepEqual(calibration.calls, want) {
		t.Fatalf("update phase calibration from actual path: %v", calibration.calls)
	}
	for _, phase := range []struct {
		name string
		at   int
	}{{"after first complete key", 4}, {"final publication check", 6}} {
		ctx := &sortPhaseContext{Context: context.Background(), cancelAt: phase.at}
		got, err := ParseSortSpecificationContext(ctx, input)
		if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(got, SortSpecification{}) || !reflect.DeepEqual(ctx.calls, want[:phase.at]) {
			t.Fatalf("%s: %#v, %v; trace %v", phase.name, got, err, ctx.calls)
		}
		t.Logf("%s: canceled at check %d, actual trace %v", phase.name, phase.at, ctx.calls)
	}
	ctx := &sortPhaseContext{Context: context.Background(), cancelAt: 4}
	got, err := ParseSortSpecificationContext(ctx, strings.Repeat("a", 128)+".asc,time.desc")
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(got, SortSpecification{}) || ctx.calls[3] != "validateSortComponent" {
		t.Fatalf("component-scan cancel: %#v, %v; %v", got, err, ctx.calls)
	}
}

// These authored controls cover the native callback's sort seed forms without
// using rendering or a second parse as the metadata oracle.
func TestSortSpecificationFuzzSeedFields(t *testing.T) {
	for _, tt := range []struct {
		input    string
		prefixed bool
		keys     []SortKey
	}{
		{"hostname.asc", false, []SortKey{{"hostname.asc", "hostname", SortAscending, SortDot}}},
		{"sort:hostname.asc", true, []SortKey{{"hostname.asc", "hostname", SortAscending, SortDot}}},
		{"posts.count|desc", false, []SortKey{{"posts.count|desc", "posts.count", SortDescending, SortPipe}}},
		{"hostname.asc,platform.desc", false, []SortKey{{"hostname.asc", "hostname", SortAscending, SortDot}, {"platform.desc", "platform", SortDescending, SortDot}}},
		{"name.desc,time.asc", false, []SortKey{{"name.desc", "name", SortDescending, SortDot}, {"time.asc", "time", SortAscending, SortDot}}},
		{"created_timestamp|asc", false, []SortKey{{"created_timestamp|asc", "created_timestamp", SortAscending, SortPipe}}},
	} {
		got, err := ParseSortSpecification(tt.input)
		want := SortSpecification{Source: tt.input, Prefixed: tt.prefixed, Keys: tt.keys}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %q: %#v, %v; want %#v", tt.input, got, err, want)
		}
	}
}

func TestSortSpecificationPreservesLegacyJSON(t *testing.T) {
	got, err := ParseSortExpression("sort:Posts.Count|desc")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(got)
	const want = `{"source":"sort:Posts.Count|desc","property":"Posts.Count","direction":"desc","separator":"|","prefixed":true}`
	if err != nil || string(raw) != want {
		t.Fatalf("legacy JSON = %s, %v", raw, err)
	}
}
