package fql

import (
	"encoding/json"
	"testing"
)

func TestEventTypeRespectsTypedOperands(t *testing.T) {
	for _, tc := range []struct{ query, want string }{
		{`event_simpleName:null`, ""}, {`event_simpleName:true`, ""}, {`event_simpleName:false`, ""}, {`event_simpleName:42`, ""},
		{`event_simpleName:[null]`, ""}, {`event_simpleName:[true]`, ""}, {`event_simpleName:[42]`, ""},
		{`event_simpleName:[null,'DnsRequest']`, ""}, {`event_simpleName:[42,'DnsRequest']`, ""},
		{`event_simpleName:['DnsRequest',null]`, "crowdstrike_dnsrequest"},
		{`event_simpleName:'null'`, "crowdstrike_null"}, {`event_simpleName:'true'`, "crowdstrike_true"}, {`event_simpleName:'42'`, "crowdstrike_42"},
		{`event_simpleName=ProcessRollup2`, "crowdstrike_processrollup2"},
		{`event_simpleName:['ProcessRollup2','DnsRequest']`, "crowdstrike_processrollup2"},
		{`event_simpleName:!'ProcessRollup2'`, ""}, {`!event_simpleName:'ProcessRollup2'`, ""},
		{`event_simpleName:~'ProcessRollup2'`, ""}, {`event_simpleName:*'Process*'`, ""},
		{`event_simpleName:null+event_simpleName:'DnsRequest'`, "crowdstrike_dnsrequest"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			r, s := ExtractConditions(tc.query), AnalyzeQuery(tc.query)
			if len(r.Errors) > 0 || len(s.Errors) > 0 {
				t.Fatalf("unexpected errors %v/%v", r.Errors, s.Errors)
			}
			assertTypedEventType(t, r, tc.want)
			assertTypedEventType(t, &ParseResult{Conditions: s.Conditions}, tc.want)
			raw, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			var round SemanticQuery
			if err = json.Unmarshal(raw, &round); err != nil {
				t.Fatal(err)
			}
			assertTypedEventType(t, &ParseResult{Conditions: round.Conditions}, tc.want)
		})
	}
}

func assertTypedEventType(t *testing.T, r *ParseResult, want string) {
	t.Helper()
	if got := GetEventTypeFromConditions(r); got != want {
		t.Errorf("event type %q, want %q; conditions=%+v", got, want, r.Conditions)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var round ParseResult
	if err = json.Unmarshal(raw, &round); err != nil {
		t.Fatal(err)
	}
	if got := GetEventTypeFromConditions(&round); got != want {
		t.Errorf("JSON event type %q, want %q", got, want)
	}
}

func TestEventTypeTypedAndLegacyConstruction(t *testing.T) {
	for _, tc := range []struct {
		name         string
		rhs          *Operand
		value        string
		alternatives []string
		want         string
	}{
		{name: "legacy", value: "ProcessRollup2", want: "crowdstrike_processrollup2"},
		{name: "legacy unknown null syntax", value: "null", want: "crowdstrike_null"},
		{name: "legacy first alternative", value: "unused", alternatives: []string{"DnsRequest", "ProcessRollup2"}, want: "crowdstrike_dnsrequest"},
		{name: "authoritative string", rhs: &Operand{Kind: OperandString, Value: "DnsRequest"}, value: "Wrong", alternatives: []string{"Wrong"}, want: "crowdstrike_dnsrequest"},
		{name: "authoritative bare", rhs: &Operand{Kind: OperandBare, Value: "DnsRequest"}, value: "Wrong", want: "crowdstrike_dnsrequest"},
		{name: "bare null contradiction", rhs: &Operand{Kind: OperandBare, Value: "null"}, value: "null"},
		{name: "bare number contradiction", rhs: &Operand{Kind: OperandBare, Value: "42"}, value: "42"},
		{name: "null", rhs: &Operand{Kind: OperandNull}, value: "null"},
		{name: "unknown", rhs: &Operand{Kind: "future", Value: "DnsRequest"}, value: "DnsRequest"},
		{name: "string children", rhs: &Operand{Kind: OperandString, Value: "DnsRequest", Items: []Operand{{Kind: OperandString, Value: "Other"}}}, value: "DnsRequest"},
		{name: "nested list", rhs: &Operand{Kind: OperandList, Items: []Operand{{Kind: OperandList, Items: []Operand{{Kind: OperandString, Value: "DnsRequest"}}}}}, value: "DnsRequest"},
		{name: "empty list", rhs: &Operand{Kind: OperandList}, value: "DnsRequest"},
		{name: "list scalar value", rhs: &Operand{Kind: OperandList, Value: "DnsRequest", Items: []Operand{{Kind: OperandString, Value: "DnsRequest"}}}, value: "DnsRequest"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertTypedEventType(t, &ParseResult{Conditions: []Condition{{Field: "event_simpleName", Operator: ":", Value: tc.value, Alternatives: tc.alternatives, RHS: tc.rhs}}}, tc.want)
		})
	}
	// Caller-owned operand slices can form cycles. The helper must not traverse
	// nested operands or recurse, and must not borrow legacy text from them.
	items := make([]Operand, 1)
	items[0] = Operand{Kind: OperandList, Items: items}
	r := &ParseResult{Conditions: []Condition{{Field: "event_simpleName", Operator: ":", Value: "DnsRequest", RHS: &Operand{Kind: OperandList, Items: items}}}}
	if got := GetEventTypeFromConditions(r); got != "" {
		t.Fatalf("cyclic operand inferred %q", got)
	}
}
