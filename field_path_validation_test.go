package fql

import "testing"

func TestClassicPropertyPathValidationRejectsInvalidIdentifiers(t *testing.T) {
	for _, field := range []string{"bad-field", "bad/field", "1st", "foo..bar", ".foo", "foo.", "foo.1bar", "foo._bar"} {
		t.Run(field, func(t *testing.T) {
			query := field + ":'x'"
			if _, err := Parse(query); err == nil {
				t.Errorf("Parse accepted invalid property path %q", field)
			}
			if _, err := ParseExpression(query); err == nil {
				t.Errorf("ParseExpression accepted invalid property path %q", field)
			}
			if result := ExtractConditions(query); len(result.Errors) == 0 {
				t.Errorf("ExtractConditions accepted invalid property path %q", field)
			}
			if result := AnalyzeQuery(query); len(result.Errors) == 0 {
				t.Errorf("AnalyzeQuery accepted invalid property path %q", field)
			}
		})
	}
}

func TestValidClassicAndEventSearchPropertyPathsRemainSupported(t *testing.T) {
	for _, field := range []string{
		"hostname", "posts.count", "field_name", "field[0]", "field[0].nested[1]",
		"field[foo]", "field[]", "field[[0]]", "NOT[0]", "AND[1].name",
	} {
		t.Run(field, func(t *testing.T) {
			query := field + ":'x'"
			parsed, err := Parse(query)
			if err != nil {
				t.Fatalf("Parse rejected valid property path %q: %v", field, err)
			}
			if _, err := Parse(parsed.String()); err != nil {
				t.Errorf("Parse rejected canonical valid path %q: %v", field, err)
			}
			if result := ExtractConditions(query); len(result.Errors) != 0 || len(result.Conditions) != 1 || result.Conditions[0].Field != field {
				t.Errorf("ExtractConditions changed valid field %q: %+v", field, result)
			}
			if result := AnalyzeQuery(query); len(result.Errors) != 0 || len(result.Conditions) != 1 || result.Conditions[0].Field != field {
				t.Errorf("AnalyzeQuery changed valid field %q: %+v", field, result)
			}
		})
	}
}

func TestHashPrefixedEventSearchFieldRemainsSupportedAcrossAPIs(t *testing.T) {
	const query = `#event_simpleName=DnsRequest`
	parsed, err := Parse(query)
	if err != nil {
		t.Fatalf("Parse rejected Event Search metadata field: %v", err)
	}
	condition, ok := parsed.Expr.(*ConditionExpr)
	if !ok || condition.Field != "#event_simpleName" {
		t.Fatalf("Parse changed metadata field path: %#v", parsed.Expr)
	}
	if result := ExtractConditions(query); len(result.Errors) != 0 || len(result.Conditions) != 1 || result.Conditions[0].Field != "#event_simpleName" || GetEventTypeFromConditions(result) != "crowdstrike_dnsrequest" {
		t.Errorf("ExtractConditions rejected or changed Event Search metadata field: %+v", result)
	}
	if result := AnalyzeQuery(query); len(result.Errors) != 0 || len(result.Conditions) != 1 || result.Conditions[0].Field != "#event_simpleName" || GetEventTypeFromConditions(&ParseResult{Conditions: result.Conditions}) != "crowdstrike_dnsrequest" {
		t.Errorf("AnalyzeQuery rejected or changed Event Search metadata field: %+v", result)
	}
}
