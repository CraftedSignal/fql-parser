package fql

import (
	"strings"
	"testing"
)

func mustParse(t *testing.T, query string) *Query {
	t.Helper()
	q, err := Parse(query)
	if err != nil {
		t.Fatalf("Parse(%q) failed: %v", query, err)
	}
	return q
}

func TestParseSimpleCondition(t *testing.T) {
	q := mustParse(t, `CommandLine:'*-enc*'`)
	cond, ok := q.Expr.(*ConditionExpr)
	if !ok {
		t.Fatalf("expected ConditionExpr, got %T", q.Expr)
	}
	if cond.Field != "CommandLine" || cond.Operator != ":" || cond.Value.Scalar != "*-enc*" || !cond.Value.Quoted {
		t.Fatalf("unexpected condition: %+v", cond)
	}
}

func TestParseNegatedCondition(t *testing.T) {
	q := mustParse(t, `!ParentBaseFileName:'sccm.exe'`)
	cond, ok := q.Expr.(*ConditionExpr)
	if !ok {
		t.Fatalf("expected ConditionExpr, got %T", q.Expr)
	}
	if !cond.Negated {
		t.Fatal("expected negated condition")
	}
}

func TestParseListValue(t *testing.T) {
	q := mustParse(t, `event_simpleName:['ProcessRollup2','SyntheticProcessRollup2']`)
	cond := q.Expr.(*ConditionExpr)
	if !cond.Value.IsList() || len(cond.Value.List) != 2 {
		t.Fatalf("expected 2-item list, got %+v", cond.Value)
	}
	if cond.Value.List[1].Scalar != "SyntheticProcessRollup2" {
		t.Fatalf("unexpected list value: %+v", cond.Value.List[1])
	}
}

func TestParseListRequiresCommaSeparators(t *testing.T) {
	for _, query := range []string{
		`event_simpleName:['ProcessRollup2' 'DnsRequest']`,
		`event_simpleName:['ProcessRollup2',]`,
		`event_simpleName:['ProcessRollup2','DnsRequest',]`,
	} {
		if _, err := Parse(query); err == nil {
			t.Errorf("expected error for malformed list %q", query)
		}
	}
}

func TestParseBracketedFieldPaths(t *testing.T) {
	for _, query := range []string{
		`TargetResources[0].userPrincipalName:*`,
		`properties.targetResources[].modifiedProperties[].displayName:'*keyCredentials*'`,
	} {
		parsed := mustParse(t, query)
		condition, ok := parsed.Expr.(*ConditionExpr)
		if !ok {
			t.Fatalf("expected ConditionExpr for %q, got %T", query, parsed.Expr)
		}
		if condition.Field == "" {
			t.Fatalf("expected bracketed field path for %q", query)
		}
	}
}

func TestParseAndOrPrecedence(t *testing.T) {
	// + binds tighter than , — OR of two ANDs
	q := mustParse(t, `a:'1' + b:'2', c:'3'`)
	or, ok := q.Expr.(*OrExpr)
	if !ok {
		t.Fatalf("expected OrExpr at top, got %T", q.Expr)
	}
	if len(or.Terms) != 2 {
		t.Fatalf("expected 2 OR terms, got %d", len(or.Terms))
	}
	if _, ok := or.Terms[0].(*AndExpr); !ok {
		t.Fatalf("expected AndExpr as first OR term, got %T", or.Terms[0])
	}
}

func TestParseImplicitAndAdjacency(t *testing.T) {
	// Event Search style: space-separated conditions are AND
	q := mustParse(t, `event_simpleName=ProcessRollup2 FileName=cmd.exe`)
	and, ok := q.Expr.(*AndExpr)
	if !ok {
		t.Fatalf("expected AndExpr, got %T", q.Expr)
	}
	if len(and.Terms) != 2 {
		t.Fatalf("expected 2 AND terms, got %d", len(and.Terms))
	}
}

func TestParseKeywordOperators(t *testing.T) {
	q := mustParse(t, `a:'1' AND b:'2' OR NOT c:'3'`)
	or, ok := q.Expr.(*OrExpr)
	if !ok {
		t.Fatalf("expected OrExpr, got %T", q.Expr)
	}
	if _, ok := or.Terms[1].(*NotExpr); !ok {
		t.Fatalf("expected NotExpr as second OR term, got %T", or.Terms[1])
	}
}

