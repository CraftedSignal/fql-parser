package fql

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestLegacyMalformedControls(t *testing.T) {
	cases := []struct {
		id, query  string
		incomplete bool
	}{
		{"unterminated-string", "CommandLine:'*regsvr32*/s /u /n /i:http*scrobj*", true},
		{"dangling-conjunction", "event_platform:['Win'] + event_simpleName:['ProcessRollup2'] + ImageFileName:'*\\powershell.exe' +", true},
		{"unclosed-list", "!ParentBaseFileName:['sccm.exe','schtasks.exe' + CommandLine~'.*mimikatz.*'", true},
		{"unclosed-group", "(RemotePort:445, RemotePort:3389 | timerange(24h)", true},
		{"broken-property-path", "TargetResources[0]..userPrincipalName:* + properties.targetResources[].modifiedProperties[].displayName:'*keyCredentials*'", true},
		{"glued-suffix", "filename:'chrome.exe'junk", true},
		{"unclaimed-closing-paren", "platform_name:'Windows'+product_type_desc:'Server'+last_seen:<'2024-01-15T00:00:00Z')", true},
		{"pipe-envelope-only", "(RemotePort:445, RemotePort:3389) | timerange(24h", false},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			for _, api := range guideAPIs {
				r := runCorpusCase(0, c.query, api, "control")
				if len(r.Errors) == 0 || r.InternalFailure || r.ExpressionIncomplete != c.incomplete || (api == "AnalyzeQuery" && r.ExpressionPresent == c.incomplete) {
					t.Errorf("%s: malformed boundary: %+v", api, r)
				}
			}
			if !c.incomplete {
				data, err := os.ReadFile("testdata/fql-legacy-expectations.jsonl")
				if err != nil {
					t.Fatal(err)
				}
				m, err := readCorpusManifest()
				if err != nil {
					t.Fatal(err)
				}
				expected, err := legacyLoad(data, m, platformCorpus)
				if err != nil {
					t.Fatal(err)
				}
				var raw map[string]json.RawMessage
				if err = json.Unmarshal(expected[3].Expectations["AnalyzeQuery"].Raw, &raw); err != nil {
					t.Fatal(err)
				}
				actual, _ := json.Marshal(AnalyzeQuery(c.query).Expression)
				if !guideEqualJSON(actual, raw["expression"]) {
					t.Error("malformed pipe changed intact filter expression")
				}
			}
		})
	}
}

func TestLegacyComparatorControls(t *testing.T) {
	for _, c := range [][2]string{{`{"x":null}`, `{}`}, {`{"x":[1,2]}`, `{"x":[2,1]}`}, {`{"x":1}`, `{"x":1,"extra":true}`}} {
		if guideEqualJSON([]byte(c[0]), []byte(c[1])) {
			t.Errorf("accepted %s versus %s", c[0], c[1])
		}
	}
	if rejectDuplicateJSON([]byte(`{"api":1,"api":2}`)) == nil {
		t.Error("duplicate key accepted")
	}
	_ = json.Valid
}

const legacyExpectedSHA = "53b5fb09db37aaa8d3d74429aa4fef70d959d699d8c9d8592f0803f331519b30"

func legacyLoad(data []byte, m corpusManifest, cases []platformCase) ([]guideExpected, error) {
	if digest(data) != legacyExpectedSHA {
		return nil, fmt.Errorf("expected artifact hash mismatch")
	}
	if err := validateCorpus(m, cases); err != nil {
		return nil, err
	}
	var out []guideExpected
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 4096), 1024*1024)
	for sc.Scan() {
		b := sc.Bytes()
		if err := rejectDuplicateJSON(b); err != nil {
			return nil, err
		}
		var c guideExpected
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) != 10 {
		return nil, fmt.Errorf("case count")
	}
	for i, c := range out {
		e := m.Cases[i]
		if c.CaseID != e.CaseID || c.Query != cases[i].query || c.InputSHA != digest([]byte(c.Query)) || c.InputSHA != e.InputSHA || c.Classification != "query" || c.Provenance != "unresolved" || len(c.Expectations) != 2 {
			return nil, fmt.Errorf("case %d identity", i)
		}
		for _, api := range guideAPIs {
			x, ok := c.Expectations[api]
			if !ok || x.ID == "" || len(x.Raw) == 0 {
				return nil, fmt.Errorf("case %d API %s", i, api)
			}
		}
	}
	return out, nil
}

