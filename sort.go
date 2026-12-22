package fql

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// MaxSortExpressionSize bounds the accepted authored sort expression.
	MaxSortExpressionSize = 4096
	// MaxSortPropertyDepth bounds dotted components in a property path.
	MaxSortPropertyDepth = 64
)

// SortDirection is the requested sort order.
type SortDirection string

const (
	SortAscending  SortDirection = "asc"
	SortDescending SortDirection = "desc"
)

// SortSeparator is the character separating a property from its direction.
type SortSeparator string

const (
	SortDot  SortSeparator = "."
	SortPipe SortSeparator = "|"
)

// SortExpression is one FQL API sort parameter. Source preserves the authored
// input, while the other fields expose its structured components.
type SortExpression struct {
	// Source is the exact authored input, including prefix, case, and separator.
	Source    string        `json:"source"`
	Property  string        `json:"property"`
	Direction SortDirection `json:"direction"`
	Separator SortSeparator `json:"separator"`
	Prefixed  bool          `json:"prefixed"`
}

// String renders the current structured fields. Source retains the exact input
// that was originally parsed, even if fields are later changed.
func (s SortExpression) String() string {
	var rendered strings.Builder
	if s.Prefixed {
		rendered.WriteString("sort:")
	}
	rendered.WriteString(s.Property)
	separator := s.Separator
	if separator == "" && s.Direction != "" {
		separator = SortDot
	}
	rendered.WriteString(string(separator))
	rendered.WriteString(string(s.Direction))
	return rendered.String()
}

// ParseSortExpression parses one documented FQL API sort expression. It
// accepts the standard `property.direction` form, the optional documented
// `sort:` prefix, and the pipe separator accepted by some APIs. It does not
// accept multiple sort keys.
func ParseSortExpression(input string) (SortExpression, error) {
	return ParseSortExpressionContext(context.Background(), input)
}

// ParseSortExpressionContext parses one sort expression and observes ctx
// before and during bounded input validation. A nil context is treated as
// context.Background().
func ParseSortExpressionContext(ctx context.Context, input string) (SortExpression, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return SortExpression{}, err
	}
	if len(input) == 0 {
		return SortExpression{}, fmt.Errorf("sort expression is empty")
	}
	if len(input) > MaxSortExpressionSize {
		return SortExpression{}, fmt.Errorf("sort expression too large: %d bytes (max %d)", len(input), MaxSortExpressionSize)
	}
	if !utf8.ValidString(input) {
		return SortExpression{}, fmt.Errorf("sort expression is not valid UTF-8")
	}

	body := input
	prefixed := false
	if strings.HasPrefix(body, "sort:") {
		prefixed = true
		body = body[len("sort:"):]
	}
	if body == "" {
		return SortExpression{}, fmt.Errorf("sort prefix requires a property and direction")
	}

	key, err := parseSortKey(ctx, body)
	if err != nil {
		return SortExpression{}, err
	}
	if err := ctx.Err(); err != nil {
		return SortExpression{}, err
	}
	return SortExpression{Source: input, Property: key.Property, Direction: key.Direction, Separator: key.Separator, Prefixed: prefixed}, nil
}

// parseSortKey is the single prefix-free property/direction grammar shared by
// the legacy single-key wrapper and the complete sort specification parser.
func parseSortKey(ctx context.Context, body string) (SortKey, error) {
	separatorIndex := -1
	separator := byte(0)
	directionText := ""
	if pipeIndex := strings.IndexByte(body, '|'); pipeIndex >= 0 {
		if strings.LastIndexByte(body, '|') != pipeIndex {
			return SortKey{}, fmt.Errorf("sort expression must contain one property-direction separator")
		}
		separatorIndex, separator = pipeIndex, '|'
		directionText = body[pipeIndex+1:]
	} else if strings.HasSuffix(body, ".asc") || strings.HasSuffix(body, ".desc") {
		separatorIndex = strings.LastIndexByte(body, '.')
		separator = '.'
		directionText = body[separatorIndex+1:]
	}
	if separatorIndex == 0 {
		return SortKey{}, fmt.Errorf("sort property is empty")
	}
	if separator == '|' && strings.Contains(directionText, ".") {
		return SortKey{}, fmt.Errorf("pipe sort direction cannot contain trailing syntax")
	}

	property := body
	if separatorIndex > 0 {
		property = body[:separatorIndex]
	}
	if property == "" {
		return SortKey{}, fmt.Errorf("sort property is empty")
	}
	if property[0] == '.' || property[len(property)-1] == '.' {
		return SortKey{}, fmt.Errorf("sort property has an empty path component")
	}
	for start := 0; start < len(property); {
		if err := ctx.Err(); err != nil {
			return SortKey{}, err
		}
		end := strings.IndexByte(property[start:], '.')
		if end < 0 {
			end = len(property) - start
		}
		component := property[start : start+end]
		if err := validateSortComponent(ctx, component); err != nil {
			return SortKey{}, err
		}
		start += end + 1
	}

	if strings.Count(property, ".")+1 > MaxSortPropertyDepth {
		return SortKey{}, fmt.Errorf("sort property exceeds maximum path depth %d", MaxSortPropertyDepth)
	}
	direction := SortDescending
	switch {
	case directionText == "asc":
		direction = SortAscending
	case directionText == "desc":
		direction = SortDescending
	case separatorIndex >= 0:
		return SortKey{}, fmt.Errorf("invalid sort direction %q: want asc or desc", directionText)
	}
	var sortSeparator SortSeparator
	if separatorIndex >= 0 {
		sortSeparator = SortSeparator(string(separator))
	}
	return SortKey{Source: body, Property: property, Direction: direction, Separator: sortSeparator}, nil
}

