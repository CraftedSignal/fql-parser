package fql

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestClassifyClassicAPIPropertyLimitDistinctPropertyBounds(t *testing.T) {
	for _, tc := range []struct {
		name       string
		count      int
		wantStatus ClassicAPIPropertyLimitStatus
	}{
		{name: "twenty distinct", count: 20, wantStatus: ClassicAPIPropertyLimitWithin},
		{name: "twenty one distinct", count: 21, wantStatus: ClassicAPIPropertyLimitExceeds},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := propertyLimitQuery(tc.count)
			got, err := ClassifyClassicAPIPropertyLimit(context.Background(), query)
			if err != nil {
				t.Fatalf("ClassifyClassicAPIPropertyLimit: %v", err)
			}
			if got.Status != tc.wantStatus || got.Occurrences != tc.count || got.DistinctClassicNames != tc.count {
				t.Fatalf("classification = %+v, want status %q and counts %d", got, tc.wantStatus, tc.count)
			}
			if len(got.ParseErrors) != 0 {
				t.Fatalf("unexpected parse errors: %v", got.ParseErrors)
			}
		})
	}
}

func TestClassifyClassicAPIPropertyLimitRepeatedNamesAreIndeterminate(t *testing.T) {
	query := strings.TrimSuffix(strings.Repeat("status:'x'+", 20), "+") + "+status:'y'"
	got, err := ClassifyClassicAPIPropertyLimit(context.Background(), query)
	if err != nil {
		t.Fatalf("ClassifyClassicAPIPropertyLimit: %v", err)
	}
	if got.Status != ClassicAPIPropertyLimitIndeterminate || got.Occurrences != 21 || got.DistinctClassicNames != 1 {
		t.Fatalf("classification = %+v, want indeterminate with 21 occurrences and 1 distinct name", got)
	}
}

func TestClassifyClassicAPIPropertyLimitIndexedAndHashPathsDoNotProveDistinctProperties(t *testing.T) {
	for _, prefix := range []string{"indexed", "#metadata"} {
		t.Run(prefix, func(t *testing.T) {
			query := ""
			for i := 0; i < 21; i++ {
				if i > 0 {
					query += "+"
				}
				if prefix == "indexed" {
					query += fmt.Sprintf("%s[%d]:'x'", prefix, i)
				} else {
					query += fmt.Sprintf("%s%d:'x'", prefix, i)
				}
			}
			got, err := ClassifyClassicAPIPropertyLimit(context.Background(), query)
			if err != nil {
				t.Fatalf("ClassifyClassicAPIPropertyLimit: %v", err)
			}
			if got.Status != ClassicAPIPropertyLimitIndeterminate || got.Occurrences != 21 || got.DistinctClassicNames != 0 {
				t.Fatalf("classification = %+v, want indeterminate with 21 occurrences and no classic-name lower bound", got)
			}
		})
	}
}

func TestClassifyClassicAPIPropertyLimitClassicNamesStillProveOverflowWithExtension(t *testing.T) {
	query := propertyLimitQuery(21) + "+indexed[0]:'x'"
	got, err := ClassifyClassicAPIPropertyLimit(context.Background(), query)
	if err != nil {
		t.Fatalf("ClassifyClassicAPIPropertyLimit: %v", err)
	}
	if got.Status != ClassicAPIPropertyLimitExceeds || got.Occurrences != 22 || got.DistinctClassicNames != 21 {
		t.Fatalf("classification = %+v, want definite overflow from 21 classic names", got)
	}
}

func TestClassifyClassicAPIPropertyLimitNamesIgnoreCase(t *testing.T) {
	query := "status:'x'+STATUS:'y'+Status:'z'"
	got, err := ClassifyClassicAPIPropertyLimit(context.Background(), query)
	if err != nil {
		t.Fatalf("ClassifyClassicAPIPropertyLimit: %v", err)
	}
	if got.Status != ClassicAPIPropertyLimitWithin || got.Occurrences != 3 || got.DistinctClassicNames != 1 {
		t.Fatalf("classification = %+v, want within limit with 3 occurrences and 1 distinct name", got)
	}
}

