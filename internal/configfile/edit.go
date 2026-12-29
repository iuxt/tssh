/*
MIT License

Copyright (c) 2023-2026 The Trzsz SSH Authors.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

package configfile

import (
	"bytes"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Child returns the value of key in a YAML mapping, or nil if absent.
func Child(n *yaml.Node, key string) *yaml.Node {
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// Set updates a dotted path in a YAML mapping, preserving existing comments.
// A nil value removes the field and any mapping left empty by the edit.
func Set(n *yaml.Node, path string, value any) error {
	key, rest, nested := strings.Cut(path, ".")
	old := Child(n, key)
	if nested {
		if old == nil {
			if value == nil {
				return nil
			}
			old = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, old)
		}
		if err := Set(old, rest, value); err != nil {
			return err
		}
		if len(old.Content) > 0 {
			return nil
		}
		value = nil
	}
	if value == nil {
		for i := 0; i < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				n.Content = slices.Delete(n.Content, i, i+2)
				break
			}
		}
		return nil
	}
	var node yaml.Node
	if err := node.Encode(value); err != nil {
		return err
	}
	if old != nil {
		node.HeadComment, node.LineComment, node.FootComment = old.HeadComment, old.LineComment, old.FootComment
		*old = node
	} else {
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, &node)
	}
	return nil
}

// EditHosts edits the hosts sequence of a validated configuration. Each call
// builds a fresh tree so that failed edits can be retried with the original data.
func EditHosts(original []byte, edit func(*yaml.Node) error) ([]byte, error) {
	data := original
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("version: 1\nhosts: []\n")
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	root := doc.Content[0]
	hosts := Child(root, "hosts")
	if hosts == nil {
		if err := Set(root, "hosts", []string{}); err != nil {
			return nil, err
		}
		hosts = Child(root, "hosts")
	}
	hosts.Style = 0
	if err := edit(hosts); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	content := buf.Bytes()
	if bytes.Contains(original, []byte("\r\n")) {
		content = bytes.ReplaceAll(content, []byte("\n"), []byte("\r\n"))
	}
	return content, nil
}
