package fql

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// NormalizeQuery cleans pasted or machine-extracted query text so it lexes
// the way the author intended: markdown code fences are stripped, smart
// quotes become ASCII quotes, and zero-width/non-breaking spaces are removed.
// Text inside an ASCII-quoted value is kept as written.
func NormalizeQuery(query string) string {
	// Keep malformed input byte-for-byte so parser entry points can report it;
	// ranging over invalid UTF-8 would silently replace bytes with U+FFFD.
	if !utf8.ValidString(query) {
		return query
	}
	// Typography first: a leading BOM or zero-width space would hide the fence.
	q := strings.TrimLeftFunc(normalizeTypography(query), unicode.IsSpace)
	// Trailing whitespace belongs to an open literal, even when malformed.
	// Inspect the normalized quote boundaries so smart-quote conversion stays
	// idempotent and escaped quotes follow the same rules as fence handling.
	if fenceBodyQuotesClosed(q) {
		q = strings.TrimRightFunc(q, unicode.IsSpace)
	}

	// Strip only a complete outer Markdown wrapper. A marker embedded in a
	// quoted value, or followed by authored query text, is not a closing fence.
	if strings.HasPrefix(q, "```") && !strings.HasPrefix(q, "````") {
		closingBreak := strings.LastIndexAny(q, "\r\n")
		if closingBreak >= 3 && strings.TrimSpace(q[closingBreak+1:]) == "```" && fenceBodyQuotesClosed(q[3:closingBreak+1]) {
			body := q[3 : closingBreak+1]
			if nl := strings.IndexAny(body, "\r\n"); nl >= 0 {
				// Drop the recognized language tag on the opening fence line.
				// Unknown info text retains the existing best-effort behavior.
				firstLine := strings.TrimSpace(body[:nl])
				if firstLine == "" || isFenceInfoString(firstLine) {
					lineEnd := nl + 1
					if body[nl] == '\r' && lineEnd < len(body) && body[lineEnd] == '\n' {
						lineEnd++
					}
					body = body[lineEnd:]
				}
			}
			q = strings.TrimSpace(body)
		}
	}

	return q
}

// A standalone marker inside an unterminated quoted value belongs to that
// literal, not to the wrapper. Follow the lexer's quote/backslash boundaries
// without allocating another token inventory during normalization.
func fenceBodyQuotesClosed(body string) bool {
	var quote byte
	for i := 0; i < len(body); i++ {
		if quote != 0 {
			if body[i] == '\\' && i+1 < len(body) {
				i++
			} else if body[i] == quote {
				quote = 0
			}
		} else if body[i] == '\'' || body[i] == '"' {
			quote = body[i]
		}
	}
	return quote == 0
}

func normalizeTypography(query string) string {
	var normalized strings.Builder
	normalized.Grow(len(query))

	var quote rune
	escaped := false
	for index, current := range query {
		if escaped {
			normalized.WriteRune(current)
			escaped = false
			continue
		}
		if current == '\\' && quote != 0 {
			normalized.WriteRune(current)
			escaped = true
			continue
		}

		switch current {
		case '\u00a0':
			if quote == '\'' || quote == '"' {
				normalized.WriteRune(current)
				continue
			}
			normalized.WriteByte(' ')
		case '\u200b', '\u200c', '\u200d', '\ufeff':
			if quote == '\'' || quote == '"' {
				normalized.WriteRune(current)
			}
		case '\'', '"':
			if quote == '\u2019' && current == '\'' || quote == '\u201d' && current == '"' {
				normalized.WriteByte('\\')
			}
			normalized.WriteRune(current)
			if quote == 0 {
				quote = current
			} else if quote == current {
				quote = 0
			}
		case '\u2018', '\u2019':
			if quote == '\'' || quote == '"' {
				normalized.WriteRune(current)
				continue
			}
			if quote == '\u2019' && current == '\u2019' && isWordInternalCurlyApostrophe(query, index) {
				normalized.WriteRune(current)
				continue
			}
			normalized.WriteByte('\'')
			if quote == 0 {
				quote = '\u2019'
			} else if quote == '\u2019' {
				quote = 0
			}
		case '\u201c', '\u201d':
			if quote == '\'' || quote == '"' {
				normalized.WriteRune(current)
				continue
			}
			normalized.WriteByte('"')
			if quote == 0 {
				quote = '\u201d'
			} else if quote == '\u201d' {
				quote = 0
			}
		default:
			normalized.WriteRune(current)
		}
	}

	return normalized.String()
}

func isWordInternalCurlyApostrophe(query string, index int) bool {
	previous, _ := utf8.DecodeLastRuneInString(query[:index])
	_, size := utf8.DecodeRuneInString(query[index:])
	next, _ := utf8.DecodeRuneInString(query[index+size:])
	isWordRune := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
	}
	return isWordRune(previous) && isWordRune(next)
}

// isFenceInfoString reports whether s looks like a code-fence language tag
// rather than query content.
func isFenceInfoString(s string) bool {
	if len(s) > 20 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
