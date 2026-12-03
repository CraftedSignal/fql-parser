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
	rendered.WriteString(string(s.Separator))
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

	separatorIndex := -1
	separator := byte(0)
	if pipeIndex := strings.IndexByte(body, '|'); pipeIndex >= 0 {
		if strings.LastIndexByte(body, '|') != pipeIndex {
			return SortExpression{}, fmt.Errorf("sort expression must contain one property-direction separator")
		}
		separatorIndex, separator = pipeIndex, '|'
	} else {
		separatorIndex = strings.LastIndexByte(body, '.')
		separator = '.'
	}
	if separatorIndex < 0 {
		return SortExpression{}, fmt.Errorf("sort expression requires a property-direction separator")
	}
	if separatorIndex == 0 {
		return SortExpression{}, fmt.Errorf("sort property is empty")
	}
	if separator == '|' && strings.Contains(body[separatorIndex+1:], ".") {
		return SortExpression{}, fmt.Errorf("pipe sort direction cannot contain trailing syntax")
	}

	property := body[:separatorIndex]
	if property == "" {
		return SortExpression{}, fmt.Errorf("sort property is empty")
	}
	if property[0] == '.' || property[len(property)-1] == '.' {
		return SortExpression{}, fmt.Errorf("sort property has an empty path component")
	}
	for start := 0; start < len(property); {
		if err := ctx.Err(); err != nil {
			return SortExpression{}, err
		}
		end := strings.IndexByte(property[start:], '.')
		if end < 0 {
			end = len(property) - start
		}
		component := property[start : start+end]
		if err := validateSortComponent(ctx, component); err != nil {
			return SortExpression{}, err
		}
		start += end + 1
	}

	if strings.Count(property, ".")+1 > MaxSortPropertyDepth {
		return SortExpression{}, fmt.Errorf("sort property exceeds maximum path depth %d", MaxSortPropertyDepth)
	}
	directionText := body[separatorIndex+1:]
	var direction SortDirection
	switch {
	case directionText == "asc":
		direction = SortAscending
	case directionText == "desc":
		direction = SortDescending
	default:
		return SortExpression{}, fmt.Errorf("invalid sort direction %q: want asc or desc", directionText)
	}
	if err := ctx.Err(); err != nil {
		return SortExpression{}, err
	}
	return SortExpression{
		Property:  property,
		Direction: direction,
		Separator: SortSeparator(string(separator)),
		Prefixed:  prefixed,
		Source:    input,
	}, nil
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
