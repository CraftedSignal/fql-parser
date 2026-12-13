package fql

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestGuideFixtureAvailable(t *testing.T) {
	for _, path := range []string{"testdata/provider-guide.md", "testdata/fql-guide-expectations.jsonl", "testdata/fql-guide-control.json", ".github/fql-guide-corpus.json"} {
		if _, err := os.ReadFile(path); err != nil {
			t.Errorf("required guide fixture %s: %v", path, err)
		}
	}
}

func TestGuideWholeRawComparison(t *testing.T) {
	if guideEqualJSON([]byte(`{"x":null}`), []byte(`{}`)) {
		t.Fatal("missing field treated as null")
	}
	if guideEqualJSON([]byte(`{"x":[1,2]}`), []byte(`{"x":[2,1]}`)) {
		t.Fatal("array order ignored")
	}
	if !guideEqualJSON([]byte(`{"x":1}`), []byte(`{"x":1}`)) {
		t.Fatal("identical objects rejected")
	}
}

func guideEqualJSON(a, b []byte) bool {
	var x, y any
	for i, data := range [][]byte{a, b} {
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		var v any
		if d.Decode(&v) != nil {
			return false
		}
		if i == 0 {
			x = v
		} else {
			y = v
		}
	}
	return reflect.DeepEqual(x, y)
}

type guideExpected struct {
	CaseID         string `json:"case_id"`
	Query          string `json:"query"`
	InputSHA       string `json:"input_sha256"`
	Classification string `json:"classification"`
	Provenance     string `json:"provenance"`
	Source         struct {
		Line int    `json:"source_line"`
		Text string `json:"source_line_text"`
		SHA  string `json:"source_sha256"`
	} `json:"source_evidence"`
	Expectations map[string]struct {
		ID  string          `json:"expectation_id"`
		Raw json.RawMessage `json:"expected_raw_result"`
	} `json:"expectations"`
}

var guideLines = []int{33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 45, 64, 72, 90, 108, 123, 127, 138, 150, 170, 175}
var guideAPIs = []string{"ExtractConditions", "AnalyzeQuery"}

const guideSourceSHA = "8561e5e4872a5016c350219ebf88143867f8a562a91ba2adde061fa95cd93699"
const guideExpectedSHA = "658646f35eabdf12807595933a2d1d9795abaf2045ebeb036bb3c4c75b263f4b"
const guideReviewSHA = "64b46989880c1a170198417ce19c93cd2d317c59194f4f6d4f9c4a01e73fb38f"
const guideControlSHA = "d9df04b5fa2a334a4b90a67d94ef45a78b84c90cb53bf33985816059259c1da9"

// rejectDuplicateJSON checks each object recursively before ordinary decoding.
func rejectDuplicateJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var walk func() error
	walk = func() error {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		switch tok {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return err
				}
				key, ok := k.(string)
				if !ok || seen[key] {
					return fmt.Errorf("duplicate or invalid JSON key %v", k)
				}
				seen[key] = true
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		case json.Delim('['):
			for d.More() {
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		}
		return nil
	}
	if err := walk(); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("extra JSON content")
	}
	return nil
}

func guideQuery(line string) (string, error) {
	if strings.HasPrefix(strings.TrimSpace(line), "filter = ") {
		quoted := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "filter = "))
		// Selected HCL literals contain only the shared quote/backslash escapes. Reject
		// interpolation or other HCL escapes rather than silently reinterpret them.
		if strings.Contains(quoted, "${") || strings.Contains(quoted, "%{") {
			return "", fmt.Errorf("template interpolation")
		}
		for i := 1; i < len(quoted)-1; i++ {
			if quoted[i] == '\\' {
				i++
				if i >= len(quoted)-1 || (quoted[i] != '\\' && quoted[i] != '"') {
					return "", fmt.Errorf("unsupported HCL escape")
				}
			}
		}
		return strconv.Unquote(quoted)
	}
	parts := strings.Split(line, "`")
	if len(parts) < 3 {
		return "", fmt.Errorf("missing inline example")
	}
	if strings.HasPrefix(line, "`environment:") {
		return parts[1], nil
	}
	return parts[len(parts)-2], nil
}

