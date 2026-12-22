package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// hasApp looks for a menu entry that opens the app's links, which is how an AppImage kept outside PATH
// is known. An entry can outlive its app, so the program it starts has to be there.
func (m Machine) hasApp(wanted program) bool {
	if wanted.link == "" {
		return false
	}
	for _, folder := range []string{
		filepath.Join(m.Home, ".local/share/applications"), "/usr/local/share/applications", "/usr/share/applications",
	} {
		entries, _ := filepath.Glob(filepath.Join(folder, "*.desktop"))
		if slices.ContainsFunc(entries, func(path string) bool { return startsApp(path, wanted.link) }) {
			return true
		}
	}
	return false
}

func startsApp(entry, scheme string) bool {
	text, err := os.ReadFile(entry)
	if err != nil || !strings.Contains(string(text), "x-scheme-handler/"+scheme+";") {
		return false
	}
	for line := range strings.Lines(string(text)) {
		command, found := strings.CutPrefix(strings.TrimSpace(line), "Exec=")
		if !found {
			continue
		}
		if quoted, isQuoted := strings.CutPrefix(command, `"`); isQuoted {
			command, _, _ = strings.Cut(quoted, `"`)
		} else {
			// Some entries set variables first: env NAME=value program.
			words := slices.DeleteFunc(strings.Fields(command), func(word string) bool {
				return word == "env" || strings.Contains(word, "=")
			})
			if len(words) == 0 {
				return false
			}
			command = words[0]
		}
		_, err := exec.LookPath(command)
		return err == nil
	}
	return false
}
