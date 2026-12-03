package fql

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxInputSize bounds accepted query text; larger inputs are rejected
	// rather than parsed, keeping worst-case work linear and small.
	MaxInputSize = 128 * 1024
	// MaxDepth bounds grouped and unary expression nesting.
	MaxDepth = 64
)

// Parse parses a Falcon query into an AST. On malformed input err is non-nil
// and the returned Query still holds the partial tree parsed so far.
func Parse(query string) (*Query, error) {
	p := newParser(query)
	q := p.parseQuery()
	if len(p.errors) > 0 {
		return q, fmt.Errorf("%s", strings.Join(p.errors, "; "))
	}
	return q, nil
}

// ParseExpression parses a standalone boolean filter expression (no pipes).
func ParseExpression(input string) (Expr, error) {
	p := newParser(input)
	if len(p.errors) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(p.errors, "; "))
	}
	expr := p.parseExpr(0)
	if p.cur().Type != TokenEOF {
		p.errorf("unexpected trailing input starting at %q", p.cur().Text)
	}
	if len(p.errors) > 0 {
		return expr, fmt.Errorf("%s", strings.Join(p.errors, "; "))
	}
	return expr, nil
}

type parser struct {
	tokens               []Token
	pos                  int
	errors               []string
	input                string
	expressionIncomplete bool
}

func newParser(input string) *parser {
	p := &parser{input: input}
	if len(input) > MaxInputSize {
		p.errors = append(p.errors, fmt.Sprintf("input too large: %d bytes (max %d)", len(input), MaxInputSize))
		p.tokens = []Token{{Type: TokenEOF}}
		return p
	}
	if !utf8.ValidString(input) {
		p.errors = append(p.errors, "query is not valid UTF-8")
		p.tokens = []Token{{Type: TokenEOF}}
		return p
	}
	p.tokens = newLexer(input).lex()
	return p
}

func (p *parser) cur() Token {
	if p.pos >= len(p.tokens) {
		return Token{Type: TokenEOF}
	}
	return p.tokens[p.pos]
}

func (p *parser) peekType(offset int) TokenType {
	if p.pos+offset >= len(p.tokens) {
		return TokenEOF
	}
	return p.tokens[p.pos+offset].Type
}

func (p *parser) next() Token {
	t := p.cur()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return t
}

func (p *parser) errorf(format string, args ...any) {
	t := p.cur()
	p.errors = append(p.errors, fmt.Sprintf("line %d:%d: %s", t.Line, t.Col, fmt.Sprintf(format, args...)))
}

func (p *parser) parseQuery() *Query {
	q := &Query{}
	p.expressionIncomplete = len(p.errors) != 0
	if p.cur().Type != TokenEOF && p.cur().Type != TokenPipe {
		q.Expr = p.parseExpr(0)
		p.expressionIncomplete = p.expressionIncomplete || len(p.errors) != 0
	}
	for p.cur().Type == TokenPipe {
		p.next()
		q.Pipes = append(q.Pipes, p.parsePipe())
	}
	if p.cur().Type != TokenEOF {
		p.errorf("unexpected trailing input starting at %q", p.cur().Text)
		p.expressionIncomplete = true
	}
	return q
}

// parsePipe parses `name(args)` or a bare `name arg...` command after a pipe.
func (p *parser) parsePipe() Pipe {
	if p.cur().Type != TokenWord {
		p.errorf("expected pipe command name, got %q", p.cur().Text)
		p.recoverToPipe()
		return Pipe{Name: "?"}
	}
	name := p.next().Text
	pipe := Pipe{Name: name}
	if p.cur().Type == TokenLParen {
		start := p.next().End
		// Capture raw argument text until the matching close paren.
		depth := 1
		end := len(p.input)
		for p.cur().Type != TokenEOF {
			t := p.cur()
			if t.Type == TokenLParen {
				depth++
			}
			if t.Type == TokenRParen {
				depth--
				if depth == 0 {
					end = t.Pos
					p.next()
					break
				}
			}
			p.next()
		}
		if depth != 0 {
			p.errorf("unterminated pipe arguments for %q", name)
		}
		pipe.Args = strings.Trim(p.input[start:end], " \t\r\n")
	} else {
		// Bare arguments until the next pipe or EOF.
		start := p.cur().Pos
		for p.cur().Type != TokenEOF && p.cur().Type != TokenPipe {
			if p.cur().Type == TokenIllegal {
				p.errorf("unterminated string in pipe arguments for %q", name)
			}
			p.next()
		}
		pipe.Args = strings.Trim(p.input[start:p.cur().Pos], " \t\r\n")
	}
	return pipe
}