func TestParseRejectsBooleanOperatorsWithoutOperands(t *testing.T) {
	for _, query := range []string{
		`OR a:'1'`,
		`AND a:'1'`,
		`a:'1' + OR b:'2'`,
		`a:'1' AND OR b:'2'`,
		`!OR`,
		`!AND`,
	} {
		if _, err := Parse(query); err == nil {
			t.Errorf("expected an error for misplaced Boolean operator in %q", query)
		}
	}
}

func TestParseBooleanKeywordsAsFieldNames(t *testing.T) {
	for _, field := range []string{"AND", "OR", "and", "or"} {
		query := field + `:'value'`
		condition, ok := mustParse(t, query).Expr.(*ConditionExpr)
		if !ok || condition.Field != field {
			t.Errorf("expected %q to parse as a field name, got %#v", field, condition)
		}
		condition, ok = mustParse(t, "!"+query).Expr.(*ConditionExpr)
		if !ok || condition.Field != field || !condition.Negated {
			t.Errorf("expected %q to parse as a negated field, got %#v", query, condition)
		}
	}
}

func TestParseGroupsAndPipes(t *testing.T) {
	q := mustParse(t, `(RemotePort:445, RemotePort:3389) | timerange(24h)`)
	if _, ok := q.Expr.(*GroupExpr); !ok {
		t.Fatalf("expected GroupExpr, got %T", q.Expr)
	}
	if len(q.Pipes) != 1 || q.Pipes[0].Name != "timerange" || q.Pipes[0].Args != "24h" {
		t.Fatalf("unexpected pipes: %+v", q.Pipes)
	}
}

func TestParseComparisons(t *testing.T) {
	q := mustParse(t, `RemotePort>1024 + Duration<=300`)
	and := q.Expr.(*AndExpr)
	first := and.Terms[0].(*ConditionExpr)
	if first.Operator != ">" || first.Value.Scalar != "1024" {
		t.Fatalf("unexpected comparison: %+v", first)
	}
}

func TestParsePlusAfterWordEndingInE(t *testing.T) {
	q := mustParse(t, `one+3`)
	and, ok := q.Expr.(*AndExpr)
	if !ok || len(and.Terms) != 2 {
		t.Fatalf("one+3 should remain a conjunction, got %#v", q.Expr)
	}
	first, firstOK := and.Terms[0].(*SearchExpr)
	second, secondOK := and.Terms[1].(*SearchExpr)
	if !firstOK || first.Term != "one" || !secondOK || second.Term != "3" {
		t.Fatalf("unexpected conjunction terms: %#v", and.Terms)
	}
}

func TestParseWindowsPathValue(t *testing.T) {
	q := mustParse(t, `ImageFileName:'C:\Windows\System32\cmd.exe'`)
	cond := q.Expr.(*ConditionExpr)
	if cond.Value.Scalar != `C:\Windows\System32\cmd.exe` {
		t.Fatalf("path mangled: %q", cond.Value.Scalar)
	}
}

func TestParseBackslashLetterStaysLiteral(t *testing.T) {
	// \r \n \t \d must remain backslash+char (Windows paths, regex escapes),
	// never decode to control characters.
	cases := map[string]string{
		`ImageFileName:'*\regsvr32.exe'`: `*\regsvr32.exe`,
		`FilePath:'*\notepad.exe'`:       `*\notepad.exe`,
		`FilePath:'*\temp\*'`:            `*\temp\*`,
		`CommandLine~'.*\d+\.exe'`:       `.*\d+\.exe`,
	}
	for query, want := range cases {
		q := mustParse(t, query)
		cond := q.Expr.(*ConditionExpr)
		if cond.Value.Scalar != want {
			t.Fatalf("query %q: value = %q, want %q", query, cond.Value.Scalar, want)
		}
	}
}

func TestParseEscapedQuote(t *testing.T) {
	q := mustParse(t, `CommandLine:'it\'s fine'`)
	cond := q.Expr.(*ConditionExpr)
	if cond.Value.Scalar != "it's fine" {
		t.Fatalf("escape mishandled: %q", cond.Value.Scalar)
	}
}

