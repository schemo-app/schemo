package command

import (
	"cmp"
	"regexp"
	"strings"

	"schemo/internal/domain"
)

// commandStart finds where one command begins in a paste: the tool it is written with, at the start
// of a line, with whatever a terminal puts in front of it.
var commandStart = regexp.MustCompile(`(?m)^[ \t]*(?:\$|>|sudo[ \t]+)?curl(?:\.exe)?\b`)

// Import reads pasted curl commands as the requests of one collection; a `# name` line above one
// names it, which is how this app's own copy writes them down. A command that cannot be read is
// counted and left out, and text with none in it is refused.
func Import(data []byte) (domain.Document, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	starts := commandStart.FindAllStringIndex(text, -1)

	var doc domain.Document
	nodes := []domain.CollectionNode{}
	for index, at := range starts {
		end := len(text)
		if index+1 < len(starts) {
			end = starts[index+1][0]
		}
		reading := Parse(dropTrailing(text[at[0]:end]))
		if reading.Kind != KindOK {
			doc.LeftOut(domain.CodeSkippedCommand, 1)
			continue
		}
		if reading.authLeftOut {
			doc.LeftOut(domain.CodeSkippedAuthScheme, 1)
		}
		nodes = append(nodes, nodeOf(reading.Request, commentAbove(text, at[0]), len(nodes)))
	}
	if len(nodes) == 0 {
		return domain.Document{}, domain.Refuse(domain.CodeNotCommand, domain.ErrNotAllowed, nil)
	}
	doc.Collections = []domain.Collection{{Items: nodes}}
	return doc, nil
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

// nodeOf is a command's request as a collection holds it: the query stays in the address, with
// matching rows beside it, and an unnamed command is called by its address.
func nodeOf(from Request, name string, position int) domain.CollectionNode {
	node := domain.CollectionNode{
		Name:     cmp.Or(name, from.URL),
		Position: int64(position),
		Method:   from.Method,
		URL:      from.URL,
		Params:   domain.QueryRows(from.URL),
		Body:     from.Body,
		BodyKind: from.BodyKind,
		Form:     from.Form,
		BodyFile: from.BodyFile,
		Auth:     from.Auth,
	}
	for _, header := range from.Headers {
		node.Headers = append(node.Headers, domain.Row{Name: header.Name, Value: header.Value, Enabled: true})
	}
	return node
}