func (p *parser) recoverToPipe() {
	for p.cur().Type != TokenEOF && p.cur().Type != TokenPipe {
		p.next()
	}
}

// parseExpr parses a disjunction: AndExpr ( (','|OR) AndExpr )*.
func (p *parser) parseExpr(depth int) Expr {
	if depth > MaxDepth {
		p.errorf("expression nesting too deep (max %d)", MaxDepth)
		p.pos = len(p.tokens) - 1
		return &SearchExpr{}
	}
	first := p.parseAnd(depth)
	terms := []Expr{first}
	for {
		t := p.cur()
		if t.Type == TokenComma || (t.Type == TokenWord && strings.EqualFold(t.Text, "OR") && p.conditionOperatorIndex() < 0) {
			p.next()
			terms = append(terms, p.parseAnd(depth))
			continue
		}
		break
	}
	if len(terms) == 1 {
		return first
	}
	return &OrExpr{Terms: terms}
}

// parseAnd parses a conjunction: Unary ( ('+'|AND|adjacency) Unary )*.
func (p *parser) parseAnd(depth int) Expr {
	first := p.parseUnary(depth)
	terms := []Expr{first}
	for {
		t := p.cur()
		switch {
		case t.Type == TokenPlus:
			p.next()
			terms = append(terms, p.parseUnary(depth))
		case t.Type == TokenWord && strings.EqualFold(t.Text, "AND") && p.conditionOperatorIndex() < 0:
			p.next()
			terms = append(terms, p.parseUnary(depth))
		case p.startsUnary():
			if p.pos > 0 && t.Pos == p.tokens[p.pos-1].End {
				p.errorf("expected whitespace or Boolean separator before %q", t.Text)
			}
			// Space-adjacent terms are an implicit AND (Event Search style):
			// event_simpleName=ProcessRollup2 FileName=cmd.exe
			terms = append(terms, p.parseUnary(depth))
		default:
			if len(terms) == 1 {
				return first
			}
			return &AndExpr{Terms: terms}
		}
	}
}

// startsUnary reports whether the current token can begin a new term.
func (p *parser) startsUnary() bool {
	switch p.cur().Type {
	case TokenBang, TokenLParen, TokenString:
		return true
	case TokenWord:
		// A keyword immediately followed by a field operator starts a condition.
		// Standalone OR/AND keywords are handled by the callers.
		return !isBooleanKeyword(p.cur().Text) || p.conditionOperatorIndex() >= 0
	}
	return false
}

func isBooleanKeyword(word string) bool {
	return strings.EqualFold(word, "OR") || strings.EqualFold(word, "AND")
}

func (p *parser) parseUnary(depth int) Expr {
	if depth > MaxDepth {
		p.errorf("expression nesting too deep (max %d)", MaxDepth)
		p.pos = len(p.tokens) - 1
		return &SearchExpr{}
	}
	t := p.cur()
	if t.Type == TokenBang {
		p.next()
		// `!field:value` reads as a negated condition; `!(...)` as a negated group.
		if p.cur().Type == TokenWord && p.conditionOperatorIndex() >= 0 {
			cond := p.parseCondition()
			if c, ok := cond.(*ConditionExpr); ok {
				c.Negated = true
			}
			return cond
		}
		return &NotExpr{X: p.parsePrimary(depth + 1)}
	}
	if t.Type == TokenWord && strings.EqualFold(t.Text, "NOT") && p.conditionOperatorIndex() < 0 {
		p.next()
		return &NotExpr{X: p.parseUnary(depth + 1)}
	}
	return p.parsePrimary(depth)
}

func isOperatorType(tt TokenType) bool {
	switch tt {
	case TokenColon, TokenNColon, TokenTilde, TokenNTilde, TokenEq, TokenNEq, TokenGT, TokenLT, TokenGTE, TokenLTE:
		return true
	}
	return false
}

