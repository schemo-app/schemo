package request

// Pasted text read as the requests it holds, for the import's cURL source, and the query string as
// rows and back.

import (
	"regexp"
	"strings"

	"schemo/internal/convert/command"
	"schemo/internal/domain"
)

// commandStart finds where one command begins in a paste: the tool it is written with, at the start
// of a line, with whatever a terminal puts in front of it.
var commandStart = regexp.MustCompile(`(?m)^[ \t]*(?:\$|>|sudo[ \t]+)?curl(?:\.exe)?\b`)

// ReadCommands reads pasted curl commands as requests; a `# name` line above one names it. Text with
// no command is refused.
func ReadCommands(text string) ([]domain.CollectionNode, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	starts := commandStart.FindAllStringIndex(text, -1)
	if len(starts) == 0 {
		return nil, domain.Refuse(domain.CodeNotCommand, domain.ErrNotAllowed, nil)
	}

	out := []domain.CollectionNode{}
	for index, at := range starts {
		end := len(text)
		if index+1 < len(starts) {
			end = starts[index+1][0]
		}
		reading := command.Parse(dropTrailing(text[at[0]:end]))
		if reading.Kind != command.KindOK {
			continue
		}
		out = append(out, nodeOfCommand(reading.Request, commentAbove(text, at[0]), len(out)))
	}
	if len(out) == 0 {
		return nil, domain.Refuse(domain.CodeNotCommand, domain.ErrNotAllowed, nil)
	}
	return out, nil
}

// dropTrailing removes the blank and comment lines a block picked up from before the next command:
// a `# name` line belongs to the command under it, not to the one above.
func dropTrailing(block string) string {
	lines := strings.Split(block, "\n")
	for len(lines) > 0 {
		last := strings.TrimSpace(lines[len(lines)-1])
		if last != "" && !strings.HasPrefix(last, "#") {
			break
		}
		lines = lines[:len(lines)-1]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// commentAbove is the name a `#` line directly above a command gives it. Any other comment is a
// comment, and a blank line ends the naming: it was about something else.
func commentAbove(text string, at int) string {
	before := strings.TrimRight(text[:at], " \t\n")
	if cut := strings.LastIndexByte(before, '\n'); cut >= 0 {
		before = before[cut+1:]
	}
	name, ok := strings.CutPrefix(strings.TrimSpace(before), "#")
	if !ok {
		return ""
	}
	return strings.TrimSpace(name)
}

// nodeOfCommand keeps the query in the address, with matching enabled rows.
func nodeOfCommand(from command.Request, name string, position int) domain.CollectionNode {
	node := domain.CollectionNode{
		Name:     name,
		Position: int64(position),
		Method:   from.Method,
		URL:      from.URL,
		Params:   paramsFromURL(from.URL),
		Body:     from.Body,
		BodyKind: kindOfBody(from),
		Form:     from.Form,
		BodyFile: from.BodyFile,
		Auth:     from.Auth,
	}
	for _, header := range from.Headers {
		node.Headers = append(node.Headers, domain.Row{
			Name: header.Name, Value: header.Value, Enabled: true,
		})
	}
	if node.Name == "" {
		node.Name = from.URL
	}
	return node
}

// kindOfBody is what the body's own declaration names: a command sends a form when it carried form
// fields and says the rest with a Content-Type header, and the editor should open on that kind.
func kindOfBody(from command.Request) domain.BodyKind {
	if from.BodyKind != "" {
		return from.BodyKind
	}
	if len(from.Form) > 0 {
		return domain.BodyForm
	}
	for _, header := range from.Headers {
		if !strings.EqualFold(header.Name, "Content-Type") {
			continue
		}
		media := domain.MediaTypeOf(header.Value)
		switch {
		case domain.IsJSONMedia(media):
			return domain.BodyJSON
		case domain.IsXMLMedia(media):
			return domain.BodyXML
		}
		break
	}
	if from.Body != "" {
		return domain.BodyRaw
	}
	return ""
}

// paramsFromURL decodes the query into rows; the fragment is not a parameter.
func paramsFromURL(raw string) []domain.Row {
	_, query := domain.SplitQuery(raw)
	if query == "" {
		return nil
	}

	out := []domain.Row{}
	for _, pair := range domain.QueryPairs(query) {
		decoded := pair.Decoded()
		out = append(out, domain.Row{Name: decoded.Name, Value: decoded.Value, Enabled: true})
	}
	return out
}
