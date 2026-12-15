package openapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Both directions keep the order a document is written in: Go maps keep none, and a page that lists
// `type_id` after `name` because of the alphabet is not the page the author wrote.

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

// jsonYAML is a JSON document as a YAML node, with its keys in the order they were written and its
// numbers as written: a big identifier in an example stays the number it was.
func jsonYAML(data []byte) (*yaml.Node, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return readJSON(decoder)
}

func readJSON(decoder *json.Decoder) (*yaml.Node, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token := token.(type) {
	case json.Delim:
		node := &yaml.Node{Kind: yaml.SequenceNode}
		if token == '{' {
			node.Kind = yaml.MappingNode
		}
		for decoder.More() {
			if node.Kind == yaml.MappingNode {
				key, err := decoder.Token()
				if err != nil {
					return nil, err
				}
				name, _ := key.(string)
				node.Content = append(node.Content, scalar("!!str", name))
			}
			value, err := readJSON(decoder)
			if err != nil {
				return nil, err
			}
			node.Content = append(node.Content, value)
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		return node, nil
	case string:
		return scalar("!!str", token), nil
	case json.Number:
		if strings.ContainsAny(token.String(), ".eE") {
			return scalar("!!float", token.String()), nil
		}
		return scalar("!!int", token.String()), nil
	case bool:
		return scalar("!!bool", strconv.FormatBool(token)), nil
	}
	return scalar("!!null", "null"), nil
}

// scalar is one value under its tag: a string that reads as another type is quoted when written.
func scalar(tag, value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
}
