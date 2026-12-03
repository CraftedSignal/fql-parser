package fql

import (
	"strconv"
	"strings"
)

var extractHook func(string)

// Condition is a single extracted field comparison. Alternatives contains both
// bracketed RHS values and merged scalar ORs; Bracketed distinguishes their origin.
// RHS is authoritative syntax provenance when present; the flat projection is
// lossy in Boolean topology and Value/Alternatives remain compatibility fields.
type Condition struct {
	Field           string   `json:"field"`
	Operator        string   `json:"operator"` // raw spelling; includes classic colon-prefixed operators and :*
	Value           string   `json:"value"`
	RHS             *Operand `json:"rhs,omitempty"`
	Negated         bool     `json:"negated"`
	CaseInsensitive bool     `json:"case_insensitive,omitempty"` // ~ text-match and ~* wildcard operators
	LogicalOp       string   `json:"logical_op"`                 // "AND" or "OR" connecting to the previous condition
	Alternatives    []string `json:"alternatives,omitempty"`     // list values and merged same-field ORs
	// Bracketed records source RHS brackets, including empty lists. It does not
	// define endpoint-independent list evaluation or override the raw operator.
	Bracketed bool `json:"bracketed,omitempty"`
	PipeStage int  `json:"pipe_stage"` // 0 = main filter expression
}

// PipeInfo describes one piped command.
type PipeInfo struct {
	Name  string `json:"name"`
	Args  string `json:"args,omitempty"`
	Stage int    `json:"stage"` // 1-based pipe position
}

// ParseResult is the full extraction output for a Falcon query.
type ParseResult struct {
	// ExpressionIncomplete marks a damaged or unparsed filter; flat conditions
	// remain best-effort. Pipe-only diagnostics do not set this flag.
	ExpressionIncomplete bool        `json:"expression_incomplete,omitempty"`
	Conditions           []Condition `json:"conditions"`
	Searches             []string    `json:"searches,omitempty"` // bare free-text search terms
	Pipes                []PipeInfo  `json:"pipes,omitempty"`
	Commands             []string    `json:"commands,omitempty"` // pipe names in order
	Fields               []string    `json:"fields,omitempty"`   // referenced fields, source order, deduped
	Errors               []string    `json:"errors,omitempty"`
}

// ExtractConditions parses a Falcon FQL query and extracts its conditions,
// free-text searches, and pipe commands. It never panics: malformed input
// yields a best-effort result with Errors populated.
func ExtractConditions(query string) (result *ParseResult) {
	return extractConditionsFromParser(query, nil, nil)
}

func extractConditionsFromParser(query string, p *parser, q *Query) (result *ParseResult) {
	result = &ParseResult{Conditions: []Condition{}}
	defer func() {
		if r := recover(); r != nil {
			result.Errors = append(result.Errors, "internal extraction failure")
			result.ExpressionIncomplete = true
		}
	}()
	if extractHook != nil {
		extractHook(query)
	}

	if p == nil {
		p = newParser(query)
	}
	if q == nil {
		q = p.parseQuery()
	}
	result.Errors = append(result.Errors, p.errors...)
	result.ExpressionIncomplete = p.expressionIncomplete

	if q.Expr != nil {
		ex := &extractor{result: result}
		ex.walk(q.Expr, false, "")
	}
	for i, pipe := range q.Pipes {
		result.Pipes = append(result.Pipes, PipeInfo{Name: pipe.Name, Args: pipe.Args, Stage: i + 1})
		result.Commands = append(result.Commands, pipe.Name)
	}

	seen := make(map[string]bool)
	for _, c := range result.Conditions {
		key := c.Field
		if c.Field != "" && !seen[key] {
			seen[key] = true
			result.Fields = append(result.Fields, c.Field)
		}
	}
	return result
}

type extractor struct {
	result *ParseResult
}

// walk emits conditions from the expression tree. negated tracks enclosing
// NOT context; connector is the logical operator joining this subtree to the
// previous sibling ("", "AND", or "OR").
func (ex *extractor) walk(e Expr, negated bool, connector string) {
	switch n := e.(type) {
	case *OrExpr:
		if merged, ok := ex.mergeSameFieldOr(n, negated, connector); ok {
			ex.result.Conditions = append(ex.result.Conditions, merged)
			return
		}
		for i, t := range n.Terms {
			conn := connector
			if i > 0 {
				conn = "OR"
				if negated {
					conn = "AND"
				}
			}
			ex.walk(t, negated, conn)
		}
	case *AndExpr:
		for i, t := range n.Terms {
			conn := connector
			if i > 0 {
				conn = "AND"
				if negated {
					conn = "OR"
				}
			}
			ex.walk(t, negated, conn)
		}
	case *NotExpr:
		ex.walk(n.X, !negated, connector)
	case *GroupExpr:
		ex.walk(n.X, negated, connector)
	case *ConditionExpr:
		ex.result.Conditions = append(ex.result.Conditions, ex.condition(n, negated, connector))
	case *SearchExpr:
		if strings.TrimSpace(n.Term) != "" {
			ex.result.Searches = append(ex.result.Searches, n.Term)
		}
	}
}

func (ex *extractor) condition(c *ConditionExpr, negated bool, connector string) Condition {
	cond := Condition{
		Field:           c.Field,
		Operator:        c.Operator,
		Negated:         negated != c.Negated,
		CaseInsensitive: isTextMatchOperator(c.Operator),
		Bracketed:       c.Value.IsList(),
		LogicalOp:       connector,
		RHS:             operandFromValue(c.Value),
	}
	if c.Value.IsList() {
		alts := make([]string, 0, len(c.Value.List))
		for _, v := range c.Value.List {
			alts = append(alts, v.Scalar)
		}
		cond.Alternatives = alts
		if len(alts) > 0 {
			cond.Value = alts[0]
		}
	} else {
		cond.Value = c.Value.Scalar
	}
	return cond
}

