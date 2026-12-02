package fql

import (
	"strings"
	"testing"
)

func TestSyntacticExactEventTypeConstraint(t *testing.T) {
	const a = `event_simpleName:['ProcessRollup2']`
	const b = `event_simpleName:['DnsRequest']`
	for _, tc := range []struct{ name, query, want string }{
		{"singleton string", a, "ProcessRollup2"},
		{"double quotes", `event_simpleName:["DnsRequest"]`, "DnsRequest"},
		{"whitespace", ` event_simpleName:[ 'DnsRequest' ] `, "DnsRequest"},
		{"literal bytes", `event_simpleName:[' DnsRequest ']`, " DnsRequest "},
		{"escaped literal", `event_simpleName:['Dns\\Request']`, `Dns\Request`},
		{"unicode", `event_simpleName:['源事件']`, "源事件"},
		{"quoted primitive", `event_simpleName:['null']`, "null"},
		{"conjunction", a + `+FileName:'cmd.exe'`, "ProcessRollup2"},
		{"unknown conjunct first", `FileName:'cmd.exe'+` + a, "ProcessRollup2"},
		{"unrestricted inner disjunction", a + `+(FileName:'cmd.exe',FileName:'other.exe')`, "ProcessRollup2"},
		{"negated other conjunct", a + `+!(FileName:'cmd.exe')`, "ProcessRollup2"},
		{"same disjunction", a + "," + a, "ProcessRollup2"},
		{"constrained branches", "(" + a + `+FileName:'a'),(` + a + `+FileName:'b')`, "ProcessRollup2"},
		{"AND constraint after different OR names", "(" + a + "," + b + ")+" + a, "ProcessRollup2"},
		{"unrestricted OR", a + `,FileName:'cmd.exe'`, ""},
		{"unrestricted OR first", `FileName:'cmd.exe',` + a, ""},
		{"different OR names", a + "," + b, ""},
		{"conflicting AND", a + "+" + b, ""},
		{"nested conflict cannot recover", "(" + a + "+" + b + ")+" + a, ""},
		{"conflict after unknown", `(FileName:'x',(` + a + "+" + b + "))+" + a, ""},
		{"case differs OR", a + `,event_simpleName:['processrollup2']`, ""},
		{"case differs AND", a + `+event_simpleName:['processrollup2']`, ""},
		{"multiple strings", `event_simpleName:['ProcessRollup2','DnsRequest']`, ""},
		{"repeated list strings", `event_simpleName:['DnsRequest','DnsRequest']`, ""},
		{"empty list", `event_simpleName:[]`, ""},
		{"empty name", `event_simpleName:['']`, ""},
		{"blank name", `event_simpleName:['   ']`, ""},
		{"nested list", `event_simpleName:[['DnsRequest']]`, ""},
		{"bare singleton", `event_simpleName:[ProcessRollup2]`, ""},
		{"numeric singleton", `event_simpleName:[42]`, ""},
		{"scalar stemming", `event_simpleName:'Process'`, ""},
		{"legacy equality", `event_simpleName=['ProcessRollup2']`, ""},
		{"field case differs", `Event_simpleName:['ProcessRollup2']`, ""},
		{"metadata field alias", `#event_simpleName:['ProcessRollup2']`, ""},
		{"wildcard", `event_simpleName:['Process*']`, ""},
		{"single wildcard", `event_simpleName:['Process?']`, ""},
		{"operator hint", `event_simpleName:*'ProcessRollup2'`, ""},
		{"text matching", `event_simpleName:~'ProcessRollup2'`, ""},
		{"negative operator", `event_simpleName:!['ProcessRollup2']`, ""},
		{"negated condition", `!` + a, ""},
		{"negated group", `!(` + a + `)`, ""},
		{"double negation stays unproved", `NOT NOT ` + a, ""},
		{"pipe not certified", a + ` | timerange(24h)`, ""},
		{"unterminated string", `event_simpleName:['DnsRequest]`, ""},
		{"malformed suffix", a + `+`, ""},
		{"malformed other branch", a + `,(`, ""},
		{"malformed singleton", `event_simpleName:['ProcessRollup2',]`, ""},
		{"empty query", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, ok := SyntacticExactEventTypeConstraint(tc.query)
			if value != tc.want || ok != (tc.want != "") {
				t.Fatalf("got (%q,%t), want (%q,%t): %s", value, ok, tc.want, tc.want != "", tc.query)
			}
		})
	}
}

func TestSyntacticExactEventTypeConstraintLimits(t *testing.T) {
	const exact = `event_simpleName:['DnsRequest']`
	for name, query := range map[string]string{
		"depth boundary":   strings.Repeat("(", MaxDepth) + exact + strings.Repeat(")", MaxDepth),
		"input boundary":   exact + strings.Repeat(" ", MaxInputSize-len(exact)),
		"wide conjunction": strings.Repeat(`FileName:'x'+`, 1000) + exact,
	} {
		if value, ok := SyntacticExactEventTypeConstraint(query); !ok || value != "DnsRequest" {
			t.Fatalf("%s valid bounded input: (%q,%t)", name, value, ok)
		}
	}
	for name, query := range map[string]string{
		"depth exceeded":      strings.Repeat("(", MaxDepth+1) + exact + strings.Repeat(")", MaxDepth+1),
		"input exceeded":      exact + strings.Repeat(" ", MaxInputSize-len(exact)+1),
		"nested NOT exceeded": strings.Repeat("NOT ", MaxDepth+1) + exact,
	} {
		if value, ok := SyntacticExactEventTypeConstraint(query); ok || value != "" {
			t.Fatalf("%s leaked partial evidence: (%q,%t)", name, value, ok)
		}
	}
}

func TestSyntacticConstraintDoesNotChangeLegacyHeuristic(t *testing.T) {
	query := `event_simpleName:['ProcessRollup2'],FileName:'cmd.exe'`
	if got := GetEventTypeFromConditions(ExtractConditions(query)); got != "crowdstrike_processrollup2" {
		t.Fatal(got)
	}
	if value, ok := SyntacticExactEventTypeConstraint(query); ok || value != "" {
		t.Fatal("legacy heuristic became proof")
	}
}
