package command_test

import (
	"reflect"
	"slices"
	"testing"

	"schemo/internal/convert/command"
	"schemo/internal/domain"
)

// A paste of commands is the requests it holds, one per command, and a `# name` line above one
// names it — which is how this app's own copy writes them down.
func TestImportReadsEachCommandWithItsName(t *testing.T) {
	doc, err := command.Import([]byte(`# List users
curl 'https://api.example.com/users?page=2' -H 'Accept: application/json'

# Create a user
curl -X POST https://api.example.com/users -H 'Content-Type: application/json' \
  --data-raw '{"name":"Ada"}'
`))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	nodes := doc.Collections[0].Items
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d, want both commands", len(nodes))
	}

	list := nodes[0]
	if list.Name != "List users" || list.Method != "GET" ||
		list.URL != "https://api.example.com/users?page=2" {
		t.Errorf("first = %+v, want the first command as it was pasted", list)
	}
	if len(list.Params) != 1 || list.Params[0].Name != "page" || !list.Params[0].Enabled {
		t.Errorf("params = %+v, want the query as rows beside the address", list.Params)
	}

	created := nodes[1]
	if created.Name != "Create a user" || created.Method != "POST" ||
		created.BodyKind != domain.BodyJSON || created.Body != `{"name":"Ada"}` {
		t.Errorf("second = %+v, want the second command with its body", created)
	}
	if len(created.Headers) != 1 || created.Headers[0].Name != "Content-Type" {
		t.Errorf("headers = %+v, want what the command carried", created.Headers)
	}
}

// Text with no command in it is refused, and a command that cannot be read is counted rather than
// dropped without a word.
func TestImportCountsWhatItCannotRead(t *testing.T) {
	if _, err := command.Import([]byte("GET https://api.example.com/users\n")); domain.CodeOf(err) != domain.CodeNotCommand {
		t.Errorf("Import = %v, want notCommand", err)
	}
	doc, err := command.Import([]byte("curl https://api.example.com/a\ncurl -X POST 'https://api.example.com/b\n"))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	want := []domain.Skip{{Code: domain.CodeSkippedCommand, Count: 1}}
	if len(doc.Collections[0].Items) != 1 || !reflect.DeepEqual(doc.Skipped, want) {
		t.Errorf("document = %+v, want one request and one command counted", doc)
	}
}

// What this app writes as a command it reads back as the request it was: a body read from a file,
// and a form whose field takes one.
func TestAnUploadReadsBackAsItWasWritten(t *testing.T) {
	for _, request := range []command.Request{
		{Method: "POST", URL: "https://api.example.com/a", BodyKind: domain.BodyBinary, BodyFile: "/tmp/my logo.png"},
		{Method: "POST", URL: "https://api.example.com/a", BodyKind: domain.BodyForm, Form: []domain.FormRow{
			{Name: "note", Value: "hello", Enabled: true},
			{Name: "logo", Src: "/tmp/my logo.png", File: true, Enabled: true},
		}},
	} {
		written, _ := command.Render(command.FormatCurlLines, request)
		doc, err := command.Import([]byte(written))
		if err != nil {
			t.Fatalf("Import(%s): %v", written, err)
		}
		back := doc.Collections[0].Items[0]
		if back.BodyKind != request.BodyKind || back.BodyFile != request.BodyFile ||
			!slices.Equal(back.Form, request.Form) {
			t.Errorf("read back = %+v, want %+v from\n%s", back, request, written)
		}
	}
}

// A login for a scheme this app does not have is counted, and a command that maps loses nothing.
func TestImportCountsALoginItHasNoSchemeFor(t *testing.T) {
	doc, err := command.Import([]byte("curl --aws-sigv4 osc -u id:secret https://api.example.com/a\n" +
		"curl --aws-sigv4 aws:amz:eu-west-1:s3 -u id:secret https://api.example.com/b\n" +
		"curl https://api.example.com/c\n"))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if len(doc.Collections[0].Items) != 3 || len(doc.Skipped) != 1 ||
		doc.Skipped[0] != (domain.Skip{Code: domain.CodeSkippedAuthScheme, Count: 1}) {
		t.Errorf("document = %+v, want three requests and one authorization left out", doc)
	}
}
