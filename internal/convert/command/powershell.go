package command

// Invoke-RestMethod, whose headers are one `@{ … }` hashtable and whose quotes double rather than
// close and reopen. `-InFile` carries a file body; a form that has one is said, not half written.

import (
	"slices"
	"strings"
)

// powerShellMethods are the ones `-Method` takes; any other goes to `-CustomMethod`.
var powerShellMethods = []string{
	"GET", "HEAD", "POST", "PUT", "DELETE", "TRACE", "OPTIONS", "MERGE", "PATCH",
}

func renderPowerShell(in commandInput) (string, []Omission) {
	flag := "-Method"
	if !slices.Contains(powerShellMethods, in.method) {
		flag = "-CustomMethod"
	}
	parts := []string{"Invoke-RestMethod " + flag + " " + in.method + " -Uri " + psQuote(in.url)}
	if len(in.headers) > 0 {
		pairs := make([]string, 0, len(in.headers))
		for _, h := range in.headers {
			pairs = append(pairs, psQuote(h.Name)+" = "+psQuote(h.Value))
		}
		parts = append(parts, "-Headers @{ "+strings.Join(pairs, "; ")+" }")
	}

	var omitted []Omission
	switch {
	case in.file != "":
		parts = append(parts, "-InFile "+psQuote(in.file))
	case len(in.fields) > 0:
		omitted = in.uploadsOmitted()
	case in.text != "":
		parts = append(parts, "-Body "+psQuote(in.text))
	}
	return strings.Join(parts, " "), omitted
}
