package agent

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// record writes values under the person's own registry keys for the length of a test.
func record(t *testing.T, path string, values map[string]string) {
	t.Helper()
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, path) })
	for name, value := range values {
		if err := key.SetStringValue(name, value); err != nil {
			t.Fatal(err)
		}
	}
}

// Windows keeps its records of an app after the app is gone, so each is believed only while the
// program is there.
func TestAWindowsRecordCountsWhileItsProgramExists(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "Un packed", "app.exe")
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	const scheme, app = "schemo-test-link", "Schemo test app"
	record(t, `Software\Classes\`+scheme, nil)
	record(t, `Software\Classes\`+scheme+`\shell`, nil)
	record(t, `Software\Classes\`+scheme+`\shell\open`, nil)
	record(t, `Software\Classes\`+scheme+`\shell\open\command`, map[string]string{"": `"` + binary + `" --open-url -- "%1"`})
	record(t, `Software\Microsoft\Windows\CurrentVersion\Uninstall\`+scheme,
		map[string]string{"DisplayName": app + " (User)", "DisplayIcon": binary + ",0"})

	check := func(want bool) {
		t.Helper()
		for _, wanted := range []program{{link: scheme}, {app: app}} {
			if got := (Machine{}).hasApp(wanted); got != want {
				t.Errorf("hasApp(%+v) = %v, want %v", wanted, got, want)
			}
		}
	}
	check(true)
	if err := os.Remove(binary); err != nil {
		t.Fatal(err)
	}
	check(false)
}