func TestParseUnterminatedString(t *testing.T) {
	_, err := Parse(`CommandLine:'*enc`)
	if err == nil {
		t.Fatal("expected error for unterminated string")
	}
}

func TestParseUnbalancedParens(t *testing.T) {
	q, err := Parse(`(a:'1' + b:'2'`)
	if err == nil {
		t.Fatal("expected error for unbalanced parens")
	}
	if q == nil || q.Expr == nil {
		t.Fatal("expected partial AST despite error")
	}
}

func TestParseInputTooLarge(t *testing.T) {
	_, err := Parse(strings.Repeat("a", MaxInputSize+1))
	if err == nil {
		t.Fatal("expected error for oversized input")
	}
}

func TestParseDeepNesting(t *testing.T) {
	query := strings.Repeat("(", MaxDepth+10) + "a:'1'" + strings.Repeat(")", MaxDepth+10)
	_, err := Parse(query)
	if err == nil {
		t.Fatal("expected depth error")
	}
}

func TestRoundTrip(t *testing.T) {
	queries := []string{
		`CommandLine:'*regsvr32*/s /u /n /i:http*scrobj*'`,
		`event_simpleName:['ProcessRollup2'] + ImageFileName:'*\powershell.exe' + (CommandLine:'*-enc*', CommandLine:'*-encodedcommand*')`,
		`!ParentBaseFileName:['sccm.exe','schtasks.exe'] + CommandLine~'.*mimikatz.*'`,
		`(RemotePort:445, RemotePort:3389) | timerange(24h)`,
		`event_platform:['Win'] + event_simpleName:['DnsRequest'] + DomainName:'*.evil.example'`,
		`RemotePort>1024 + Duration<=300`,
	}
	for _, original := range queries {
		q1 := mustParse(t, original)
		rendered := q1.String()
		q2, err := Parse(rendered)
		if err != nil {
			t.Fatalf("re-parse of rendered %q failed: %v", rendered, err)
		}
		if q1.String() != q2.String() {
			t.Fatalf("round-trip not stable:\n first: %s\nsecond: %s", q1.String(), q2.String())
		}
	}
}

func TestParseExpressionTrailing(t *testing.T) {
	_, err := ParseExpression(`a:'1' | timerange(24h)`)
	if err == nil {
		t.Fatal("expected trailing-input error from ParseExpression")
	}
}

func TestParseAdjacentBooleanKeywordFields(t *testing.T) {
	for _, field := range []string{"AND", "OR", "and", "or"} {
		for _, operator := range []string{":", "=", ":>=", "!:"} {
			query := "a:1 " + field + operator + "2"
			expr := mustParse(t, query).Expr
			conjunction, ok := expr.(*AndExpr)
			if !ok || len(conjunction.Terms) != 2 {
				t.Fatalf("%q: expected two adjacent conditions, got %#v", query, expr)
			}
			condition, ok := conjunction.Terms[1].(*ConditionExpr)
			if !ok || condition.Field != field || condition.Operator != operator || condition.Value.Scalar != "2" {
				t.Fatalf("%q: unexpected second condition %#v", query, conjunction.Terms[1])
			}
		}
	}
}

func TestParseKeywordConnectivesRemainOperators(t *testing.T) {
	for _, keyword := range []string{"AND", "and", "OR", "or"} {
		query := "a:1 " + keyword + " b:2"
		expr := mustParse(t, query).Expr
		var terms []Expr
		switch x := expr.(type) {
		case *AndExpr:
			if keyword != "AND" && keyword != "and" {
				t.Fatalf("%q: expected disjunction", query)
			}
			terms = x.Terms
		case *OrExpr:
			if keyword != "OR" && keyword != "or" {
				t.Fatalf("%q: expected conjunction", query)
			}
			terms = x.Terms
		default:
			t.Fatalf("%q: unexpected expression %T", query, expr)
		}
		if len(terms) != 2 {
			t.Fatalf("%q: expected two conditions", query)
		}
		for i, field := range []string{"a", "b"} {
			condition, ok := terms[i].(*ConditionExpr)
			if !ok || condition.Field != field {
				t.Fatalf("%q: unexpected condition %#v", query, terms[i])
			}
		}
	}
}