func validateSortComponent(ctx context.Context, component string) error {
	if len(component) == 0 {
		return fmt.Errorf("sort property has an empty path component")
	}
	if !isASCIILetter(component[0]) {
		return fmt.Errorf("invalid sort property component %q", component)
	}
	for i := 1; i < len(component); i++ {
		if i&63 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		c := component[i]
		if !isASCIILetter(c) && (c < '0' || c > '9') && c != '_' {
			return fmt.Errorf("invalid sort property component %q", component)
		}
	}
	return nil
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// SortKey is one prefix-free property and direction in a sort specification.
type SortKey struct {
	Source    string        `json:"source"`
	Property  string        `json:"property"`
	Direction SortDirection `json:"direction"`
	Separator SortSeparator `json:"separator"`
}

// SortSpecification preserves the ordered keys of a complete API sort parameter.
type SortSpecification struct {
	Source   string    `json:"source"`
	Prefixed bool      `json:"prefixed"`
	Keys     []SortKey `json:"keys"`
}

// String renders current structured fields independently of authored Source.
func (s SortKey) String() string {
	separator := s.Separator
	if separator == "" && s.Direction != "" {
		separator = SortDot
	}
	return s.Property + string(separator) + string(s.Direction)
}

// String mechanically renders the current prefix and ordered keys, without
// validating them or rewriting the caller-writable Source metadata.
func (s SortSpecification) String() string {
	var rendered strings.Builder
	if s.Prefixed {
		rendered.WriteString("sort:")
	}
	for i, key := range s.Keys {
		if i > 0 {
			rendered.WriteByte(',')
		}
		rendered.WriteString(key.String())
	}
	return rendered.String()
}

// ParseSortSpecification parses a complete API sort parameter, retaining key
// order and authored spelling. Endpoint property eligibility is not validated.
func ParseSortSpecification(input string) (SortSpecification, error) {
	return ParseSortSpecificationContext(context.Background(), input)
}

// ParseSortSpecificationContext parses one or more comma-separated keys with
// one optional leading sort: prefix. The whole input is bounded by
// MaxSortExpressionSize, and each property by MaxSortPropertyDepth. A nil ctx
// means context.Background; every error returns the exact zero specification.
func ParseSortSpecificationContext(ctx context.Context, input string) (SortSpecification, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return SortSpecification{}, err
	}
	if len(input) == 0 {
		return SortSpecification{}, fmt.Errorf("sort specification is empty")
	}
	if len(input) > MaxSortExpressionSize {
		return SortSpecification{}, fmt.Errorf("sort specification too large: %d bytes (max %d)", len(input), MaxSortExpressionSize)
	}
	if !utf8.ValidString(input) {
		return SortSpecification{}, fmt.Errorf("sort specification is not valid UTF-8")
	}
	body, prefixed := strings.CutPrefix(input, "sort:")
	if body == "" {
		return SortSpecification{}, fmt.Errorf("sort prefix requires a property and direction")
	}
	var keys []SortKey
	for {
		if err := ctx.Err(); err != nil {
			return SortSpecification{}, err
		}
		segment, rest, more := strings.Cut(body, ",")
		key, err := parseSortKey(ctx, segment)
		if err != nil {
			return SortSpecification{}, err
		}
		keys = append(keys, key)
		if !more {
			break
		}
		body = rest
	}
	if err := ctx.Err(); err != nil {
		return SortSpecification{}, err
	}
	return SortSpecification{Source: input, Prefixed: prefixed, Keys: keys}, nil
}
