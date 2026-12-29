package configfile

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

// Aliases and merge keys could change other hosts when editing this node.
// Null list items would also break the correspondence with typed host indices.
func checkYAMLTree(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Anchor != "" || n.Tag == "!!merge" {
		return fmt.Errorf("第 %d 行：请使用 profiles，不能使用 YAML 锚点或合并键", n.Line)
	}
	if n.Tag == "!!null" {
		return fmt.Errorf("第 %d 行：请删除空字段或提供有效值", n.Line)
	}
	if n.Tag == "!!float" {
		return fmt.Errorf("第 %d 行：请使用整数或带引号的字符串", n.Line)
	}
	for _, child := range n.Content {
		if err := checkYAMLTree(child); err != nil {
			return err
		}
	}
	return nil
}

// Decode reads one configuration document and rejects unknown fields.
// Errors must never echo scalar values, which may contain credentials.
func Decode(data []byte, out any) error {
	var tree yaml.Node
	if err := yaml.Unmarshal(data, &tree); err != nil {
		line, _, _ := strings.Cut(strings.TrimPrefix(err.Error(), "yaml: "), ":")
		if strings.HasPrefix(line, "line ") {
			return fmt.Errorf("%s: YAML 格式错误，请检查缩进和字段", line)
		}
		return fmt.Errorf("YAML 格式错误，请检查缩进和字段")
	}
	if err := checkYAMLTree(&tree); err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		if e, ok := err.(*yaml.TypeError); ok && len(e.Errors) > 0 {
			line, reason, _ := strings.Cut(e.Errors[0], ": ")
			if strings.HasPrefix(reason, "field ") {
				return fmt.Errorf("%s: %s", line, reason)
			}
			return fmt.Errorf("%s: YAML 字段类型错误", line)
		}
		return fmt.Errorf("YAML 格式错误，请检查缩进和字段")
	}
	if dec.Decode(new(yaml.Node)) != io.EOF {
		return fmt.Errorf("只支持一个 YAML 文档")
	}
	return nil
}
