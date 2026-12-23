package agentsession

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Cache value endpoints so overlapping credentials never rescan the same suffix.
func opencodeValueEnds(text string) (quoted, literal, secret []int) {
	quoted = make([]int, len(text)+1)
	literal = make([]int, len(text)+1)
	secret = make([]int, len(text)+1)
	continued := make([]int, len(text)+1)
	continued[len(text)] = len(text)
	depth := opencodeJSONDepth(text)
	double := opencodeQuoteEnds(text, '"', 0)
	single := opencodeQuoteEnds(text, '\'', depth)
	escapedDouble := opencodeEscapedQuoteEnds(text, '"')
	escapedSingle := opencodeEscapedQuoteEnds(text, '\'')
	wordEnd, nextNonSlash := len(text), len(text)
	for index := len(text) - 1; index >= 0; index-- {
		char := text[index]
		if char != '\\' {
			nextNonSlash = index
		}
		if opencodeValueSpace(char) {
			wordEnd = index
		}
		switch char {
		case '"':
			quoted[index] = double[index+1]
		case '\'':
			quoted[index] = single[index+1]
		case '\\':
			if nextNonSlash < len(text) {
				switch text[nextNonSlash] {
				case '"':
					quoted[index] = escapedDouble[index]
				case '\'':
					quoted[index] = escapedSingle[index]
				}
			}
		}
		afterEscape := index + 1
		if char == '\\' && afterEscape < len(text) {
			_, width := utf8.DecodeRuneInString(text[afterEscape:])
			afterEscape += width
		}
		plain := char != '"' && char != '\'' && char != '\\' && !opencodeValueSpace(char)
		switch {
		case quoted[index] != 0:
			continued[index] = continued[quoted[index]]
			literal[index] = quoted[index]
		case plain:
			continued[index] = continued[index+1]
			literal[index] = wordEnd
		case char == '\\':
			continued[index] = continued[afterEscape]
			if index+1 == len(text) {
				literal[index] = len(text)
			} else if opencodeValueSpace(text[index+1]) {
				literal[index] = index + 2
			} else if text[index+1] != '"' && text[index+1] != '\'' && text[index+1] != '\\' {
				literal[index] = wordEnd
			}
		default:
			continued[index] = index
		}
		if quoted[index] != 0 || plain || char == '\\' && (index+1 == len(text) || text[index+1] != '"' && text[index+1] != '\'' && text[index+1] != '\\') {
			secret[index] = continued[index]
		}
	}
	return quoted, literal, secret
}

func opencodeJSONDepth(text string) int {
	depth := 0
	text = strings.TrimSpace(text)
	for len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"' {
		var decoded string
		if err := json.Unmarshal([]byte(text), &decoded); err != nil {
			break
		}
		depth++
		text = decoded
	}
	return depth
}

func opencodeQuoteEnds(text string, quote byte, depth int) []int {
	ends := make([]int, len(text)+1)
	ends[len(text)] = len(text)
	for index := len(text) - 1; index >= 0; index-- {
		ends[index] = ends[index+1]
		if text[index] == '\\' {
			next := index + 1
			if next < len(text) {
				_, width := utf8.DecodeRuneInString(text[next:])
				next += width
			}
			ends[index] = ends[next]
		} else if text[index] == quote && !opencodeSerializedSingleQuote(text, index, quote, depth) {
			ends[index] = index + 1
		}
	}
	return ends
}

// JSON serialization doubles backslashes and leaves single quotes unescaped.
func opencodeSerializedSingleQuote(text string, index int, quote byte, depth int) bool {
	if quote != '\'' || depth == 0 {
		return false
	}
	slashes := 0
	for index > 0 && text[index-1] == '\\' {
		index--
		slashes++
	}
	return slashes>>depth&1 == 1 || slashes%2 == 1
}

func opencodeEscapedQuoteEnds(text string, quote byte) []int {
	ends := make([]int, len(text)+1)
	next := make(map[int]int)
	for index := len(text) - 1; index >= 0; index-- {
		if text[index] != quote {
			continue
		}
		start := index
		for start > 0 && text[start-1] == '\\' {
			start--
		}
		for slash := start; slash < index; slash++ {
			end := next[index-slash]
			if end == 0 {
				end = len(text)
			}
			ends[slash] = end
		}
		width := index - start + 1
		// Each serialization doubles backslashes and adds one before a double quote.
		next[(width&-width)-1] = index + 1
		index = start
	}
	return ends
}

func opencodeValueSpace(char byte) bool {
	return char == ' ' || char == '\t' || char == '\n' || char == '\f' || char == '\r'
}
