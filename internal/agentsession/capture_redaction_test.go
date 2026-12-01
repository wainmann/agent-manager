package agentsession

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestOpencodeValueEndsMatchValuePatterns(t *testing.T) {
	const (
		opencodeEscapedQuote = `(?:\\+"(?:\\[^"]|[^\\])*(?:\\+"|\\?$)|\\+'(?:\\[^']|[^\\])*(?:\\+'|\\?$))`
		opencodeQuotedValue  = `(?:` + opencodeEscapedQuote + `|"(?:\\[\s\S]|[^"\\])*(?:"|\\?$)|'(?:\\[\s\S]|[^'\\])*(?:'|\\?$))`
	)
	const literalValue = `(?:` + opencodeQuotedValue + `|[^\s"'\\][^\s]*|\\(?:[^\s"'\\][^\s]*|\s|$))`
	const secretValue = `(?:` + opencodeQuotedValue + `|[^\s"'\\]|\\(?:[^"'\\]|$))(?:` + opencodeQuotedValue + `|[^\s"'\\]|\\(?:[\s\S]|$))*`
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`^` + opencodeQuotedValue),
		regexp.MustCompile(`^` + literalValue),
		regexp.MustCompile(`^` + secretValue),
	}
	for _, text := range []string{
		`plain`, `"one"two`, `"one""two"`, `'one'"two"`, `"unfinished`,
		`prefix\"first second\"`, `\\"first second\\"`, `\'first second\'`,
		`first\ second\ third`, "slash\\", "slash\\\nnext", "tab\tform\freturn\rvertical\v",
		`"escaped\" quote"`, "quoted\\界 tail", `"界\" suffix"`,
		`PASSWORD=x"Authorization: 'inner' PASSWORD="first second" missing proxy`,
	} {
		quoted, literal, secret := opencodeValueEnds(text)
		ends := [][]int{quoted, literal, secret}
		for start := range text {
			for index, pattern := range patterns {
				want := 0
				if match := pattern.FindStringIndex(text[start:]); match != nil {
					want = start + match[1]
				}
				if got := ends[index][start]; got != want {
					t.Fatalf("%q at %d, pattern %d: end = %d, want %d", text, start, index, got, want)
				}
			}
		}
	}
}

func TestOpencodeListErrorNestedCredentials(t *testing.T) {
	for _, output := range []string{
		`{"Authorization":"auth=one"} PASSWORD="Authorization: 'nested' tail-secret" missing proxy`,
		`PASSWORD=x"Authorization: 'inner' PASSWORD="first second" missing proxy`,
		`PASSWORD=x"Authorization: 'inner' PASSWORD="outer Authorization: 'nested' first second" missing proxy`,
		`{"Authorization":"Authorization: Token first"} Cookie: session=leak-one; other=leak-two missing proxy`,
		"Authorization: --password \"first\nsecond\" missing proxy",
		`Authorization: "auth"--password "first second" missing proxy`,
	} {
		message := opencodeListError(errors.New("list failed"), []byte(output)).Error()
		for _, secret := range []string{"first", "second", "tail-secret", "leak-one", "leak-two"} {
			if strings.Contains(message, secret) {
				t.Errorf("%q retained %q", output, secret)
			}
		}
	}
}