func TestClassifyClassicAPIPropertyLimitCountsAcrossGroupsAndNotListItems(t *testing.T) {
	query := "(alpha:'x'+(beta:['x','y'],gamma:'z'))"
	got, err := ClassifyClassicAPIPropertyLimit(context.Background(), query)
	if err != nil {
		t.Fatalf("ClassifyClassicAPIPropertyLimit: %v", err)
	}
	if got.Status != ClassicAPIPropertyLimitWithin || got.Occurrences != 3 || got.DistinctClassicNames != 3 {
		t.Fatalf("classification = %+v, want three field occurrences", got)
	}
}

func TestClassifyClassicAPIPropertyLimitSurfacesParseErrors(t *testing.T) {
	got, err := ClassifyClassicAPIPropertyLimit(context.Background(), "status:'x'+")
	if err != nil {
		t.Fatalf("ClassifyClassicAPIPropertyLimit: %v", err)
	}
	if got.Status != ClassicAPIPropertyLimitParseError || len(got.ParseErrors) == 0 {
		t.Fatalf("classification = %+v, want parse error and no property-limit claim", got)
	}
}

func TestClassifyClassicAPIPropertyLimitIgnoresPipeArgumentsAndCountsEventSearchFields(t *testing.T) {
	query := "#event_simpleName=ProcessRollup2 | filter(evil:'x'+another:'y')"
	got, err := ClassifyClassicAPIPropertyLimit(context.Background(), query)
	if err != nil {
		t.Fatalf("ClassifyClassicAPIPropertyLimit: %v", err)
	}
	if got.Status != ClassicAPIPropertyLimitWithin || got.Occurrences != 1 || got.DistinctClassicNames != 0 {
		t.Fatalf("classification = %+v, want only the authored filter field counted without a classic-name lower bound", got)
	}
}

func TestClassifyClassicAPIPropertyLimitHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ClassifyClassicAPIPropertyLimit(ctx, "status:'x'"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestClassifyClassicAPIPropertyLimitChecksContextDuringWalk(t *testing.T) {
	ctx := &cancelAfterErrChecks{Context: context.Background(), cancelAfter: 3}
	if _, err := ClassifyClassicAPIPropertyLimit(ctx, propertyLimitQuery(20)); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled during traversal", err)
	}
}

func TestClassifyClassicAPIPropertyLimitChecksContextAfterParsing(t *testing.T) {
	ctx := &cancelAfterErrChecks{Context: context.Background(), cancelAfter: 2}
	if _, err := ClassifyClassicAPIPropertyLimit(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled after parsing", err)
	}
}

func TestClassifyClassicAPIPropertyLimitUnknownASTIsIndeterminate(t *testing.T) {
	got, err := classifyClassicAPIPropertyLimitExpression(context.Background(), unknownPropertyLimitExpr{})
	if err != nil {
		t.Fatalf("classifyClassicAPIPropertyLimitExpression: %v", err)
	}
	if got.Status != ClassicAPIPropertyLimitIndeterminate {
		t.Fatalf("classification = %+v, want indeterminate for unknown AST node", got)
	}
}

func TestExistingAPIsDoNotApplyClassicAPIPropertyLimit(t *testing.T) {
	query := propertyLimitQuery(21)
	if _, err := Parse(query); err != nil {
		t.Fatalf("Parse behavior changed: %v", err)
	}
	if got := ExtractConditions(query); len(got.Errors) != 0 || len(got.Conditions) != 21 {
		t.Fatalf("ExtractConditions behavior changed: errors=%v conditions=%d", got.Errors, len(got.Conditions))
	}
	if got := AnalyzeQuery(query); len(got.Errors) != 0 || len(got.Conditions) != 21 || got.ExpressionIncomplete {
		t.Fatalf("AnalyzeQuery behavior changed: errors=%v conditions=%d incomplete=%v", got.Errors, len(got.Conditions), got.ExpressionIncomplete)
	}
}

func propertyLimitQuery(count int) string {
	var query strings.Builder
	for i := 1; i <= count; i++ {
		if i > 1 {
			query.WriteByte('+')
		}
		fmt.Fprintf(&query, "property%d:'x'", i)
	}
	return query.String()
}

type cancelAfterErrChecks struct {
	context.Context
	calls       int
	cancelAfter int
}

func (c *cancelAfterErrChecks) Err() error {
	c.calls++
	if c.calls >= c.cancelAfter {
		return context.Canceled
	}
	return nil
}

type unknownPropertyLimitExpr struct{}

func (unknownPropertyLimitExpr) render(*strings.Builder) {}
