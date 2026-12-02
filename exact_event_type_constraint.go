package fql

import "strings"

// SyntacticExactEventTypeConstraint reports an agreed exact event_simpleName
// constraint in an error-free, pipe-free filter. Only the authored form
// event_simpleName:['name'] qualifies: raw ':', exactly one quoted string, and
// no negation, wildcard, or empty/blank name. The decoded value is returned
// unchanged, including its case and surrounding whitespace.
//
// AND retains evidence from its constrained children when they agree; OR
// requires every branch to establish the same name. NOT and other constructs
// provide no evidence. Conflicting AND evidence prevents a result, including
// when nested inside a larger expression. Parsing uses MaxInputSize/MaxDepth.
//
// This is filter syntax evidence, not proof of endpoint support, satisfiability,
// schema identity, or runtime output type. Pipes are never certified. It does
// not add a prefix or replace the legacy GetEventTypeFromConditions heuristic.
func SyntacticExactEventTypeConstraint(query string) (string, bool) {
	parsed, err := Parse(query)
	if err != nil || parsed == nil || parsed.Expr == nil || len(parsed.Pipes) != 0 {
		return "", false
	}
	evidence := syntacticExactEventTypeEvidence(parsed.Expr)
	if evidence.conflict || evidence.name == "" {
		return "", false
	}
	return evidence.name, true
}

// Unknown and conflicting evidence are different: ignoring an unknown AND
// sibling is safe, but doing so with (A AND B) would hide disagreement when
// that subtree is combined with another A constraint.
type exactEventTypeEvidence struct {
	name     string
	conflict bool
}

func syntacticExactEventTypeEvidence(expr Expr) exactEventTypeEvidence {
	switch e := expr.(type) {
	case *ConditionExpr:
		if e.Field != "event_simpleName" || e.Operator != ":" || e.Negated || !e.Value.IsList() || len(e.Value.List) != 1 {
			return exactEventTypeEvidence{}
		}
		item := e.Value.List[0]
		if item.IsList() || !item.Quoted || strings.TrimSpace(item.Scalar) == "" || strings.ContainsAny(item.Scalar, "*?") {
			return exactEventTypeEvidence{}
		}
		return exactEventTypeEvidence{name: item.Scalar}
	case *GroupExpr:
		return syntacticExactEventTypeEvidence(e.X)
	case *AndExpr:
		var result exactEventTypeEvidence
		for _, child := range e.Terms {
			value := syntacticExactEventTypeEvidence(child)
			if value.conflict || value.name != "" && result.name != "" && value.name != result.name {
				return exactEventTypeEvidence{conflict: true}
			}
			if value.name != "" {
				result.name = value.name
			}
		}
		return result
	case *OrExpr:
		name, agrees := "", len(e.Terms) > 0
		for _, child := range e.Terms {
			value := syntacticExactEventTypeEvidence(child)
			if value.conflict {
				return exactEventTypeEvidence{conflict: true}
			}
			if value.name == "" {
				agrees = false
			} else if name == "" {
				name = value.name
			} else if name != value.name {
				agrees = false
			}
		}
		if agrees {
			return exactEventTypeEvidence{name: name}
		}
	}
	return exactEventTypeEvidence{}
}