func guideLoad(source, expectations, manifest, control []byte) ([]guideExpected, guideExpected, corpusManifest, error) {
	var m corpusManifest
	var ctl guideExpected
	if digest(source) != guideSourceSHA || digest(expectations) != guideExpectedSHA || digest(control) != guideControlSHA {
		return nil, ctl, m, fmt.Errorf("fixture hash mismatch")
	}
	if err := rejectDuplicateJSON(manifest); err != nil {
		return nil, ctl, m, err
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		return nil, ctl, m, err
	}
	if m.SchemaVersion != 1 || m.Language != "fql" || len(m.SourceFiles) != 3 || m.SourceFiles["testdata/fql-guide-expectations-review.json"] != guideReviewSHA || m.SourceFiles["testdata/provider-guide.md"] != guideSourceSHA || m.SourceFiles["testdata/fql-guide-expectations.jsonl"] != guideExpectedSHA || len(m.Cases) != len(guideLines) {
		return nil, ctl, m, fmt.Errorf("manifest mismatch")
	}
	if err := rejectDuplicateJSON(control); err != nil {
		return nil, ctl, m, err
	}
	if err := json.Unmarshal(control, &ctl); err != nil {
		return nil, ctl, m, err
	}
	var cases []guideExpected
	sc := bufio.NewScanner(bytes.NewReader(expectations))
	sc.Buffer(make([]byte, 4096), 1024*1024)
	for sc.Scan() {
		b := sc.Bytes()
		if err := rejectDuplicateJSON(b); err != nil {
			return nil, ctl, m, err
		}
		var c guideExpected
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, ctl, m, err
		}
		cases = append(cases, c)
	}
	if err := sc.Err(); err != nil {
		return nil, ctl, m, err
	}
	if len(cases) != len(guideLines) {
		return nil, ctl, m, fmt.Errorf("expectation count mismatch")
	}
	lines := strings.Split(string(source), "\n")
	check := func(c guideExpected, line int, class string) error {
		if c.Source.Line != line || c.Source.Text != lines[line-1] || c.Source.SHA != guideSourceSHA || c.InputSHA != digest([]byte(c.Query)) || c.Classification != class || c.Provenance != "verified" || len(c.Expectations) != 2 {
			return fmt.Errorf("case %d identity mismatch", line)
		}
		q, err := guideQuery(lines[line-1])
		if err != nil || q != c.Query {
			return fmt.Errorf("case %d source mismatch: %v", line, err)
		}
		for _, api := range guideAPIs {
			e, ok := c.Expectations[api]
			wantID := fmt.Sprintf("fql-guide-a8b500fff2c0-L%d-%s-v1", line, api)
			if line == 46 && api == "AnalyzeQuery" {
				wantID += "-projection-correction"
			}
			if !ok || e.ID != wantID || len(e.Raw) == 0 {
				return fmt.Errorf("case %d missing or invalid %s", line, api)
			}
		}
		return nil
	}
	seen := map[string]bool{}
	for i, c := range cases {
		id := fmt.Sprintf("testdata/provider-guide.md:%d", guideLines[i])
		e := m.Cases[i]
		if c.CaseID != id || e.CaseID != id || e.InputSHA != c.InputSHA || e.Classification != "query" || e.Provenance != "verified" || !reflect.DeepEqual(e.APIs, guideAPIs) || seen[id] {
			return nil, ctl, m, fmt.Errorf("manifest case %d mismatch", i)
		}
		seen[id] = true
		if err := check(c, guideLines[i], "query"); err != nil {
			return nil, ctl, m, err
		}
	}
	if ctl.CaseID != "provider-guide.md:46" {
		return nil, ctl, m, fmt.Errorf("control identity mismatch")
	}
	if err := check(ctl, 46, "control"); err != nil {
		return nil, ctl, m, err
	}
	return cases, ctl, m, nil
}

func guideRun(cases []guideExpected, revision, evidence string, run func(int, string, string, string) compatibilityRow) []compatibilityRow {
	rows := make([]compatibilityRow, 0, len(cases)*2)
	for i, c := range cases {
		for _, api := range guideAPIs {
			row := run(i, c.Query, api, revision)
			row.CaseID = c.CaseID
			row.InputSHA = c.InputSHA
			row.Correctness = "unverified"
			row.ExpectationID = nil
			row.EvidenceRefs = []string{}
			e := c.Expectations[api]
			raw, err := json.Marshal(row.RawResult)
			if err == nil && !row.InternalFailure && len(row.Errors) == 0 && !row.ExpressionIncomplete && guideEqualJSON(raw, e.Raw) {
				row.Correctness = "verified"
				id := e.ID
				row.ExpectationID = &id
				row.EvidenceRefs = []string{evidence}
			} else {
				row.Correctness = "failed"
			}
			rows = append(rows, row)
		}
	}
	return rows
}

