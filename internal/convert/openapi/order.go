package openapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"go.yaml.in/yaml/v3"
)

// propertyOrder is where the decoder writes down, beside an object's `properties`, the order the
// document lists them in. Go maps keep no order, and a page that lists `type_id` after `name`
// because of the alphabet is not the page the author wrote. The key travels with the schema through
// reference splicing and is read by fieldsOf alone.
const propertyOrder = "x-schemo-property-order"

// orderedJSON decodes one JSON object, noting the order of every `properties` object it holds. It
// answers false for anything that is not exactly one object.
func orderedJSON(data []byte) (map[string]any, bool) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	value, _, err := readValue(decoder, "", false)
	if err != nil {
		return nil, false
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, false
	}
	tree, ok := value.(map[string]any)
	return tree, ok
}

// dataKeys hold a value the document gives as an example, and not a schema: what is in it goes into
// bodies as written, so no order is noted there.
var dataKeys = []string{"example", "examples", "default", "enum", "const"}

// readValue reads the value standing under a key and, for an object, its keys in order.
func readValue(decoder *json.Decoder, under string, data bool) (any, []string, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, nil, err
	}
	switch token {
	case json.Delim('{'):
		object := map[string]any{}
		var keys []string
		var properties []string
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return nil, nil, err
			}
			name, _ := key.(string)
			// Under "properties" a key names a field, whatever it is called.
			isData := data || (under != "properties" && slices.Contains(dataKeys, name))
			value, inner, err := readValue(decoder, name, isData)
			if err != nil {
				return nil, nil, err
			}
			if _, seen := object[name]; !seen {
				keys = append(keys, name)
			}
			object[name] = value
			if name == "properties" {
				properties = inner
			}
		}
		if _, err := decoder.Token(); err != nil {
			return nil, nil, err
		}
		if _, isObject := object["properties"].(map[string]any); isObject && len(properties) > 0 && !data {
			order := make([]any, len(properties))
			for index, name := range properties {
				order[index] = name
			}
			object[propertyOrder] = order
		}
		return object, keys, nil
	case json.Delim('['):
		list := []any{}
		for decoder.More() {
			value, _, err := readValue(decoder, "", data)
			if err != nil {
				return nil, nil, err
			}
			list = append(list, value)
		}
		if _, err := decoder.Token(); err != nil {
			return nil, nil, err
		}
		return list, nil, nil
	default:
		return token, nil, nil
	}
}

var errUnordered = errors.New("yaml node cannot be written in order")

// yamlJSON writes a YAML document as JSON with its mappings in the order they were written. Merge
// keys and anchors to mappings are left to the caller's unordered fallback.
func yamlJSON(node *yaml.Node) ([]byte, error) {
	var out bytes.Buffer
	if err := writeYAML(&out, node); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func writeYAML(out *bytes.Buffer, node *yaml.Node) error {
	switch node.Kind {
	case yaml.DocumentNode:
		if len(node.Content) != 1 {
			return errUnordered
		}
		return writeYAML(out, node.Content[0])
	case yaml.MappingNode:
		out.WriteByte('{')
		for index := 0; index+1 < len(node.Content); index += 2 {
			key := node.Content[index]
			if key.Kind != yaml.ScalarNode || key.Tag == "!!merge" {
				return errUnordered
			}
			if index > 0 {
				out.WriteByte(',')
			}
			name, err := json.Marshal(key.Value)
			if err != nil {
				return err
			}
			out.Write(name)
			out.WriteByte(':')
			if err := writeYAML(out, node.Content[index+1]); err != nil {
				return err
			}
		}
		out.WriteByte('}')
	case yaml.SequenceNode:
		out.WriteByte('[')
		for index, item := range node.Content {
			if index > 0 {
				out.WriteByte(',')
			}
			if err := writeYAML(out, item); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	case yaml.AliasNode:
		return writeYAML(out, node.Alias)
	case yaml.ScalarNode:
		var value any
		if err := node.Decode(&value); err != nil {
			return err
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return errUnordered
		}
		out.Write(encoded)
	default:
		return errUnordered
	}
	return nil
}
