package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"schemo/internal/domain"
)

func TestImportInsomniaFolderDetectsBothFormats(t *testing.T) {
	t.Parallel()
	const yaml = `type: collection.insomnia.rest/5.0
name: Storefront
collection:
  - name: Products
    meta: {id: fld_products, description: Product requests}
    children:
      - name: Create product
        meta: {description: Adds a product}
        method: POST
        url: "{{ _.base_url }}/products"
        parameters:
          - {name: page, value: 1}
          - {name: hidden, value: true, disabled: true}
        body:
          mimeType: application/json
          text: '{"product":"lamp"}'
        authentication:
          type: apikey
          addTo: queryParams
          key: access_key
          value: "{{ _.credential }}"
environments:
  name: Base Environment
  confidentialKeys: [credential]
  data:
    base_url: https://example.test
    credential: test-credential
  subEnvironments:
    - name: Staging
      data: {base_url: https://staging.example.test}
`
	const json = `{"_type":"export","__export_format":4,"resources":[
		{"_id":"wrk_legacy","_type":"workspace","name":"Legacy"},
		{"_id":"req_list","_type":"request","parentId":"wrk_legacy","name":"List","url":"https://example.test/list"}
	]}`
	path := t.TempDir()
	writeImportFile(t, filepath.Join(path, "01-storefront.json"), yaml)
	writeImportFile(t, filepath.Join(path, "02-legacy.yml"), json)
	writeImportFile(t, filepath.Join(path, "unrelated.yaml"), "openapi: 3.1.0\n")
	writeImportFile(t, filepath.Join(path, "ignored.txt"), yaml)

	d := newDevice(t)
	ctx := t.Context()
	preview, err := d.Transfer.PreviewPath(ctx, "insomnia", path)
	if err != nil {
		t.Fatal(err)
	}
	if preview.File != filepath.Base(path) || preview.Size != len(yaml)+len(json) ||
		preview.Collections != 2 || preview.Folders != 1 || preview.Requests != 2 || preview.Environments != 1 {
		t.Fatalf("PreviewPath = %+v, want the two exports combined", preview)
	}
	tree, err := d.Collections.Tree(ctx)
	if err != nil || len(tree) != 0 {
		t.Fatalf("before Apply: Tree = %v, %v, want empty", tree, err)
	}
	summary, err := d.Transfer.Apply(ctx, preview.Token, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	tree, err = d.Collections.Tree(ctx)
	if err != nil || len(tree) != 2 || tree[0].Name != "Storefront" || tree[1].Name != "Legacy" {
		t.Fatalf("after Apply: Tree = %+v, %v, want Storefront followed by Legacy", tree, err)
	}
	collection, _, err := d.Collections.Full(ctx, tree[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	// The base environment is the collection's; a confidential value stays out of it.
	if len(collection.Variables) != 2 || collection.Variables[0].Name != "base_url" ||
		collection.Variables[1].Name != "credential" || collection.Variables[1].Value != "" ||
		len(collection.Children) != 1 || len(collection.Children[0].Items) != 1 {
		t.Fatalf("Full = %+v, want the base variables and the nested request", collection.Variables)
	}
	request := collection.Children[0].Items[0]
	if request.Method != "POST" || request.Description != "Adds a product" ||
		request.URL != "{{base_url}}/products?page=1" || request.Body != `{"product":"lamp"}` ||
		len(request.Params) != 2 || request.Params[1].Enabled || request.Auth == nil ||
		request.Auth.Type != domain.AuthAPIKey || request.Auth.Fields["place"] != "query" ||
		request.Auth.Fields["value"] != "{{credential}}" {
		t.Errorf("Full = %+v, want the imported HTTP request and its settings", request)
	}
	// The sub environment is a workspace environment with a block for its own collection.
	if len(summary.CreatedEnvironments) != 1 || summary.CreatedEnvironments[0] != "Staging" {
		t.Fatalf("Apply = %+v, want Staging created", summary)
	}
	state, err := d.Environments.State(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, environment := range state.Environments {
		if environment.Name != "Staging" {
			continue
		}
		block := environment.Block(tree[0].ID)
		if len(environment.Vars) != 0 || len(block) != 1 || block[0].Value != "https://staging.example.test" {
			t.Errorf("Staging = %+v, want its base_url in Storefront's block", environment)
		}
		return
	}
	t.Fatal("Apply = no Staging environment")
}

func TestImportHAROverEightMiB(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "large.har")
	data := `{"log":{"entries":[{"request":{"method":"GET","url":"https://example.test/first"},` +
		`"response":{"content":{"text":"` + strings.Repeat("x", 9<<20) + `"}}},` +
		`{"request":{"method":"POST","url":"https://example.test/last","postData":{"text":"kept"}}}],"version":"1.2"}}`
	writeImportFile(t, path, data)

	d := newDevice(t)
	ctx := t.Context()
	preview, err := d.Transfer.PreviewPath(ctx, "har", path)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Size != len(data) || preview.Requests != 2 {
		t.Fatalf("PreviewPath = %+v, want both requests in a %d-byte archive", preview, len(data))
	}
	summary, err := d.Transfer.Apply(ctx, preview.Token, "", "", "")
	if err != nil || summary.Requests != 2 {
		t.Fatalf("Apply = %d requests, %v, want two requests", summary.Requests, err)
	}
}

func writeImportFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}