func operatorText(tt TokenType) string {
	switch tt {
	case TokenColon:
		return ":"
	case TokenNColon:
		return "!:"
	case TokenTilde:
		return "~"
	case TokenNTilde:
		return "!~"
	case TokenEq:
		return "="
	case TokenNEq:
		return "!="
	case TokenGT:
		return ">"
	case TokenLT:
		return "<"
	case TokenGTE:
		return ">="
	case TokenLTE:
		return "<="
	}
	return "?"
}

func (p *parser) parsePrimary(depth int) Expr {
	t := p.cur()
	switch t.Type {
	case TokenLParen:
		p.next()
		inner := p.parseExpr(depth + 1)
		if p.cur().Type == TokenRParen {
			p.next()
		} else {
			p.errorf("expected ')' to close group")
		}
		return &GroupExpr{X: inner}

	case TokenWord:
		if p.conditionOperatorIndex() >= 0 {
			return p.parseCondition()
		}
		if isBooleanKeyword(t.Text) || strings.EqualFold(t.Text, "NOT") {
			p.errorf("unexpected Boolean operator %q", t.Text)
			// The surrounding conjunction/disjunction owns this separator.
			// Leave it available so recovery retains the following operand.
			return &SearchExpr{}
		}
		p.next()
		return &SearchExpr{Term: t.Text}

	case TokenString:
		p.next()
		return &SearchExpr{Term: t.Text, Quoted: true}

	case TokenEOF:
		p.errorf("unexpected end of query")
		return &SearchExpr{}

	default:
		p.errorf("unexpected token %q", t.Text)
		// A missing Boolean operand must not consume a closing group, a
		// pipeline delimiter, or a separator owned by parseAnd/parseExpr.
		if isValueBoundary(t.Type) || t.Type == TokenPlus || t.Type == TokenComma {
			return &SearchExpr{}
		}
		p.next()
		return &SearchExpr{Term: t.Text}
	}
}

func (p *parser) parseCondition() Expr {
	operatorIndex := p.conditionOperatorIndex()
	if operatorIndex < 0 {
		p.errorf("expected field operator")
		return &SearchExpr{Term: p.next().Text}
	}
	field := strings.TrimSpace(p.input[p.cur().Pos:p.tokens[operatorIndex].Pos])
	p.pos = operatorIndex
	if !validPropertyPath(field) {
		p.errorf("invalid property path %q", field)
	}
	op := operatorText(p.next().Type)
	if op == ":" {
		// Classic FQL puts an optional operator after the property colon.
		switch p.cur().Type {
		case TokenBang:
			p.next()
			op += "!"
		case TokenTilde:
			tilde := p.next()
			op += "~"
			// ~* and ~*! are complete wildcard operators. Consume them
			// only when every operator byte and the quoted value touch;
			// separated stars remain ordinary text-match values.
			if star := p.cur(); star.Type == TokenWord && star.Text == "*" && star.Pos == tilde.End {
				if p.peekType(1) == TokenString && p.tokens[p.pos+1].Pos == star.End {
					p.next()
					op += "*"
				} else if p.peekType(1) == TokenBang && p.tokens[p.pos+1].Pos == star.End && p.peekType(2) == TokenString && p.tokens[p.pos+2].Pos == p.tokens[p.pos+1].End {
					p.next()
					p.next()
					op += "*!"
				}
			}
		case TokenNTilde, TokenGT, TokenGTE, TokenLT, TokenLTE:
			op += operatorText(p.next().Type)
		case TokenWord:
			// A bare star remains an ordinary value unless a quoted value
			// follows it, in which case it is the classic wildcard hint.
			if p.cur().Text == "*" && p.peekType(1) == TokenString && p.tokens[p.pos+1].Pos == p.cur().End {
				p.next()
				op += "*"
			}
		}
	}
	value := p.parseValue()
	return &ConditionExpr{Field: field, Operator: op, Value: value}
}

