// Package dotenv reads .env files into variable entries.
package dotenv

import (
	"regexp"
	"strings"
)

type Entry struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
}

// trailingComment is what a line says after its value; a `#` inside a word belongs to the value.
var trailingComment = regexp.MustCompile(`\s+#.*$`)

var secretHint = regexp.MustCompile(`(?i)(TOKEN|SECRET|PASSWORD|KEY|AUTH)`)

// secretName guesses from a name whether what it holds is a secret: a .env file does not say.
func secretName(name string) bool { return secretHint.MatchString(name) }

func Parse(text string) []Entry {
	var out []Entry

	for raw := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		body := line
		if rest, found := strings.CutPrefix(body, "export "); found {
			body = strings.TrimSpace(rest)
		}

		before, after, ok := strings.Cut(body, "=")
		if !ok {
			continue
		}
		name := strings.TrimSpace(before)
		if name == "" {
			continue
		}

		value, quoted := quotedValue(strings.TrimSpace(after))
		if !quoted {
			value = strings.TrimSpace(trailingComment.ReplaceAllString(after, ""))
		}

		out = append(out, Entry{Name: name, Value: value, Secret: secretName(name)})
	}

	return out
}

// quotedValue is what the quotes around a value hold. The closing quote is the first with nothing
// but a comment after it, so an unescaped quote inside the value stays part of it.
func quotedValue(text string) (string, bool) {
	if text == "" || (text[0] != '"' && text[0] != '\'') {
		return "", false
	}
	for at := 1; at < len(text); at++ {
		if text[at] != text[0] {
			continue
		}
		rest := text[at+1:]
		escaped := text[0] == '"' && text[at-1] == '\\'
		if rest == "" || (!escaped && trailingComment.FindString(rest) == rest) {
			return text[1:at], true
		}
	}
	return "", false
}
