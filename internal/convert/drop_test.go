package convert

import (
	"os"
	"path/filepath"
	"testing"

	"schemo/internal/platform"
)

func TestPreviewPathStagesDroppedFileForImport(t *testing.T) {
	h := newHarness(t)
	path := h.file("ledger.postman.json", postmanFile)

	preview, err := h.transfer.PreviewPath(t.Context(), "postman", path)
	if err != nil {
		t.Fatal(err)
	}
	if preview.File != "ledger.postman.json" || preview.Name != "Ledger" || preview.Requests != 3 {
		t.Fatalf("PreviewPath = %+v, want ledger.postman.json containing Ledger and 3 requests", preview)
	}
	if len(h.tree()) != 0 {
		t.Fatal("PreviewPath imported before confirmation")
	}
	summary, err := h.transfer.Apply(t.Context(), preview.Token, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if summary.Requests != 3 || len(h.tree()) != 1 {
		t.Fatalf("Apply = %+v, want 3 requests in one imported collection", summary)
	}
}

func TestPreviewPathRejectsUnreadableOrInvalidFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.json")
	if err := os.WriteFile(path, []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		format string
		path   string
		limit  int64
	}{
		{name: "unknown format", format: "unknown", path: path},
		{name: "missing file", format: "postman", path: path + ".missing"},
		{name: "invalid content", format: "postman", path: path},
		{name: "size limit", format: "postman", path: path, limit: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.transfer.files = &platform.FileReader{MaxBytes: test.limit}
			if _, err := h.transfer.PreviewPath(t.Context(), test.format, test.path); err == nil {
				t.Fatal("PreviewPath succeeded, want an error")
			}
		})
	}
}

// Editors on Windows put a byte order mark before the document, which JSON does not allow.
func TestEveryFormatIsReadBehindAByteOrderMark(t *testing.T) {
	for format, text := range map[string]string{
		"schemo":  `{"schemo":"1.0","collections":[{"name":"Ledger","requests":[],"collections":[]}]}`,
		"postman": postmanFile,
		"openapi": "{\"openapi\":\"3.1.0\",\"info\":{\"title\":\"Ledger\"},\n\t\"paths\":{\"/a\":{\"get\":{}}}}",
		"insomnia": `{"_type":"export","__export_format":4,"resources":[
			{"_id":"wrk_1","_type":"workspace","name":"Ledger"},
			{"_id":"req_1","_type":"request","parentId":"wrk_1","name":"One","method":"GET","url":"https://api.example.com"}]}`,
		"har": `{"log":{"version":"1.2","entries":[{"request":{"method":"GET","url":"https://api.example.com"}}]}}`,
	} {
		t.Run(format, func(t *testing.T) {
			h := newHarness(t)
			marked := string(utf8BOM) + text
			if _, err := h.transfer.PreviewPath(t.Context(), format, h.file("marked.json", marked)); err != nil {
				t.Errorf("PreviewPath = %v", err)
			}
			if _, err := h.transfer.PreviewText(t.Context(), format, marked, ""); err != nil {
				t.Errorf("PreviewText = %v", err)
			}
		})
	}
}