func guideWrite(path string, value any) error {
	if path == "" {
		return nil
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	switch v := value.(type) {
	case []compatibilityRow:
		for _, r := range v {
			if err := enc.Encode(r); err != nil {
				return err
			}
		}
		return nil
	default:
		return enc.Encode(v)
	}
}

func TestGuideCompatibility(t *testing.T) {
	source, err := os.ReadFile("testdata/provider-guide.md")
	if err != nil {
		t.Fatal(err)
	}
	exp, err := os.ReadFile("testdata/fql-guide-expectations.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(".github/fql-guide-corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	control, err := os.ReadFile("testdata/fql-guide-control.json")
	if err != nil {
		t.Fatal(err)
	}
	cases, ctl, _, err := guideLoad(source, exp, manifest, control)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	rows := guideRun(cases, strings.TrimSpace(string(rev)), "testdata/fql-guide-expectations.jsonl#sha256="+guideExpectedSHA, runCorpusCase)
	controls := guideRun([]guideExpected{ctl}, strings.TrimSpace(string(rev)), "testdata/fql-guide-control.json#sha256="+guideControlSHA, runCorpusCase)
	if err := guideWrite(os.Getenv("FQL_GUIDE_RESULTS"), rows); err != nil {
		t.Error(err)
	}
	report := struct {
		GuideProfile       string             `json:"guide_profile"`
		NativeProfile      string             `json:"native_profile"`
		SourceOccurrences  int                `json:"source_occurrences"`
		ValidOccurrences   int                `json:"valid_occurrences"`
		ControlOccurrences int                `json:"control_occurrences"`
		ValidCells         int                `json:"valid_cells"`
		ControlCells       int                `json:"control_cells"`
		Rows               []compatibilityRow `json:"rows"`
	}{"invalid_operator_placement", "documented_unary_not_extension", len(cases) + 1, len(cases), 1, len(rows), len(controls), controls}
	if err := guideWrite(os.Getenv("FQL_GUIDE_CONTROL_REPORT"), report); err != nil {
		t.Error(err)
	}
	if len(rows) != 44 || len(controls) != 2 {
		t.Errorf("matrix count %d + %d", len(rows), len(controls))
	}
	unique := map[string]bool{}
	for _, c := range cases {
		unique[c.Query] = true
	}
	if len(unique) != 19 || unique[ctl.Query] || len(platformCorpus) != 10 {
		t.Error("source or legacy population mismatch")
	}
	for _, c := range platformCorpus {
		if unique[c.query] || c.query == ctl.Query {
			t.Errorf("legacy query overlaps pinned guide: %q", c.query)
		}
	}
	for _, row := range append(rows, controls...) {
		if row.Correctness != "verified" {
			t.Errorf("%s %s: complete raw projection mismatch: %+v", row.CaseID, row.API, row)
		}
	}
}

func TestGuideIntegrityControls(t *testing.T) {
	source, _ := os.ReadFile("testdata/provider-guide.md")
	exp, _ := os.ReadFile("testdata/fql-guide-expectations.jsonl")
	manifest, _ := os.ReadFile(".github/fql-guide-corpus.json")
	ctl, _ := os.ReadFile("testdata/fql-guide-control.json")
	cases, _, m, err := guideLoad(source, exp, manifest, ctl)
	if err != nil {
		t.Fatal(err)
	}
	mustReject := func(name string, s, e, ma, c []byte) {
		t.Helper()
		if _, _, _, err := guideLoad(s, e, ma, c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	origReview := m.SourceFiles["testdata/fql-guide-expectations-review.json"]
	m.SourceFiles["testdata/fql-guide-expectations-review.json"] = "modified"
	b, _ := json.Marshal(m)
	mustReject("review source pin", source, exp, b, ctl)
	m.SourceFiles["testdata/fql-guide-expectations-review.json"] = origReview
	changed := append([]byte(nil), source...)
	changed[0] ^= 1
	mustReject("guide byte", changed, exp, manifest, ctl)
	changed = append([]byte(nil), exp...)
	changed[0] ^= 1
	mustReject("expected byte", source, changed, manifest, ctl)
	changed = append([]byte(nil), ctl...)
	changed[0] ^= 1
	mustReject("control byte", source, exp, manifest, changed)
	for i := range m.Cases {
		orig := m.Cases[i].InputSHA
		m.Cases[i].InputSHA = "modified"
		b, _ := json.Marshal(m)
		mustReject(fmt.Sprintf("hash %d", i), source, exp, b, ctl)
		m.Cases[i].InputSHA = orig
		for j := range guideAPIs {
			origAPIs := m.Cases[i].APIs
			m.Cases[i].APIs = append([]string(nil), origAPIs[:j]...)
			m.Cases[i].APIs = append(m.Cases[i].APIs, origAPIs[j+1:]...)
			b, _ := json.Marshal(m)
			mustReject(fmt.Sprintf("missing %d/%d", i, j), source, exp, b, ctl)
			m.Cases[i].APIs = origAPIs
		}
	}
	m.Cases = append(m.Cases, m.Cases[0])
	b, _ = json.Marshal(m)
	mustReject("duplicate case", source, exp, b, ctl)
	m.Cases = m.Cases[:len(m.Cases)-1]
	m.Cases[0].APIs = []string{"ExtractConditions", "unknown"}
	b, _ = json.Marshal(m)
	mustReject("unknown API", source, exp, b, ctl)
	m.Cases[0].APIs = []string{"ExtractConditions", "ExtractConditions"}
	b, _ = json.Marshal(m)
	mustReject("duplicate API", source, exp, b, ctl)
	m.Cases[0].APIs = guideAPIs
	m.Cases[0], m.Cases[1] = m.Cases[1], m.Cases[0]
	b, _ = json.Marshal(m)
	mustReject("reordered", source, exp, b, ctl)
	if rejectDuplicateJSON([]byte(`{"x":{"y":1,"y":2}}`)) == nil {
		t.Error("duplicate key accepted")
	}
	if len(cases) != 22 {
		t.Fatalf("got %d cases", len(cases))
	}
}

func TestGuideFailureContinuesAndNeverTrustsDeclarations(t *testing.T) {
	source, _ := os.ReadFile("testdata/provider-guide.md")
	exp, _ := os.ReadFile("testdata/fql-guide-expectations.jsonl")
	manifest, _ := os.ReadFile(".github/fql-guide-corpus.json")
	ctl, _ := os.ReadFile("testdata/fql-guide-control.json")
	cases, _, _, err := guideLoad(source, exp, manifest, ctl)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"raw", "error", "incomplete", "internal", "missing-expression"} {
		t.Run(kind, func(t *testing.T) {
			run := func(i int, q, api, rev string) compatibilityRow {
				row := runCorpusCase(i, q, api, rev)
				id := "forged"
				row.Correctness = "verified"
				row.ExpectationID = &id
				row.EvidenceRefs = []string{"forged"}
				if i == 0 && api == "AnalyzeQuery" {
					switch kind {
					case "raw", "missing-expression":
						row.RawResult = map[string]any{}
					case "error":
						row.Errors = []string{"injected"}
					case "incomplete":
						row.ExpressionIncomplete = true
					case "internal":
						row.InternalFailure = true
					}
				}
				return row
			}
			rows := guideRun(cases, "revision", "hashed", run)
			if len(rows) != 44 || rows[1].Correctness != "failed" || rows[1].ExpectationID != nil || len(rows[1].EvidenceRefs) != 0 || rows[43].Correctness != "verified" || *rows[43].ExpectationID == "forged" {
				t.Fatalf("failure not retained/continued: first=%+v last=%+v", rows[1], rows[len(rows)-1])
			}
		})
	}
}

func TestGuideRawDimensions(t *testing.T) {
	exp, _ := os.ReadFile("testdata/fql-guide-expectations.jsonl")
	sc := bufio.NewScanner(bytes.NewReader(exp))
	sc.Buffer(make([]byte, 4096), 1024*1024)
	var cases []guideExpected
	for sc.Scan() {
		var c guideExpected
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		cases = append(cases, c)
	}
	// Corrupt every primitive and remove every array element in independently authored
	// projections: this includes fields, operators, RHS metadata, connectors, group
	// order, and both predicates in the documented AND and OR examples.
	for _, c := range cases {
		for _, api := range guideAPIs {
			raw := c.Expectations[api].Raw
			var v any
			d := json.NewDecoder(bytes.NewReader(raw))
			d.UseNumber()
			if err := d.Decode(&v); err != nil {
				t.Fatal(err)
			}
			var mutate func(any) int
			mutate = func(x any) int {
				n := 0
				switch x := x.(type) {
				case map[string]any:
					for k, old := range x {
						switch old.(type) {
						case map[string]any, []any:
							n += mutate(old)
						default:
							x[k] = "__corrupt__"
							b, _ := json.Marshal(v)
							if guideEqualJSON(raw, b) {
								t.Errorf("%s %s key %s corruption accepted", c.CaseID, api, k)
							}
							x[k] = old
							n++
						}
					}
				case []any:
					for i := range x {
						saved := x[i]
						copy(x[i:], x[i+1:])
						reduced := x[:len(x)-1]
						b, _ := json.Marshal(replaceArray(v, x, reduced))
						if guideEqualJSON(raw, b) {
							t.Errorf("%s %s missing array item accepted", c.CaseID, api)
						}
						copy(x[i+1:], x[i:len(x)-1])
						x[i] = saved
						n++
						n += mutate(x[i])
					}
				}
				return n
			}
			if mutate(v) == 0 {
				t.Fatal("no mutations")
			}
		}
	}
}

// replaceArray returns a deep copy with a selected array replaced; mutation tests
// use identity of the backing array only to choose the target.
func replaceArray(root any, target, replacement []any) any {
	switch x := root.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, v := range x {
			out[k] = replaceArray(v, target, replacement)
		}
		return out
	case []any:
		if len(x) > 0 && len(target) > 0 && &x[0] == &target[0] {
			return replacement
		}
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = replaceArray(v, target, replacement)
		}
		return out
	default:
		return root
	}
}