// mergeSameFieldOr collapses an OR group whose terms are all conditions on
// the same field with the same positive operator and unnegated leaves into
// one condition with Alternatives — e.g. (CommandLine:'*a*', CommandLine:'*b*').
func (ex *extractor) mergeSameFieldOr(or *OrExpr, negated bool, connector string) (Condition, bool) {
	if len(or.Terms) < 2 {
		return Condition{}, false
	}
	var conds []*ConditionExpr
	for _, t := range or.Terms {
		c, ok := t.(*ConditionExpr)
		if !ok || c.Value.IsList() || c.Negated {
			return Condition{}, false
		}
		// A union of negative comparisons is not a negated positive union.
		// Keep outer NOT handling separate from each leaf's own polarity.
		switch c.Operator {
		case "!:", "!=", "!~", ":!", ":!~", ":~*!":
			return Condition{}, false
		}
		conds = append(conds, c)
	}
	first := conds[0]
	for _, c := range conds[1:] {
		if c.Field != first.Field || c.Operator != first.Operator || c.Negated != first.Negated {
			return Condition{}, false
		}
	}
	merged := ex.condition(first, negated, connector)
	alts := make([]string, 0, len(conds))
	for _, c := range conds {
		alts = append(alts, c.Value.Scalar)
	}
	merged.Alternatives = alts
	merged.RHS = &Operand{Kind: OperandList, Items: make([]Operand, 0, len(conds))}
	for _, c := range conds {
		operand := operandFromValue(c.Value)
		if operand == nil {
			merged.RHS = nil
			break
		}
		merged.RHS.Items = append(merged.RHS.Items, *operand)
	}
	return merged, true
}

// conditionIdentity keeps predicate metadata separate from the ordered, exact-byte
// Alternatives encoding. LogicalOp is deliberately excluded: it is a connector.
type conditionIdentity struct {
	field, operator, value, alternatives, rhs string
	negated, caseInsensitive, bracketed       bool
	pipeStage                                 int
}

// DeduplicateConditions removes duplicate predicates, preserving first-occurrence
// order and exact field names. Literal bytes and matching/stage metadata
// must agree. LogicalOp is ignored, so this is not a Boolean expression simplifier:
// removing predicates can change arbitrary flat boolean topology. Results retain
// shallow copies of first occurrences and share their Alternatives slices and RHS.
func DeduplicateConditions(conditions []Condition) []Condition {
	seen := make(map[conditionIdentity]bool, len(conditions))
	out := make([]Condition, 0, len(conditions))
	for _, c := range conditions {
		var alternatives strings.Builder
		for _, value := range c.Alternatives {
			// Length prefixes preserve boundaries and arbitrary bytes, including
			// invalid UTF-8. No elements and one empty element remain distinct.
			alternatives.WriteString(strconv.Itoa(len(value)))
			alternatives.WriteByte(':')
			alternatives.WriteString(value)
		}
		key := conditionIdentity{
			field: c.Field, operator: c.Operator, value: c.Value,
			alternatives: alternatives.String(), rhs: operandIdentity(c.RHS), negated: c.Negated,
			caseInsensitive: c.CaseInsensitive, bracketed: c.Bracketed, pipeStage: c.PipeStage,
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, c)
		}
	}
	return out
}

// GetEventTypeFromConditions returns the canonical event type for a query
// that filters on event_simpleName (e.g. "crowdstrike_processrollup2"), or ""
// when no event type filter is present. Only a positive equality (`:`, `=`
// or the wildcard-hinted `:*`) names an event type; negative, comparison and
// text-match operators do not. This is a first-positive-condition/first-alternative
// heuristic, not proof that every matching event has one type. Typed nonstring
// operands are excluded; nil RHS retains the legacy string projection.
func GetEventTypeFromConditions(result *ParseResult) string {
	if result == nil {
		return ""
	}
	for _, c := range result.Conditions {
		field := strings.ToLower(strings.TrimPrefix(c.Field, "#"))
		if field != "event_simplename" || c.Negated {
			continue
		}
		switch c.Operator {
		case ":", "=", ":*":
		default:
			continue
		}
		value, valid := eventTypeConditionValue(c)
		if !valid {
			continue
		}
		value = strings.TrimSpace(strings.ToLower(value))
		if value == "" || strings.ContainsAny(value, "*?") {
			continue
		}
		return "crowdstrike_" + value
	}
	return ""
}

// eventTypeConditionValue reads only the first alternative, preserving the
// helper's historical heuristic. Typed syntax takes precedence over legacy
// projections. Inspecting at most one list edge also bounds caller-owned cycles.
func eventTypeConditionValue(condition Condition) (string, bool) {
	operand := condition.RHS
	if operand == nil {
		if len(condition.Alternatives) > 0 {
			return condition.Alternatives[0], true
		}
		return condition.Value, true
	}
	if operand.Kind == OperandList {
		if operand.Value != "" || len(operand.Items) == 0 {
			return "", false
		}
		operand = &operand.Items[0]
	}
	if len(operand.Items) != 0 {
		return "", false
	}
	switch operand.Kind {
	case OperandString:
		return operand.Value, true
	case OperandBare:
		// These spellings are native primitive operands, never bare names.
		if operand.Value == "null" || operand.Value == "true" || operand.Value == "false" || signedNumber(operand.Value) {
			return "", false
		}
		return operand.Value, true
	default:
		return "", false
	}
}
