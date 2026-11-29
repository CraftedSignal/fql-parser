package fql

import "testing"

// Classic FQL properties are identifiers or dotted names. The parser's indexed
// Event Search extension must not certify an unclosed or unmatched path bracket.
// https://developer.crowdstrike.com/api-reference/falcon-query-language/#properties
func TestUnbalancedFieldPathsAreDiagnosed(t *testing.T) {
	for _, field := range []string{`field[0`, `field]`, `field[0]]`, `field[[0]`, `field[0].nested[1`, `NOT[0`, `AND]`, `OR[[0]`, `field][0]`} {
		for _, prefix := range []string{"", "!", "ok:1 + ", "ok:1, ", "NOT "} {
			query := prefix + field + ":'value'"
			t.Run(query, func(t *testing.T) {
				if _, err := Parse(query); err == nil {
					t.Errorf("Parse certified unmatched path %q", query)
				}
				if _, err := ParseExpression(query); err == nil {
					t.Errorf("ParseExpression certified unmatched path %q", query)
				}
				if r := ExtractConditions(query); len(r.Errors) == 0 {
					t.Errorf("ExtractConditions certified unmatched path: %+v", r)
				}
				if r := AnalyzeQuery(query); len(r.Errors) == 0 {
					t.Errorf("AnalyzeQuery certified unmatched path: %+v", r)
				}
			})
		}
	}
}

func TestBalancedFieldPathsAndQuotedBracketsRemainSupported(t *testing.T) {
	for _, query := range []string{
		`field[0]:'value'`, `field[]:'value'`, `field[foo]:'value'`, `field[[0]]:'value'`, `field[0][1].name:'value'`,
		`NOT[0]:'value'`, `NOT NOT[]:'value'`, `!OR[0].name:'value'`, `AND[0]:1, OR[1]:2`,
		`field:'[0'`, `field:']'`, `field:['[0', ']']`, `field:'it\'s [unmatched'`,
		`field:'a\\[0' + marker:true`, `field[0]:'a]b'+(other:'[c', third:!'[d')`,
	} {
		t.Run(query, func(t *testing.T) {
			parsed, err := Parse(query)
			if err != nil {
				t.Fatalf("valid extension/control rejected: %v", err)
			}
			canonical := parsed.String()
			if _, err := Parse(canonical); err != nil {
				t.Fatalf("canonical rejected %q: %v", canonical, err)
			}
			if _, err := ParseExpression(query); err != nil {
				t.Errorf("ParseExpression rejected: %v", err)
			}
			if r := ExtractConditions(query); len(r.Errors) != 0 {
				t.Errorf("extraction: %+v", r)
			}
			if r := AnalyzeQuery(query); len(r.Errors) != 0 {
				t.Errorf("semantic: %+v", r)
			}
		})
	}
}
