package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/tailscale/hujson"
)

// entryName is what the app is called among an agent's MCP servers.
const entryName = "schemo"

// editor rewrites the app's entry in the text of a config. A nil entry removes it. Everything else in
// the text, comments included, stays as the person wrote it.
type editor func(text []byte, section string, entry map[string]any) ([]byte, error)

// editConfig applies the editor to a file, which is written only when its text changes. A missing
// file is made when there is an entry to put in it.
func editConfig(path string, edit editor, section string, entry map[string]any) error {
	// A config linked from a dotfiles folder is changed there; the link stays.
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	before, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && entry == nil {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	mark := []byte("\xef\xbb\xbf")
	text, marked := bytes.CutPrefix(before, mark)
	windows := bytes.Contains(text, []byte("\r\n"))
	if windows {
		text = bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n"))
	}
	after, err := edit(text, section, entry)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if bytes.Equal(after, text) {
		return nil
	}
	if windows {
		after = bytes.ReplaceAll(after, []byte("\n"), []byte("\r\n"))
	}
	if marked {
		after = append(mark, after...)
	}
	return replaceFile(path, after, mode)
}

// replaceFile swaps the contents in one step, so an agent reading the file never sees half of it.
func replaceFile(path string, contents []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	draft, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(draft.Name())
	_, err = draft.Write(contents)
	if err := errors.Join(err, draft.Chmod(mode), draft.Close()); err != nil {
		return err
	}
	return os.Rename(draft.Name(), path)
}

// holds reports whether the entry in a config already says what is wanted. Keys the person or the
// agent added beside ours are theirs, except an address, which would make it a remote server.
func holds(found any, entry map[string]any) bool {
	held, ok := found.(map[string]any)
	if !ok || held["url"] != nil {
		return false
	}
	for key, value := range entry {
		if !reflect.DeepEqual(held[key], value) {
			return false
		}
	}
	return true
}

// editJSON edits JSON with comments and trailing commas, which several agents allow.
func editJSON(text []byte, section string, entry map[string]any) ([]byte, error) {
	if len(bytes.TrimSpace(text)) == 0 {
		text = []byte("{}\n")
	}
	doc, err := hujson.Parse(text)
	if err != nil {
		return nil, err
	}
	root, ok := doc.Value.(*hujson.Object)
	if !ok {
		return nil, errors.New("the config is not a JSON object")
	}
	unit := indentOf(root)

	at := memberOf(root, section)
	if at < 0 {
		if entry == nil {
			return text, nil
		}
		if err := insertMember(root, section, map[string]any{}, 1, unit); err != nil {
			return nil, err
		}
		at = len(root.Members) - 1
	}
	servers, ok := root.Members[at].Value.Value.(*hujson.Object)
	if !ok {
		return nil, fmt.Errorf("%q is not a JSON object", section)
	}

	at = memberOf(servers, entryName)
	switch {
	case entry == nil && at < 0:
		return text, nil
	case entry == nil:
		servers.Members = slices.Delete(servers.Members, at, at+1)
		// A section that only held the app goes with it.
		if len(servers.Members) == 0 && len(bytes.TrimSpace(servers.AfterExtra)) == 0 {
			root.Members = slices.DeleteFunc(root.Members, func(member hujson.ObjectMember) bool {
				return member.Value.Value == hujson.ValueTrimmed(servers)
			})
		}
	case at < 0:
		if err := insertMember(servers, entryName, entry, 2, unit); err != nil {
			return nil, err
		}
	default:
		held := servers.Members[at].Value.Clone()
		held.Standardize()
		var found any
		if err := json.Unmarshal(held.Pack(), &found); err != nil {
			return nil, err
		}
		if holds(found, entry) {
			return text, nil
		}
		value, err := indented(entry, 2, unit)
		if err != nil {
			return nil, err
		}
		servers.Members[at].Value.Value = value
	}
	return doc.Pack(), nil
}

// editClaude edits Claude's config. Claude Code prefers what was added for one folder over what is added
// for all of them, so an address the app served MCP at before would hide the entry: it goes first.
func editClaude(text []byte, section string, entry map[string]any) ([]byte, error) {
	if entry != nil && len(bytes.TrimSpace(text)) > 0 {
		doc, err := hujson.Parse(text)
		if err != nil {
			return nil, err
		}
		if dropOldAddresses(&doc, section) {
			text = doc.Pack()
		}
	}
	return editJSON(text, section, entry)
}

func dropOldAddresses(doc *hujson.Value, section string) bool {
	projects := objectAt(doc.Value, "projects")
	if projects == nil {
		return false
	}
	dropped := false
	for _, project := range projects.Members {
		servers := objectAt(project.Value.Value, section)
		if servers == nil {
			continue
		}
		entry := objectAt(servers, entryName)
		if entry == nil {
			continue
		}
		at := memberOf(entry, "url")
		if at < 0 {
			continue
		}
		if address, ok := entry.Members[at].Value.Value.(hujson.Literal); ok && wasOurs(address.String()) {
			at = memberOf(servers, entryName)
			servers.Members = slices.Delete(servers.Members, at, at+1)
			dropped = true
		}
	}
	return dropped
}

// wasOurs reports whether the address is the one the app served MCP at; the port was the person's choice.
func wasOurs(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && parsed.Path == "/mcp" && slices.Contains([]string{"127.0.0.1", "localhost"}, parsed.Hostname())
}

// objectAt is the object a member holds, or nil.
func objectAt(value hujson.ValueTrimmed, name string) *hujson.Object {
	object, ok := value.(*hujson.Object)
	if !ok {
		return nil
	}
	at := memberOf(object, name)
	if at < 0 {
		return nil
	}
	inner, _ := object.Members[at].Value.Value.(*hujson.Object)
	return inner
}

func memberOf(object *hujson.Object, name string) int {
	return slices.IndexFunc(object.Members, func(member hujson.ObjectMember) bool {
		literal, ok := member.Name.Value.(hujson.Literal)
		return ok && literal.String() == name
	})
}

// indentOf is one level of indentation as the file already has it, two spaces when it does not say.
func indentOf(root *hujson.Object) string {
	if len(root.Members) > 0 {
		before := string(root.Members[0].Name.BeforeExtra)
		if line := strings.LastIndexByte(before, '\n'); line >= 0 {
			if unit := before[line+1:]; unit != "" && strings.TrimSpace(unit) == "" {
				return unit
			}
		}
	}
	return "  "
}

// insertMember appends a member on a line of its own, depth levels in.
func insertMember(object *hujson.Object, name string, value any, depth int, unit string) error {
	inner, err := indented(value, depth, unit)
	if err != nil {
		return err
	}
	before := "\n" + strings.Repeat(unit, depth)
	// A comment after the last member belongs to that member, so it stays above the new one.
	if comment := bytes.TrimRight(object.AfterExtra, " \t\n"); len(comment) > 0 {
		before = string(comment) + before
	}
	object.AfterExtra = []byte("\n" + strings.Repeat(unit, depth-1))
	object.Members = append(object.Members, hujson.ObjectMember{
		Name:  hujson.Value{BeforeExtra: []byte(before), Value: hujson.String(name)},
		Value: hujson.Value{BeforeExtra: []byte(" "), Value: inner},
	})
	return nil
}

func indented(value any, depth int, unit string) (hujson.ValueTrimmed, error) {
	raw, err := json.MarshalIndent(value, strings.Repeat(unit, depth), unit)
	if err != nil {
		return nil, err
	}
	parsed, err := hujson.Parse(raw)
	return parsed.Value, err
}

var tomlHeader = regexp.MustCompile(`^\s*\[`)

// editTOML replaces the entry's tables as text, then reads both texts to prove nothing else moved: a
// config written in a way the text edit does not follow is refused, not damaged.
func editTOML(text []byte, section string, entry map[string]any) ([]byte, error) {
	before, err := readTOML(text)
	if err != nil {
		return nil, err
	}
	servers, _ := before[section].(map[string]any)
	found, listed := servers[entryName]
	if entry == nil && !listed || entry != nil && holds(found, entry) {
		return text, nil
	}

	after := withoutTable(string(text), section)
	want := maps.Clone(before)
	rest := maps.Clone(servers)
	delete(rest, entryName)
	if entry != nil {
		body, err := toml.Marshal(entry)
		if err != nil {
			return nil, err
		}
		if after = strings.TrimRight(after, "\n"); after != "" {
			after += "\n\n"
		}
		after += "[" + section + "." + entryName + "]\n" + string(body)
		if rest == nil {
			rest = map[string]any{}
		}
		rest[entryName] = entry
	}
	want[section] = rest

	got, err := readTOML([]byte(after))
	if err != nil || !reflect.DeepEqual(withoutEmpty(got, section), withoutEmpty(want, section)) {
		return nil, errors.New("the config is written in a way the app cannot edit safely")
	}
	return []byte(after), nil
}

func readTOML(text []byte) (map[string]any, error) {
	doc := map[string]any{}
	err := toml.Unmarshal(text, &doc)
	return doc, err
}

// withoutEmpty drops a section with nothing in it: a header that is left over says the same as none.
func withoutEmpty(doc map[string]any, section string) map[string]any {
	if servers, ok := doc[section].(map[string]any); ok && len(servers) == 0 {
		delete(doc, section)
	}
	return doc
}

// withoutTable drops the entry's table and the tables under it, up to the comments that lead the next
// one.
func withoutTable(text, section string) string {
	own := regexp.MustCompile(`^\s*\[\s*` + regexp.QuoteMeta(section) + `\s*\.\s*["']?` + entryName + `["']?\s*[.\]]`)
	var kept, held []string
	inside := false
	for line := range strings.SplitAfterSeq(text, "\n") {
		if tomlHeader.MatchString(line) {
			inside = own.MatchString(line)
		}
		blank := strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#")
		switch {
		case !inside:
			kept = append(append(kept, held...), line)
			held = nil
		case blank:
			held = append(held, line)
		default:
			held = nil
		}
	}
	return strings.Join(append(kept, held...), "")
}
