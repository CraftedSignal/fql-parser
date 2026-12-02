package fql

import (
	"context"
	"strings"
)

// ClassicAPIPropertyLimit is the documented maximum number of properties in a
// classic FQL API filter. This check is an opt-in request-limit check; it does
// not validate the full query, its dialect, endpoint schema, operators, pipes,
// or collection-specific restrictions.
const ClassicAPIPropertyLimit = 20

// ClassicAPIPropertyLimitStatus classifies the property-count bounds that can
// be established from the authored filter expression.
type ClassicAPIPropertyLimitStatus string

const (
	// ClassicAPIPropertyLimitWithin means even the number of authored field
	// occurrences is within the documented limit.
	ClassicAPIPropertyLimitWithin ClassicAPIPropertyLimitStatus = "within_limit"
	// ClassicAPIPropertyLimitExceeds means distinct documented classic field
	// names alone exceed the documented limit.
	ClassicAPIPropertyLimitExceeds ClassicAPIPropertyLimitStatus = "exceeds_limit"
	// ClassicAPIPropertyLimitIndeterminate means repeated property references,
	// non-classic property paths, or unknown AST nodes prevent a safe decision.
	ClassicAPIPropertyLimitIndeterminate ClassicAPIPropertyLimitStatus = "indeterminate"
	// ClassicAPIPropertyLimitParseError means the query could not be fully
	// parsed, so no property-limit classification is made.
	ClassicAPIPropertyLimitParseError ClassicAPIPropertyLimitStatus = "parse_error"
)

// ClassicAPIPropertyLimitResult reports a conservative classification of the
// property-count limit for the filter expression only. Occurrences counts
// authored condition fields, while DistinctClassicNames counts case-insensitive
// distinct paths in the documented classic property syntax. Indexed and
// hash-prefixed Event Search paths are excluded from that lower bound.
// ParseErrors prevent classification. Pipe arguments are intentionally
// excluded, and this result does not establish that the query is valid for
// classic FQL or any particular API endpoint.
type ClassicAPIPropertyLimitResult struct {
	Status               ClassicAPIPropertyLimitStatus `json:"status"`
	Occurrences          int                           `json:"occurrences"`
	DistinctClassicNames int                           `json:"distinct_classic_names"`
	ParseErrors          []string                      `json:"parse_errors,omitempty"`
}

// ClassifyClassicAPIPropertyLimit classifies the documented classic API
// property-count limit without changing Parse, ExtractConditions, or
// AnalyzeQuery behavior. A canceled context stops the bounded AST walk. The
// underlying parser also bounds input size and nesting depth; parsing itself
// completes before cancellation is checked during traversal.
func ClassifyClassicAPIPropertyLimit(ctx context.Context, query string) (ClassicAPIPropertyLimitResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ClassicAPIPropertyLimitResult{}, err
	}

	parsed, parseErr := Parse(query)
	if err := ctx.Err(); err != nil {
		return ClassicAPIPropertyLimitResult{}, err
	}
	if parseErr != nil {
		return ClassicAPIPropertyLimitResult{
			Status:      ClassicAPIPropertyLimitParseError,
			ParseErrors: []string{parseErr.Error()},
		}, nil
	}

	return classifyClassicAPIPropertyLimitExpression(ctx, parsed.Expr)
}

func classifyClassicAPIPropertyLimitExpression(ctx context.Context, expression Expr) (ClassicAPIPropertyLimitResult, error) {
	result := ClassicAPIPropertyLimitResult{Status: ClassicAPIPropertyLimitWithin}
	seenClassicNames := make(map[string]struct{})
	stack := []Expr{}
	if expression != nil {
		stack = append(stack, expression)
	}
	unknownNode := false
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return ClassicAPIPropertyLimitResult{}, err
		}
		last := len(stack) - 1
		expression := stack[last]
		stack = stack[:last]
		switch node := expression.(type) {
		case *AndExpr:
			stack = append(stack, node.Terms...)
		case *OrExpr:
			stack = append(stack, node.Terms...)
		case *NotExpr:
			stack = append(stack, node.X)
		case *GroupExpr:
			stack = append(stack, node.X)
		case *ConditionExpr:
			result.Occurrences++
			if isClassicAPIPropertyName(node.Field) {
				seenClassicNames[strings.ToLower(node.Field)] = struct{}{}
			}
		case *SearchExpr:
			// Bare search terms do not name a property.
		case nil:
			unknownNode = true
		default:
			unknownNode = true
		}
	}
	result.DistinctClassicNames = len(seenClassicNames)
	switch {
	case result.DistinctClassicNames > ClassicAPIPropertyLimit:
		result.Status = ClassicAPIPropertyLimitExceeds
	case unknownNode:
		result.Status = ClassicAPIPropertyLimitIndeterminate
	case result.Occurrences <= ClassicAPIPropertyLimit:
		result.Status = ClassicAPIPropertyLimitWithin
	default:
		result.Status = ClassicAPIPropertyLimitIndeterminate
	}
	return result, nil
}

// isClassicAPIPropertyName accepts only the documented property spelling:
// letter-led dotted paths of alphanumeric/underscore segments. Bracketed
// indexes and Event Search hash-prefixed names are intentionally excluded.
func isClassicAPIPropertyName(field string) bool {
	return !strings.ContainsAny(field, "#[]") && validPropertyPath(field)
}