func TestLegacyInventoryControls(t *testing.T) {
	data, err := os.ReadFile("testdata/fql-legacy-expectations.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	m, err := readCorpusManifest()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = legacyLoad(data, m, platformCorpus); err != nil {
		t.Fatal(err)
	}
	reject := func(name string, m corpusManifest, cs []platformCase) {
		t.Helper()
		if _, err := legacyLoad(data, m, cs); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	clone := func() corpusManifest {
		b, _ := json.Marshal(m)
		var x corpusManifest
		_ = json.Unmarshal(b, &x)
		return x
	}
	x := clone()
	x.Cases = x.Cases[:9]
	reject("missing", x, platformCorpus)
	x = clone()
	x.Cases = append(x.Cases, x.Cases[0])
	reject("duplicate", x, platformCorpus)
	x = clone()
	x.Cases[0], x.Cases[1] = x.Cases[1], x.Cases[0]
	reject("order", x, platformCorpus)
	for _, a := range [][]string{{"ExtractConditions"}, {"ExtractConditions", "ExtractConditions"}, {"ExtractConditions", "unknown"}} {
		x = clone()
		x.Cases[0].APIs = a
		reject("API", x, platformCorpus)
	}
	x = clone()
	x.SourceFiles["extractor_test.go"] = "changed"
	reject("source hash", x, platformCorpus)
	x = clone()
	x.SourceFiles["testdata/fql-legacy-source-review.json"] = "changed"
	reject("review hash", x, platformCorpus)
	x = clone()
	x.ProjectionExpectations.Format = "changed"
	reject("descriptor", x, platformCorpus)
	x = clone()
	x.Cases[0].InputSHA = "changed"
	reject("hash", x, platformCorpus)
	cs := append([]platformCase(nil), platformCorpus...)
	cs[0].query += " "
	reject("query", m, cs)
	altered := append([]byte(nil), data...)
	altered[0] ^= 1
	if _, err := legacyLoad(altered, m, platformCorpus); err == nil {
		t.Error("artifact modification accepted")
	}
	if !reflect.DeepEqual(m.Cases[0].APIs, guideAPIs) {
		t.Fatal("wrong API order")
	}
}

func TestLegacyProjection(t *testing.T) {
	data, err := os.ReadFile("testdata/fql-legacy-expectations.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	m, err := readCorpusManifest()
	if err != nil {
		t.Fatal(err)
	}
	cases, err := legacyLoad(data, m, platformCorpus)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	rows := guideRun(cases, strings.TrimSpace(string(rev)), "testdata/fql-legacy-expectations.jsonl#sha256="+legacyExpectedSHA, runCorpusCase)
	if err := guideWrite(os.Getenv("FQL_LEGACY_RESULTS"), rows); err != nil {
		t.Error(err)
	}
	if len(rows) != 20 {
		t.Errorf("got %d rows", len(rows))
	}
	for _, r := range rows {
		if r.Correctness != "verified" {
			t.Errorf("%s %s source projection mismatch: %+v", r.CaseID, r.API, r)
		}
	}
}

func TestLegacyRawCorruptionControls(t *testing.T) {
	data, _ := os.ReadFile("testdata/fql-legacy-expectations.jsonl")
	m, err := readCorpusManifest()
	if err != nil {
		t.Fatal(err)
	}
	cases, err := legacyLoad(data, m, platformCorpus)
	if err != nil {
		t.Fatal(err)
	}
	controls := []struct {
		id     string
		index  int
		path   string
		action string
		apis   []string
	}{
		{"field-byte", 5, "conditions[0].field", "remove [0]", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"empty-index-path", 5, "conditions[1].field", "remove one [] segment", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"typed-bare-star", 5, "conditions[0].rhs.kind", "bare to string", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"operand-source", 1, "conditions[2].rhs.source", "delete literal backslash", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"number-kind", 7, "conditions[1].rhs.kind", "number to string", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"number-spelling", 7, "conditions[1].rhs.value", "9.0 to 9", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"negation", 2, "conditions[0].negated", "true to false", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"text-case", 2, "conditions[1].case_insensitive", "remove", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"brackets", 1, "conditions[0].bracketed", "remove", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"ordered-list", 9, "conditions[1].rhs.items", "reverse", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"ordered-union", 3, "conditions[0].alternatives", "reverse", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"fabricated-union-source", 3, "conditions[0].rhs.source", "add [445,3389]", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"range-inclusivity", 8, "conditions[2].operator", ":< to :<=", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"source-date", 8, "conditions[2].rhs.value", "January 15 to January 1", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"tactic-path", 9, "conditions[2].field", "tactic_id to behaviors.tactic_id", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"precedence", 9, "expression", "replace or(P0,and(P1,P2)) with and(or(P0,P1),P2)", []string{"AnalyzeQuery"}},
		{"lost-expression", 9, "expression", "remove", []string{"AnalyzeQuery"}},
		{"incomplete-waiver", 9, "expression_incomplete", "add true", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"pipe-argument", 3, "pipes[0].args", "24h to 24", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"pipe-stage", 3, "pipes[0].stage", "1 to 0", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"field-order", 1, "fields", "reverse", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"omitted-to-null", 6, "errors", "add null", []string{"ExtractConditions", "AnalyzeQuery"}},
		{"extra-key", 6, "unrecognized", "add true", []string{"ExtractConditions", "AnalyzeQuery"}},
	}
	for _, c := range controls {
		for _, api := range c.apis {
			t.Run(c.id+"/"+api, func(t *testing.T) {
				raw := cases[c.index].Expectations[api].Raw
				var root map[string]any
				if err := json.Unmarshal(raw, &root); err != nil {
					t.Fatal(err)
				}
				parts := strings.Split(c.path, ".")
				var node any = root
				for _, part := range parts[:len(parts)-1] {
					name, idx, has := strings.Cut(part, "[")
					node = node.(map[string]any)[name]
					if has {
						n, _ := strconv.Atoi(strings.TrimSuffix(idx, "]"))
						node = node.([]any)[n]
					}
				}
				key := parts[len(parts)-1]
				obj := node.(map[string]any)
				switch c.action {
				case "remove", "remove one [] segment", "remove [0]", "delete literal backslash":
					if c.action == "remove" {
						delete(obj, key)
					} else {
						obj[key] = strings.Replace(obj[key].(string), map[string]string{"remove one [] segment": "[]", "remove [0]": "[0]", "delete literal backslash": "\\"}[c.action], "", 1)
					}
				case "reverse":
					a := obj[key].([]any)
					for i, j := 0, len(a)-1; i < j; i, j = i+1, j-1 {
						a[i], a[j] = a[j], a[i]
					}
				case "add null":
					obj[key] = nil
				case "add true":
					obj[key] = true
				case "1 to 0":
					obj[key] = float64(0)
				case "bare to string", "number to string":
					obj[key] = "string"
				case "9.0 to 9":
					obj[key] = "9"
				case "true to false":
					obj[key] = false
				case "add [445,3389]":
					obj[key] = "[445,3389]"
				case ":< to :<=":
					obj[key] = ":<="
				case "January 15 to January 1":
					obj[key] = strings.Replace(obj[key].(string), "2024-01-15", "2024-01-01", 1)
				case "tactic_id to behaviors.tactic_id":
					obj[key] = "behaviors.tactic_id"
				case "24h to 24":
					obj[key] = "24"
				case "replace or(P0,and(P1,P2)) with and(or(P0,P1),P2)":
					e := obj[key].(map[string]any)
					children := e["children"].([]any)
					rhs := children[1].(map[string]any)["children"].([]any)
					obj[key] = map[string]any{"operator": "and", "children": []any{map[string]any{"operator": "or", "children": []any{children[0], rhs[0]}}, rhs[1]}}
				default:
					t.Fatalf("unhandled corruption %s", c.action)
				}
				changed, _ := json.Marshal(root)
				if guideEqualJSON(raw, changed) {
					t.Fatalf("%s corruption accepted", c.id)
				}
				run := func(i int, q, actualAPI, rev string) compatibilityRow {
					var v any
					_ = json.Unmarshal(cases[i].Expectations[actualAPI].Raw, &v)
					if i == c.index && actualAPI == api {
						v = root
					}
					return compatibilityRow{RawResult: v, Errors: []string{}}
				}
				rows := guideRun(cases, "revision", "evidence", run)
				pos := c.index * 2
				if api == "AnalyzeQuery" {
					pos++
				}
				if len(rows) != 20 || rows[pos].Correctness != "failed" {
					t.Fatalf("failure not recorded")
				}
				for i, r := range rows {
					if i != pos && r.Correctness != "verified" {
						t.Fatalf("row %d not continued", i)
					}
				}
			})
		}
	}
}

func legacyTruth(t *testing.T, e *SemanticExpression, atoms map[string]bool) bool {
	t.Helper()
	if e == nil {
		t.Fatal("missing expression")
	}
	switch e.Operator {
	case "condition":
		v, ok := atoms[e.Condition.Field]
		if !ok {
			t.Fatalf("unknown field %s", e.Condition.Field)
		}
		if e.Condition.Negated {
			return !v
		}
		return v
	case "group":
		return legacyTruth(t, e.Children[0], atoms)
	case "not":
		return !legacyTruth(t, e.Children[0], atoms)
	case "and":
		v := true
		for _, c := range e.Children {
			v = legacyTruth(t, c, atoms) && v
		}
		return v
	case "or":
		v := false
		for _, c := range e.Children {
			v = legacyTruth(t, c, atoms) || v
		}
		return v
	default:
		t.Fatalf("unexpected operator %q", e.Operator)
		return false
	}
}
func TestLegacyMetamorphicControls(t *testing.T) {
	queries := []string{
		"status:'new',(max_severity_displayname:['High','Critical']+tactic_id:'T1003')",
		"(status:'new',max_severity_displayname:['High','Critical'])+tactic_id:'T1003'",
		"(RemotePort:3389, RemotePort:445) | timerange(24h)",
		"event_platform:'Win' + event_simpleName:['ProcessRollup2'] + ImageFileName:'*\\powershell.exe'",
		"NOT ParentBaseFileName:['sccm.exe','schtasks.exe'] + CommandLine~'.*mimikatz.*'",
	}
	for _, q := range queries {
		for _, api := range guideAPIs {
			r := runCorpusCase(0, q, api, "control")
			if r.InternalFailure || len(r.Errors) != 0 || r.ExpressionIncomplete || (api == "AnalyzeQuery" && !r.ExpressionPresent) {
				t.Errorf("%q %s: %+v", q, api, r)
			}
		}
	}
	original := AnalyzeQuery(platformCorpus[9].query)
	right := AnalyzeQuery(queries[0])
	left := AnalyzeQuery(queries[1])
	for bits := 0; bits < 8; bits++ {
		a, b, c := bits&1 != 0, bits&2 != 0, bits&4 != 0
		atoms := map[string]bool{"status": a, "max_severity_displayname": b, "tactic_id": c}
		if legacyTruth(t, original.Expression, atoms) != (a || b && c) || legacyTruth(t, right.Expression, atoms) != (a || b && c) || legacyTruth(t, left.Expression, atoms) != ((a || b) && c) {
			t.Errorf("case 9 assignment %d", bits)
		}
	}
	prefix := AnalyzeQuery(platformCorpus[2].query)
	keyword := AnalyzeQuery(queries[4])
	for bits := 0; bits < 4; bits++ {
		a, b := bits&1 != 0, bits&2 != 0
		atoms := map[string]bool{"ParentBaseFileName": a, "CommandLine": b}
		if legacyTruth(t, prefix.Expression, atoms) != (!a && b) || legacyTruth(t, keyword.Expression, atoms) != (!a && b) {
			t.Errorf("case 2 assignment %d", bits)
		}
	}
	swapped := AnalyzeQuery(queries[2])
	for _, c := range [][]Condition{ExtractConditions(queries[2]).Conditions, swapped.Conditions} {
		if !legacySwapProjectionOK(c) {
			t.Errorf("swapped flat projection: %+v", c)
		}
	}
	if !legacySwapTreeOK(swapped.Expression) {
		t.Errorf("swapped tree: %+v", swapped.Expression)
	}
	if len(swapped.Pipes) != 1 || swapped.Pipes[0].Name != "timerange" || swapped.Pipes[0].Args != "24h" || swapped.Pipes[0].Stage != 1 {
		t.Errorf("swapped pipe %+v", swapped.Pipes)
	}
	if keyword.Expression.Children[0].Operator != "not" || !keyword.Conditions[0].Negated {
		t.Error("keyword NOT shape lost")
	}
	scalar := AnalyzeQuery(queries[3])
	for _, c := range [][]Condition{ExtractConditions(queries[3]).Conditions, scalar.Conditions} {
		if !legacyScalarOK(c) {
			t.Errorf("scalar projection: %+v", c)
		}
	}
	if scalar.Expression == nil || len(scalar.Expression.Children) < 1 || scalar.Expression.Children[0].Condition == nil || !legacyScalarOK([]Condition{*scalar.Expression.Children[0].Condition}) {
		t.Error("scalar semantic leaf projection")
	}

}

// The control validators must reject plausible incorrect parser outputs.
func TestLegacyMetamorphicControlMutants(t *testing.T) {
	q := "(RemotePort:3389, RemotePort:445) | timerange(24h)"
	swapped := AnalyzeQuery(q)
	if !legacySwapTreeOK(swapped.Expression) {
		t.Fatal("valid swapped tree rejected")
	}
	swapped.Expression.Children[0].Operator = "and"
	if legacySwapTreeOK(swapped.Expression) {
		t.Error("AND mutant accepted")
	}
	swapped.Expression.Children[0].Operator = "or"
	swapped.Expression.Children[0].Children[0].Condition.Negated = true
	if legacySwapTreeOK(swapped.Expression) {
		t.Error("negated leaf mutant accepted")
	}

	for _, c := range [][]Condition{ExtractConditions(q).Conditions, AnalyzeQuery(q).Conditions} {
		if !legacySwapProjectionOK(c) {
			t.Fatal("valid swap projection rejected")
		}
		c[0].RHS.Items[0], c[0].RHS.Items[1] = c[0].RHS.Items[1], c[0].RHS.Items[0]
		if legacySwapProjectionOK(c) {
			t.Error("stale typed item order accepted")
		}
	}
	for _, c := range [][]Condition{ExtractConditions("event_platform:'Win'").Conditions, AnalyzeQuery("event_platform:'Win'").Conditions} {
		if !legacyScalarOK(c) {
			t.Fatal("valid scalar rejected")
		}
		c[0].Alternatives = []string{"Win"}
		if legacyScalarOK(c) {
			t.Error("stale alternatives accepted")
		}
	}
}
func legacySwapProjectionOK(c []Condition) bool {
	want := Condition{Field: "RemotePort", Operator: ":", Value: "3389", RHS: &Operand{Kind: OperandList, Items: []Operand{{Kind: OperandNumber, Source: "3389", Value: "3389"}, {Kind: OperandNumber, Source: "445", Value: "445"}}}, Alternatives: []string{"3389", "445"}}
	return len(c) == 1 && reflect.DeepEqual(c[0], want)
}
func legacyScalarOK(c []Condition) bool {
	want := Condition{Field: "event_platform", Operator: ":", Value: "Win", RHS: &Operand{Kind: OperandString, Source: "'Win'", Value: "Win"}}
	return len(c) > 0 && reflect.DeepEqual(c[0], want)
}
func legacySwapTreeOK(e *SemanticExpression) bool {
	if e == nil || e.Operator != "group" || len(e.Children) != 1 {
		return false
	}
	node := e.Children[0]
	if node == nil || node.Operator != "or" || len(node.Children) != 2 {
		return false
	}
	for i, value := range []string{"3389", "445"} {
		leaf := node.Children[i]
		want := Condition{Field: "RemotePort", Operator: ":", Value: value, RHS: &Operand{Kind: OperandNumber, Source: value, Value: value}}
		if leaf == nil || leaf.Operator != "condition" || leaf.Condition == nil || !reflect.DeepEqual(*leaf.Condition, want) {
			return false
		}
	}
	// Evaluate the actual tree for each distinct predicate assignment.
	var eval func(*SemanticExpression, map[string]bool) (bool, bool)
	eval = func(n *SemanticExpression, atoms map[string]bool) (bool, bool) {
		if n == nil {
			return false, false
		}
		switch n.Operator {
		case "condition":
			if n.Condition == nil {
				return false, false
			}
			v, ok := atoms[n.Condition.Value]
			if n.Condition.Negated {
				v = !v
			}
			return v, ok
		case "group":
			if len(n.Children) != 1 {
				return false, false
			}
			return eval(n.Children[0], atoms)
		case "or", "and":
			if len(n.Children) != 2 {
				return false, false
			}
			a, ok := eval(n.Children[0], atoms)
			b, ok2 := eval(n.Children[1], atoms)
			if !ok || !ok2 {
				return false, false
			}
			if n.Operator == "or" {
				return a || b, true
			}
			return a && b, true
		}
		return false, false
	}
	for bits := 0; bits < 4; bits++ {
		a, b := bits&1 != 0, bits&2 != 0
		got, ok := eval(e, map[string]bool{"445": a, "3389": b})
		if !ok || got != (a || b) {
			return false
		}
	}
	return true
}
