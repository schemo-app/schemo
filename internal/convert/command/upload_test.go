package command_test

import (
	"slices"
	"testing"

	"schemo/internal/convert/command"
	"schemo/internal/domain"
)

// An upload is a body a notation writes as a reference to a file; which notations can is the tool's
// business. The seeds are shaped the way a copy leaves them.
func TestAUploadIsWrittenWhereTheNotationCan(t *testing.T) {
	binary := command.Request{
		Method:   "POST",
		URL:      "https://api.example.com/a",
		BodyKind: domain.BodyBinary,
		BodyFile: "/tmp/logo.png",
	}
	form := command.Request{
		Method:   "POST",
		URL:      "https://api.example.com/a",
		BodyKind: domain.BodyForm,
		Form: []domain.FormRow{
			{Name: "note", Value: "hello", Enabled: true},
			{Name: "logo", Src: "/tmp/logo.png", File: true, Enabled: true},
		},
	}

	cases := []struct {
		name    string
		format  command.Format
		seed    command.Request
		want    string
		omitted []command.Omission
	}{
		{
			name:   "curl writes a whole body as a file it reads",
			format: command.FormatCurl,
			seed:   binary,
			want:   "curl -X POST --data-binary @'/tmp/logo.png' 'https://api.example.com/a'",
		},
		{
			name:   "curl writes the fields of a form, the file among them",
			format: command.FormatCurl,
			seed:   form,
			want: "curl -X POST -F 'note=hello' -F 'logo=@/tmp/logo.png' " +
				"'https://api.example.com/a'",
		},
		{
			name:   "httpie writes the fields of a form, the file among them",
			format: command.FormatHTTPie,
			seed:   form,
			want:   "http --form POST 'https://api.example.com/a' 'note=hello' 'logo@/tmp/logo.png'",
		},
		{
			name:   "PowerShell passes a whole body as a file",
			format: command.FormatPowerShell,
			seed:   binary,
			want: "Invoke-RestMethod -Method POST -Uri 'https://api.example.com/a' " +
				"-InFile '/tmp/logo.png'",
		},
		{
			name:    "wget leaves a whole body out and names the file",
			format:  command.FormatWget,
			seed:    binary,
			want:    "wget --method=POST 'https://api.example.com/a'",
			omitted: []command.Omission{{Kind: command.OmissionUpload, Name: "logo.png"}},
		},
		{
			name:    "fetch leaves a whole body out and names the file",
			format:  command.FormatFetch,
			seed:    binary,
			want:    "fetch('https://api.example.com/a', {\"method\":\"POST\"})",
			omitted: []command.Omission{{Kind: command.OmissionUpload, Name: "logo.png"}},
		},
		{
			name:    "httpie leaves a body that is a whole file out",
			format:  command.FormatHTTPie,
			seed:    binary,
			want:    "http POST 'https://api.example.com/a'",
			omitted: []command.Omission{{Kind: command.OmissionUpload, Name: "logo.png"}},
		},
		{
			name:    "PowerShell leaves the fields of a form out",
			format:  command.FormatPowerShell,
			seed:    form,
			want:    "Invoke-RestMethod -Method POST -Uri 'https://api.example.com/a'",
			omitted: []command.Omission{{Kind: command.OmissionUpload, Name: "logo"}},
		},
		{
			name:    "wget leaves the fields of a form out, naming the file among them",
			format:  command.FormatWget,
			seed:    form,
			want:    "wget --method=POST 'https://api.example.com/a'",
			omitted: []command.Omission{{Kind: command.OmissionUpload, Name: "logo"}},
		},
		{
			name:    "fetch leaves the fields of a form out, naming the file among them",
			format:  command.FormatFetch,
			seed:    form,
			want:    "fetch('https://api.example.com/a', {\"method\":\"POST\"})",
			omitted: []command.Omission{{Kind: command.OmissionUpload, Name: "logo"}},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, omitted := command.Render(c.format, c.seed)
			if got != c.want {
				t.Errorf("Render = %q, want %q", got, c.want)
			}
			if len(omitted) != len(c.omitted) {
				t.Fatalf("omitted = %+v, want %+v", omitted, c.omitted)
			}
			for i := range omitted {
				if omitted[i] != c.omitted[i] {
					t.Errorf("omission %d = %+v, want %+v", i, omitted[i], c.omitted[i])
				}
			}
		})
	}
}

