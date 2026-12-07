package cloud

import (
	"encoding/json"
	"io/fs"
	"schemo/frontend/src/i18n"
	"strings"
	"testing"
)

// A heading opens a section when it is the section's title in any language the window speaks, or one
// of the other names that language gives it, whatever its case and spacing.
func TestProseSectionsAreNamedByEveryCatalogue(t *testing.T) {
	files, err := fs.Glob(i18n.Locales, "locales/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no catalogues: %v", err)
	}
	for _, file := range files {
		raw, err := fs.ReadFile(i18n.Locales, file)
		if err != nil {
			t.Fatal(err)
		}
		var catalogue struct {
			Collections map[string]string `json:"collections"`
		}
		if err := json.Unmarshal(raw, &catalogue); err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]string{"docsAuthorization": "auth", "docsErrors": "errors", "docsLimits": "limits"} {
			title := catalogue.Collections[key]
			if got := proseSection("  " + strings.ToUpper(title) + " "); got != want {
				t.Errorf("%s: %q opens %q, want %q", file, title, got, want)
			}
			for other := range strings.SplitSeq(catalogue.Collections[key+"Also"], ",") {
				if other = strings.TrimSpace(other); other != "" && proseSection(other) != want {
					t.Errorf("%s: %q does not open %q", file, other, want)
				}
			}
		}
	}
	if got := proseSection("Getting started"); got != "" {
		t.Errorf("an ordinary heading opens %q", got)
	}
}
