package fql

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestCompatibilityInventoryFaults(t *testing.T) {
	m, err := readCorpusManifest()
	if err != nil {
		t.Fatal(err)
	}
	if err := validateCorpus(m, platformCorpus); err != nil {
		t.Fatal(err)
	}
	if err := validateCorpus(m, platformCorpus[:len(platformCorpus)-1]); err == nil {
		t.Fatal("missing case accepted")
	}
	changed := append([]platformCase(nil), platformCorpus...)
	changed[0].query += " "
	if err := validateCorpus(m, changed); err == nil {
		t.Fatal("changed input accepted")
	}
}

func TestCompatibilityRejectionDoesNotStopInventory(t *testing.T) {
	cases := []platformCase{{query: "a:'unterminated"}, {query: "a:'ok'"}}
	rows := corpusResults(cases, "0123456789012345678901234567890123456789")
	if len(rows) != 4 {
		t.Fatalf("got %d rows, want 4", len(rows))
	}
	if len(rows[0].Errors) == 0 {
		t.Fatal("expected diagnostic for first case")
	}
	if rows[2].CaseID != "extractor_test.go:1" || len(rows[2].Errors) != 0 {
		t.Fatalf("second case not processed: %+v", rows[2])
	}
}

type corpusManifest struct {
	SchemaVersion          int               `json:"schema_version"`
	Language               string            `json:"language"`
	SourceFiles            map[string]string `json:"source_files"`
	Cases                  []corpusEntry     `json:"cases"`
	ProjectionExpectations struct {
		Format string `json:"format"`
		Path   string `json:"path"`
		Review string `json:"review_evidence_ref"`
	} `json:"projection_expectations"`
}
type corpusEntry struct {
	CaseID         string   `json:"case_id"`
	InputSHA       string   `json:"input_sha256"`
	Classification string   `json:"classification"`
	Provenance     string   `json:"provenance"`
	APIs           []string `json:"apis"`
}
type compatibilityRow struct {
	CaseID               string   `json:"case_id"`
	API                  string   `json:"api"`
	InputSHA             string   `json:"input_sha256"`
	Revision             string   `json:"parser_revision"`
	Errors               []string `json:"errors"`
	ExpressionIncomplete bool     `json:"expression_incomplete"`
	ExpressionPresent    bool     `json:"expression_present"`
	ConditionCount       int      `json:"condition_count"`
	InternalFailure      bool     `json:"internal_failure"`
	Consumption          string   `json:"consumption"`
	Correctness          string   `json:"correctness"`
	ExpectationID        *string  `json:"expectation_id"`
	EvidenceRefs         []string `json:"evidence_refs"`
	RawResult            any      `json:"raw_result"`
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func readCorpusManifest() (corpusManifest, error) {
	var m corpusManifest
	b, err := os.ReadFile(".github/real-query-corpus.json")
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(b, &m)
	return m, err
}
func validateCorpus(m corpusManifest, cases []platformCase) error {
	if m.SchemaVersion != 1 || m.Language != "fql" || len(m.Cases) != len(cases) || len(m.SourceFiles) != 3 {
		return fmt.Errorf("corpus inventory mismatch")
	}
	b, err := os.ReadFile("extractor_test.go")
	if err != nil {
		return err
	}
	if m.SourceFiles["extractor_test.go"] != digest(b) {
		return fmt.Errorf("corpus source hash mismatch")
	}
	if m.ProjectionExpectations.Format != "case-api-raw-v1" || m.ProjectionExpectations.Path != "testdata/fql-legacy-expectations.jsonl" || m.ProjectionExpectations.Review != "testdata/fql-legacy-source-review.json" {
		return fmt.Errorf("projection descriptor mismatch")
	}
	for path, want := range map[string]string{"testdata/fql-legacy-expectations.jsonl": "53b5fb09db37aaa8d3d74429aa4fef70d959d699d8c9d8592f0803f331519b30", "testdata/fql-legacy-source-review.json": "9fcb4277734faa491199d32000870d5fcf18b719532d392832d430964a8dd8b9"} {
		b, err := os.ReadFile(path)
		if err != nil || digest(b) != want || m.SourceFiles[path] != want {
			return fmt.Errorf("projection source hash mismatch: %s", path)
		}
	}
	for i, c := range cases {
		e := m.Cases[i]
		if e.CaseID != fmt.Sprintf("extractor_test.go:%d", i) || e.InputSHA != digest([]byte(c.query)) || e.Classification != "query" || e.Provenance != "unresolved" || !reflect.DeepEqual(e.APIs, []string{"ExtractConditions", "AnalyzeQuery"}) {
			return fmt.Errorf("corpus case %d mismatch", i)
		}
	}
	return nil
}
func corpusResults(cases []platformCase, revision string) []compatibilityRow {
	rows := make([]compatibilityRow, 0, len(cases)*2)
	for i, c := range cases {
		for _, api := range []string{"ExtractConditions", "AnalyzeQuery"} {
			rows = append(rows, runCorpusCase(i, c.query, api, revision))
		}
	}
	return rows
}
func runCorpusCase(i int, query, api, revision string) (row compatibilityRow) {
	row = compatibilityRow{CaseID: fmt.Sprintf("extractor_test.go:%d", i), API: api, InputSHA: digest([]byte(query)), Revision: revision, Errors: []string{}, Consumption: "unverified", Correctness: "unverified", EvidenceRefs: []string{"parser.go:parseQuery", "extractor_test.go:TestPlatformCorpus"}, RawResult: map[string]any{"error": "no result"}}
	defer func() {
		if r := recover(); r != nil {
			row.InternalFailure = true
			row.Errors = append(row.Errors, fmt.Sprint(r))
			row.RawResult = map[string]any{"panic": fmt.Sprint(r)}
		}
	}()
	if api == "ExtractConditions" {
		result := ExtractConditions(query)
		if result == nil {
			row.InternalFailure = true
			return
		}
		row.RawResult = result
		row.Errors = append(row.Errors, result.Errors...)
		row.ExpressionIncomplete = result.ExpressionIncomplete
		row.ConditionCount = len(result.Conditions)
	} else {
		result := AnalyzeQuery(query)
		if result == nil {
			row.InternalFailure = true
			return
		}
		row.RawResult = result
		row.Errors = append(row.Errors, result.Errors...)
		row.ExpressionIncomplete = result.ExpressionIncomplete
		row.ExpressionPresent = result.Expression != nil
		row.ConditionCount = len(result.Conditions)
	}
	for _, e := range row.Errors {
		if e == "internal extraction failure" {
			row.InternalFailure = true
		}
	}
	if len(row.Errors) == 0 && !row.InternalFailure {
		row.Consumption = "verified"
	}
	return
}
func TestCompatibilityReport(t *testing.T) {
	m, err := readCorpusManifest()
	if err != nil {
		t.Fatal(err)
	}
	if err := validateCorpus(m, platformCorpus); err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("FQL_COMPATIBILITY_RESULTS")
	if path == "" {
		return
	}
	rev, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("testdata/fql-legacy-expectations.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := legacyLoad(data, m, platformCorpus)
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	for _, row := range guideRun(cases, strings.TrimSpace(string(rev)), "testdata/fql-legacy-expectations.jsonl#sha256="+legacyExpectedSHA, runCorpusCase) {
		if err := enc.Encode(row); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
