package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAMenuEntryCountsWhileItsProgramExists(t *testing.T) {
	for name, form := range map[string]string{
		"plain": "%s --open-url %%U", "quoted": `"%s" %%U`, "with variables": "env A=b %s %%U",
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			image := filepath.Join(home, "cursor.AppImage")
			if err := os.WriteFile(image, nil, 0o700); err != nil {
				t.Fatal(err)
			}
			folder := filepath.Join(home, ".local/share/applications")
			if err := os.MkdirAll(folder, 0o755); err != nil {
				t.Fatal(err)
			}
			entry := "[Desktop Entry]\nExec=" + fmt.Sprintf(form, image) + "\nMimeType=text/plain;x-scheme-handler/cursor;\n"
			if err := os.WriteFile(filepath.Join(folder, "cursor.desktop"), []byte(entry), 0o600); err != nil {
				t.Fatal(err)
			}
			machine := Machine{Home: home}
			if !machine.hasApp(program{link: "cursor"}) || machine.hasApp(program{link: "vscode"}) {
				t.Error("want Cursor alone")
			}
			if err := os.Remove(image); err != nil {
				t.Fatal(err)
			}
			if machine.hasApp(program{link: "cursor"}) {
				t.Error("the entry outlived its program and still counts")
			}
		})
	}
}
