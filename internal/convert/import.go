package convert

// Reading a document and counting what it holds. The readers themselves are pure packages beside
// the formats they know — this is only the dispatch, and the walk the counters need.

import (
	"bytes"

	"schemo/internal/cloud"
	"schemo/internal/convert/command"
	"schemo/internal/convert/har"
	"schemo/internal/convert/insomnia"
	"schemo/internal/convert/openapi"
	"schemo/internal/convert/postman"
	"schemo/internal/convert/schemofile"
	"schemo/internal/domain"
)

// read hands the bytes to the reader of the format the source named.
func read(format Format, data []byte) (domain.Document, error) {
	data = bytes.TrimPrefix(data, utf8BOM)
	switch format {
	case FormatSchemo:
		return schemofile.Read(data)
	case FormatPage:
		return cloud.AsDocument(data)
	case FormatPostman:
		return postman.Import(data)
	case FormatOpenAPI:
		return openapi.Import(data)
	case FormatInsomnia:
		return insomnia.Import(data)
	case FormatHAR:
		return har.Import(data)
	case FormatCurl:
		return command.Import(data)
	}
	return domain.Document{}, domain.Refuse(domain.CodeUnknownFormat, domain.ErrNotAllowed,
		domain.Args{"format": string(format)})
}

// count is the requests and folders of some collections, the way the dialog counts what a copy would
// take. A folder is part of that; the collections themselves are not.
func count(collections ...domain.Collection) (requests, folders int) {
	for at := range domain.Walk(collections...) {
		switch {
		case at.Node != nil:
			requests++
		case len(at.Above) > 0:
			folders++
		}
	}
	return requests, folders
}