// A body whose file was never chosen is not an upload: there is nothing to write and nothing to
// report, which is what an empty path means everywhere else in the draft too.
func TestABodyWithNoFileChosenWritesNothing(t *testing.T) {
	got, omitted := command.Render(command.FormatCurl, command.Request{
		Method:   "POST",
		URL:      "https://api.example.com/a",
		BodyKind: domain.BodyBinary,
	})
	if got != "curl -X POST 'https://api.example.com/a'" {
		t.Errorf("Render = %q, want the request without a body", got)
	}
	if len(omitted) != 0 {
		t.Errorf("omitted = %+v, want nothing: there was no file to leave out", omitted)
	}
}

// Tools pick the method by the body or refuse the pair, so what a method and a body come to is
// written out, and a body no spelling of the tool sends is named.
func TestAMethodIsWrittenAsTheToolTakesIt(t *testing.T) {
	const address = "https://api.example.com/a"
	text := func(method string) command.Request { return command.Request{Method: method, URL: address, Body: "q"} }
	file := func(method string) command.Request {
		return command.Request{Method: method, URL: address, BodyKind: domain.BodyBinary, BodyFile: "/tmp/a.bin"}
	}
	form := command.Request{Method: "GET", URL: address, BodyKind: domain.BodyForm, Form: []domain.FormRow{
		{Name: "a", Src: "/tmp/a.bin", File: true, Enabled: true},
	}}
	body := []command.Omission{{Kind: command.OmissionBody}}
	upload := []command.Omission{{Kind: command.OmissionUpload, Name: "a.bin"}}

	for _, c := range []struct {
		format  command.Format
		seed    command.Request
		want    string
		omitted []command.Omission
	}{
		{command.FormatCurl, text("GET"), "curl -X GET --data-raw 'q' '" + address + "'", nil},
		{command.FormatCurl, file("GET"), "curl -X GET --data-binary @'/tmp/a.bin' '" + address + "'", nil},
		{command.FormatCurl, form, "curl -X GET -F 'a=@/tmp/a.bin' '" + address + "'", nil},
		{command.FormatCurl, command.Request{Method: "HEAD", URL: address}, "curl -I '" + address + "'", nil},
		{command.FormatCurl, text("HEAD"), "curl -I '" + address + "'", body},
		{command.FormatCurl, file("HEAD"), "curl -I '" + address + "'", upload},
		{command.FormatWget, text("GET"), "wget --method=GET --body-data='q' '" + address + "'", nil},
		{command.FormatHTTPie, text("GET"), "http --raw='q' GET '" + address + "'", nil},
		{command.FormatFetch, text("GET"), "fetch('" + address + `', {"method":"GET"})`, body},
		{command.FormatFetch, text("HEAD"), "fetch('" + address + `', {"method":"HEAD"})`, body},
		{command.FormatPowerShell, text("PROPFIND"),
			"Invoke-RestMethod -CustomMethod PROPFIND -Uri '" + address + "' -Body 'q'", nil},
	} {
		got, omitted := command.Render(c.format, c.seed)
		if got != c.want || !slices.Equal(omitted, c.omitted) {
			t.Errorf("Render(%s) = %q, %+v, want %q, %+v", c.format, got, omitted, c.want, c.omitted)
		}
		if back := command.Parse(got); c.format == command.FormatCurl && back.Request.Method != c.seed.Method {
			t.Errorf("%q is read back as %s", got, back.Request.Method)
		}
	}
}
