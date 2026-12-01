package agentsession

import "unicode/utf8"

// Cache value endpoints so overlapping credentials never rescan the same suffix.
func opencodeValueEnds(text string) (quoted, literal, secret []int) {
	quoted = make([]int, len(text)+1)
	literal = make([]int, len(text)+1)
	secret = make([]int, len(text)+1)
	continued := make([]int, len(text)+1)
	continued[len(text)] = len(text)
	double := opencodeQuoteEnds(text, '"', false)
	single := opencodeQuoteEnds(text, '\'', false)
	escapedDouble := opencodeQuoteEnds(text, '"', true)
	escapedSingle := opencodeQuoteEnds(text, '\'', true)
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
					quoted[index] = escapedDouble[nextNonSlash+1]
				case '\'':
					quoted[index] = escapedSingle[nextNonSlash+1]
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

func opencodeQuoteEnds(text string, quote byte, escaped bool) []int {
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
			if escaped && index+1 < len(text) && text[index+1] == quote {
				ends[index] = index + 2
			}
		} else if !escaped && text[index] == quote {
			ends[index] = index + 1
		}
	}
	return ends
}

func opencodeValueSpace(char byte) bool {
	return char == ' ' || char == '\t' || char == '\n' || char == '\f' || char == '\r'
}