// validPropertyPath enforces classic FQL property identifiers while retaining
// the parser's Event Search indexed-path extension. Each dotted property part
// starts with a letter and continues with letters, digits, or underscores.
// Balanced bracket segments remain opaque to preserve indexed-path syntax
// accepted by this package; they may follow a property part or another index.
func validPropertyPath(path string) bool {
	// Event Search also permits a leading metadata marker. The event type
	// helper has historically recognized #event_simpleName, and preserve its
	// original field spelling in the AST and extracted condition.
	path = strings.TrimPrefix(path, "#")
	if path == "" {
		return false
	}
	for offset := 0; offset < len(path); {
		r, width := utf8.DecodeRuneInString(path[offset:])
		if !unicode.IsLetter(r) {
			return false
		}
		offset += width
		for offset < len(path) {
			r, width = utf8.DecodeRuneInString(path[offset:])
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
				offset += width
				continue
			}
			break
		}
		for offset < len(path) && path[offset] == '[' {
			depth := 0
			closed := false
			for offset < len(path) {
				switch path[offset] {
				case '[':
					depth++
				case ']':
					depth--
					offset++
					if depth == 0 {
						closed = true
						break
					}
					continue
				}
				if closed {
					break
				}
				offset++
			}
			if !closed {
				return false
			}
		}
		if offset == len(path) {
			return true
		}
		if path[offset] != '.' {
			return false
		}
		offset++
		if offset == len(path) {
			return false
		}
	}
	return true
}

func (p *parser) conditionOperatorIndex() int {
	if p.cur().Type != TokenWord {
		return -1
	}
	expectedPos := p.cur().Pos + len(p.cur().Text)
	brackets := 0
	for index := p.pos + 1; index < len(p.tokens); index++ {
		token := p.tokens[index]
		if token.Pos != expectedPos {
			return -1
		}
		if isOperatorType(token.Type) {
			if brackets != 0 {
				return -1
			}
			return index
		}
		switch token.Type {
		case TokenWord:
			expectedPos = token.Pos + len(token.Text)
		case TokenLBrack:
			brackets++
			expectedPos = token.End
		case TokenRBrack:
			if brackets == 0 {
				return -1
			}
			brackets--
			expectedPos = token.End
		default:
			return -1
		}
	}
	return -1
}

func (p *parser) parseValue() Value {
	t := p.cur()
	switch t.Type {
	case TokenLBrack:
		p.next()
		var list []Value
		for !isValueBoundary(p.cur().Type) && p.cur().Type != TokenRBrack {
			list = append(list, p.parseScalar())
			if p.cur().Type == TokenComma {
				p.next()
				if p.cur().Type == TokenRBrack || p.cur().Type == TokenEOF {
					p.errorf("expected list value after ','")
				}
			} else if p.cur().Type != TokenRBrack && !isValueBoundary(p.cur().Type) {
				p.errorf("expected ',' or ']' after list value")
			}
		}
		if p.cur().Type == TokenRBrack {
			end := p.next().End
			if list == nil {
				list = []Value{}
			}
			return Value{List: list, Source: p.input[t.Pos:end]}
		} else {
			p.errorf("expected ']' to close list")
		}
		if list == nil {
			list = []Value{}
		}
		return Value{List: list}
	default:
		return p.parseScalar()
	}
}

// isValueBoundary identifies delimiters owned by an enclosing group or query.
// Missing operands leave these tokens for their owning parser to consume.
func isValueBoundary(tt TokenType) bool {
	return tt == TokenEOF || tt == TokenRParen || tt == TokenPipe
}

func (p *parser) parseScalar() Value {
	// A *'...' hint after another operator or inside a list: classic FQL is
	// property:[operator]value, with * as the operator after the colon.
	if star := p.cur(); star.Type == TokenWord && star.Text == "*" && p.peekType(1) == TokenString && p.tokens[p.pos+1].Pos == star.End {
		p.errorf("wildcard hint %q is valid only directly after ':'", "*")
		p.next()
	}
	t := p.cur()
	switch t.Type {
	case TokenString:
		p.next()
		return Value{Scalar: t.Text, Quoted: true, Source: p.input[t.Pos:t.End]}
	case TokenWord:
		p.next()
		return Value{Scalar: t.Text, Source: p.input[t.Pos:t.End]}
	case TokenPlus:
		// A leading + is a signed number only when directly followed by a number.
		if p.peekType(1) == TokenWord && p.tokens[p.pos+1].Pos == t.End && unsignedNumber(p.tokens[p.pos+1].Text) {
			p.next()
			word := p.next()
			return Value{Scalar: "+" + word.Text, Source: p.input[t.Pos:word.End]}
		}
		p.errorf("expected value, got %q", t.Text)
		p.next()
		return Value{}
	default:
		p.errorf("expected value, got %q", t.Text)
		if !isValueBoundary(t.Type) && t.Type != TokenComma && t.Type != TokenRBrack {
			p.next()
		}
		return Value{}
	}
}
