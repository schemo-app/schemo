package command

import (
	"regexp"
	"strings"
)

// curlFlags are the flags that take a value. A flag listed here is a flag, so its value is not an
// operand: without the table `curl -o out.json URL` would offer `out.json` as the URL.
var curlFlags = map[string]bool{
	"-X": true, "--request": true, "-H": true, "--header": true, "-d": true, "--data": true,
	"--data-raw": true, "--data-binary": true, "--data-ascii": true, "--data-urlencode": true,
	"--url": true, "-u": true, "--user": true, "-A": true, "--user-agent": true, "-b": true,
	"--cookie": true, "-c": true, "--cookie-jar": true, "-e": true, "--referer": true,
	"-x": true, "--proxy": true, "-o": true, "--output": true, "-T": true, "--upload-file": true,
	"-F": true, "--form": true, "--form-string": true, "-m": true, "--max-time": true,
	"--connect-timeout": true, "--retry": true, "--resolve": true, "--cert": true, "--key": true,
	"--cacert": true, "--capath": true, "--interface": true, "--limit-rate": true, "-w": true,
	"--write-out": true, "-K": true, "--config": true, "--json": true, "--oauth2-bearer": true,
	"-C": true, "--continue-at": true, "-D": true, "--dump-header": true, "-E": true,
	"-r": true, "--range": true, "-U": true, "--proxy-user": true, "-z": true, "--time-cond": true,
	"-Y": true, "-y": true, "-P": true, "-Q": true, "-t": true, "--max-redirs": true,
	"--retry-delay": true, "--retry-max-time": true, "--max-filesize": true, "--url-query": true,
	"--aws-sigv4": true,
}

var (
	// anyChar is `[\s\S]`: everything, newlines included.
	anyChar = "(?s:.)"

	schemeRe    = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9+.-]*://")
	localhostRe = regexp.MustCompile("^localhost(:[0-9]+)?(/|$)")
	portRe      = regexp.MustCompile("^:[0-9]+")
	// A bare host is a dot with something on each side and no `/:@` before the dot, so `jq .` and
	// `extra.txt` are not mistaken for one.
	hostRe = regexp.MustCompile("^[^" + spaceInner + "/:@]+\\.[^" + spaceInner + "/:@]")

	// headRe is the command word, then everything after it.
	headRe = regexp.MustCompile("^([^" + spaceInner + ";]+)" + spaceClass + "*(" + anyChar + "*)$")

	// promptRe is the prompts a copied line may still carry: `$ `, `PS C:\>`, `> ` and `❯ `. `PS>`
	// alone does not match, and a line that keeps its prompt is not a command.
	promptRe = regexp.MustCompile("^(?:\\$" + spaceClass + "+|PS" + spaceClass + "[^>\n]*>" +
		spaceClass + "*|>" + spaceClass + "+|" + cursorChar + spaceClass + "+)+")

	crlfRe = regexp.MustCompile(`\r\n?`)
	sudoRe = regexp.MustCompile("^sudo" + spaceClass + "+")
	// caretQuotedRe is a command whose first quote is escaped the way cmd escapes it.
	caretQuotedRe = regexp.MustCompile("^[^\"']*[" + spaceInner + "]\\^\"")
	trailingFDRe  = regexp.MustCompile(spaceClass + "+[0-9]+" + spaceClass + "*$")
)

// cursorChar is the `❯` of a fancy shell prompt.
const cursorChar = string(rune(0x276f))

// bom is U+FEFF, which a paste from some editors still carries at the front. It is written from its
// code point: a literal one would not survive as Go source.
const bom = string(rune(0xfeff))

func looksLikeURL(s string) bool {
	if schemeRe.MatchString(s) {
		return true
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "{{") {
		return true
	}
	if localhostRe.MatchString(s) {
		return true
	}
	if portRe.MatchString(s) {
		return true
	}
	return hostRe.MatchString(s)
}

// detect requires a leading `curl`, so a non-command paste leaves the field alone. Other notations are
// write-only.
func detect(text string) (string, bool) {
	head := headRe.FindStringSubmatch(trimSpace(text))
	if head == nil {
		return "", false
	}
	switch strings.ToLower(head[1]) {
	case "curl", "curl.exe":
		return head[2], true
	}
	return "", false
}

// What a copied command picks up from the terminal it came from — the BOM, the prompt, sudo, the
// redirections — none of which is the command.
func normalizeInput(text string) string {
	text = strings.TrimPrefix(text, bom)
	text = crlfRe.ReplaceAllString(text, "\n")
	text = promptRe.ReplaceAllString(text, "")
	text = sudoRe.ReplaceAllString(text, "")
	if caretQuotedRe.MatchString(text) {
		text = dropCarets(text)
	}
	return stripRedirection(text)
}

// dropCarets undoes how a command is written for cmd, where a caret stands before every character cmd would
// act on, the quotes included. A caret at the end of a line joins it to the next.
func dropCarets(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '^' {
			i++
			if byteAt(text, i) == '\n' {
				i++
			}
		}
		if i < len(text) {
			out.WriteByte(text[i])
		}
	}
	return out.String()
}

// The cut lands after the file descriptor number that `2>&1` and `2> out` leave behind, and a
// quoted string is skipped rather than cut at.
func stripRedirection(text string) string {
	i := 0
	for i < len(text) {
		c := text[i]
		read := readQuoted
		switch {
		case c == '\'' || c == '"':
		case c == '$' && byteAt(text, i+1) == '\'':
			read = readAnsiC
		case c == '\\' && i+1 < len(text):
			i += 1 + runeSize(text, i+1)
			continue
		default:
			read = nil
		}
		if read != nil {
			if r, ok := read(text, i); ok {
				i = r.next
			} else {
				i++
			}
			continue
		}
		if c == '>' || c == '|' {
			return trailingFDRe.ReplaceAllString(text[:i], "")
		}
		i++
	}
	return text
}
