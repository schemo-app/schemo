package cloud

import (
	"regexp"
	"schemo/internal/domain"
	"slices"
	"strings"
	"unicode"
)

// secretWords make a name look like a credential. They match whole words, so `api_key` and `apiKey`
// match and `monkey` does not.
var secretWords = map[string]bool{
	"token": true, "secret": true, "password": true, "passwd": true, "pass": true, "pwd": true,
	"key": true, "apikey": true, "auth": true, "authorization": true, "bearer": true,
	"session": true, "cookie": true, "signature": true, "credential": true, "credentials": true,
	"private": true,
}

// variableToken is a `{{name}}` as a value is written in terms of one; anything else between braces
// is left alone.
var variableToken = regexp.MustCompile(`\{\{\s*(` + domain.VariableNamePattern + `)\s*\}\}`)

// hiddenNames is every name a page may not carry, with the reason; there is no override. Scopes are
// read together, since a variable referencing a secret anywhere is hidden too.
func hiddenNames(scopes ...[]domain.Variable) map[string]domain.HiddenReason {
	var every []domain.Variable
	for _, scope := range scopes {
		every = append(every, scope...)
	}

	hidden := map[string]domain.HiddenReason{}
	value := map[string]string{}
	for _, variable := range every {
		value[variable.Name] = variable.Value
		if _, held := hidden[variable.Name]; held {
			continue
		}
		switch {
		case variable.Kind == domain.VariableSecret:
			hidden[variable.Name] = domain.HiddenSecret
		case looksLikeSecret(variable.Name):
			hidden[variable.Name] = domain.HiddenLooksSecret
		}
	}

	// Close over references until nothing new is hidden.
	for changed := true; changed; {
		changed = false
		for _, variable := range every {
			if _, held := hidden[variable.Name]; held {
				continue
			}
			for _, name := range referenced(value[variable.Name]) {
				if _, held := hidden[name]; held {
					hidden[variable.Name] = domain.HiddenLinked
					changed = true
					break
				}
			}
		}
	}
	return hidden
}

// looksLikeSecret is whether a name reads like one a credential is kept in.
func looksLikeSecret(name string) bool {
	return slices.ContainsFunc(wordsOf(name), func(word string) bool { return secretWords[word] })
}

// blank notes a name whose written-out value was left off the page, so the person is told of it.
func (p *page) blank(name string) {
	if p.blanked == nil {
		p.blanked = map[string]bool{}
	}
	p.blanked[name] = true
}

// withoutCredentials is a text with the values of credential-like names taken out by one of the
// functions below.
func (p *page) withoutCredentials(text string, take func(text string, blank func(name string)) string) string {
	return take(text, p.blank)
}

// blankQuery empties the credential-like values of an address's query and fragment. The rest of the
// address stays as it was written.
func blankQuery(address string, blank func(name string)) string {
	at := strings.IndexAny(address, "?#")
	if at < 0 {
		return address
	}
	return address[:at] + blankPairs(address[at:], blank)
}

// queryPair is one `name=value` of a query, a fragment or a form body.
var queryPair = regexp.MustCompile(`([^?#&=\s]+)=([^#&\s]+)`)

func blankPairs(text string, blank func(name string)) string {
	return queryPair.ReplaceAllStringFunc(text, func(pair string) string {
		written, _, _ := strings.Cut(pair, "=")
		name := unescaped(written)
		if !looksLikeSecret(name) {
			return pair
		}
		blank(name)
		return written + "="
	})
}

// jsonName is a name of a JSON object with the colon after it.
var jsonName = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"\s*:\s*`)

// blankText empties the credential-like values of a body: of a form's text, or of JSON at any depth.
// JSON is read by its text, since a body with variables in it does not parse, and what is kept keeps
// the way it was written.
func blankText(text string, blank func(name string)) string {
	if !strings.ContainsAny(text, "{[<\n") && strings.Contains(text, "=") {
		return blankPairs(text, blank)
	}
	var out strings.Builder
	for {
		found := jsonName.FindStringSubmatchIndex(text)
		if found == nil {
			out.WriteString(text)
			return out.String()
		}
		name := text[found[2]:found[3]]
		out.WriteString(text[:found[1]])
		text = text[found[1]:]
		if !looksLikeSecret(name) {
			continue
		}
		value := jsonValueLength(text)
		if held := text[:value]; held != "null" && held != `""` {
			blank(name)
			out.WriteString(`""`)
		} else {
			out.WriteString(held)
		}
		text = text[value:]
	}
}

// jsonValueLength is how far the JSON value at the start of a text goes: to the comma or the bracket
// after it, past whatever its own strings and brackets hold.
func jsonValueLength(text string) int {
	depth, quoted, end := 0, false, 0
	for at := 0; at < len(text); at++ {
		switch char := text[at]; {
		case quoted && char == '\\':
			at++
		case char == '"':
			quoted = !quoted
		case quoted:
		case char == '{' || char == '[':
			depth++
		case depth == 0 && (char == ',' || char == '}' || char == ']'):
			return end
		case char == '}' || char == ']':
			depth--
		case char == ' ' || char == '\t' || char == '\r' || char == '\n':
			continue
		}
		end = min(at+1, len(text))
	}
	return end
}

// referenced is the names a value is written in terms of.
func referenced(value string) []string {
	matches := variableToken.FindAllStringSubmatch(value, -1)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		out = append(out, match[1])
	}
	return out
}

// maskText masks every `{{name}}` of a hidden variable, name included: a secret's name is part of it.
func maskText(text string, hidden map[string]domain.HiddenReason) string {
	if len(hidden) == 0 || !strings.Contains(text, "{{") {
		return text
	}
	return variableToken.ReplaceAllStringFunc(text, func(token string) string {
		name := variableToken.FindStringSubmatch(token)[1]
		if _, held := hidden[name]; held {
			return domain.SecretMask
		}
		return token
	})
}

// wordsOf splits a name on separators and case changes: `apiKey`, `API-KEY` and `api_key` are the same words.
func wordsOf(name string) []string {
	var out []string
	var word []rune
	flush := func() {
		if len(word) > 0 {
			out = append(out, strings.ToLower(string(word)))
			word = nil
		}
	}

	runes := []rune(name)
	for index, char := range runes {
		switch {
		case char == '_' || char == '-' || char == '.' || char == ' ':
			flush()
		case unicode.IsUpper(char) && index > 0 &&
			(unicode.IsLower(runes[index-1]) || unicode.IsDigit(runes[index-1])):
			flush()
			word = append(word, char)
		default:
			word = append(word, char)
		}
	}
	flush()
	return out
}
