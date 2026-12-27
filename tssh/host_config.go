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

package tssh

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

type hostConfigDocument struct {
	path, configPath string
	original         []byte
	hosts            []yamlHost
}

func (c *tsshConfig) document() (*hostConfigDocument, error) {
	c.doLoadConfig()
	if c.loadErr != nil {
		return nil, c.loadErr
	}
	path, err := filepath.Abs(c.configPath)
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	} else if _, linkErr := os.Lstat(path); linkErr == nil {
		return nil, fmt.Errorf("配置路径不可读取：%s", path)
	}
	return &hostConfigDocument{path, c.configPath, c.original, c.config.hosts}, nil
}

func (d *hostConfigDocument) index(alias string) int {
	return slices.IndexFunc(d.hosts, func(h yamlHost) bool { return h.Name == alias })
}

func yamlChild(n *yaml.Node, key string) *yaml.Node {
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func setYAML(n *yaml.Node, path string, value any) error {
	key, rest, nested := strings.Cut(path, ".")
	old := yamlChild(n, key)
	if nested {
		if old == nil {
			if value == nil {
				return nil
			}
			old = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, old)
		}
		if err := setYAML(old, rest, value); err != nil {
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

// Work on a fresh tree for each attempt so a failed edit can be retried.
func (d *hostConfigDocument) change(edit func(*yaml.Node) error) ([]byte, error) {
	data := d.original
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("version: 1\nhosts: []\n")
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	root := doc.Content[0]
	hosts := yamlChild(root, "hosts")
	if hosts == nil {
		if err := setYAML(root, "hosts", []string{}); err != nil {
			return nil, err
		}
		hosts = yamlChild(root, "hosts")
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
	if bytes.Contains(d.original, []byte("\r\n")) {
		content = bytes.ReplaceAll(content, []byte("\n"), []byte("\r\n"))
	}
	return content, nil
}

func (d *hostConfigDocument) save(content []byte, home string) (*tsshConfig, error) {
	index, err := parseConfig(content)
	if err != nil {
		return nil, err
	}
	if err = writeConfigFile(d.path, d.original, content); err != nil {
		return nil, err
	}
	return &tsshConfig{configPath: d.configPath, home: home, config: index, original: content}, nil
}

func setEditorOption(host *yaml.Node, key string, values []string) error {
	if key == "profile" {
		if len(values) == 0 {
			return setYAML(host, key, nil)
		}
		return setYAML(host, key, values[0])
	}
	for _, binding := range hostBindings {
		if !strings.EqualFold(binding.key, key) {
			continue
		}
		if len(values) == 0 {
			return setYAML(host, binding.path, nil)
		}
		var value any = values[0]
		switch binding.kind {
		case reflect.Bool:
			value = strings.EqualFold(values[0], "yes")
		case reflect.Uint16, reflect.Uint32:
			n, err := strconv.ParseUint(values[0], 10, 32)
			if err != nil {
				return fmt.Errorf("%s 需要有效数字", binding.path)
			}
			value = n
		case reflect.Slice:
			if key == "grouplabels" {
				values = strings.Fields(values[0])
			}
			value = values
		}
		return setYAML(host, binding.path, value)
	}
	return fmt.Errorf("未知字段 %s", key)
}

func validateHostAlias(alias string) error {
	if alias == "" {
		return fmt.Errorf("请填写主机别名")
	}
	if strings.ContainsAny(alias, "*?!#=\"'[]\\") || strings.IndexFunc(alias, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) >= 0 {
		return fmt.Errorf("别名不能包含空格、通配符或配置分隔符")
	}
	return nil
}

func validateHostField(key, value string) error {
	if value == "" {
		return nil
	}
	if strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) >= 0 {
		return fmt.Errorf("%s 包含控制字符", key)
	}
	switch key {
	case "Port":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("端口必须为 1–65535")
		}
	case "ConnectTimeout", "ServerAliveInterval", "ServerAliveCountMax":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("%s 必须为非负整数", key)
		}
	case "TerminalKeepAliveInterval":
		n, err := strconv.ParseUint(value, 10, 32)
		if err != nil || n == 0 {
			return fmt.Errorf("字符保活间隔必须为正整数（1–4294967295 秒）")
		}
	case "TerminalKeepAliveChars":
		if _, err := decodeTerminalKeepAliveChars(value); err != nil {
			return fmt.Errorf("保活发送字符的转义无效；空格请填写 \\x20，退格请填写 \\b")
		}
	case "ForwardAgent", "IdentitiesOnly", "PasswordAuthentication", "PubkeyAuthentication", "Compression", "EnableTerminalKeepAlive",
		"ExitOnForwardFailure", "EnableTrzsz", "EnableZmodem", "EnableDragFile", "EnableOSC52", "EnableSessionLog":
		if !strings.EqualFold(value, "yes") && !strings.EqualFold(value, "no") {
			return fmt.Errorf("%s 请填写 yes 或 no", key)
		}
	case "StrictHostKeyChecking":
		if !slices.Contains([]string{"yes", "no", "ask", "accept-new", "off"}, strings.ToLower(value)) {
			return fmt.Errorf("主机密钥检查可选 yes / ask / accept-new / no")
		}
	case "RequestTTY":
		if !slices.Contains([]string{"yes", "no", "auto", "force"}, strings.ToLower(value)) {
			return fmt.Errorf("终端分配可选 auto / yes / no / force")
		}
	}
	return nil
}

var errConfigBusy = errors.New("配置文件已被其他程序修改或正在写入，请重新打开后重试")

// Lock a stable sibling, since replacing the configuration changes its inode.
// Never unlink the lock file: another instance may already have opened it.
func lockConfigFile(path string) (*os.File, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "."+filepath.Base(path)+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := tryConfigLock(lock); err != nil {
		_ = lock.Close()
		return nil, err
	}
	return lock, nil
}

// Serialize tssh writers. Check twice for changes by editors that don't take the lock.
func writeConfigFile(path string, original, content []byte) error {
	lock, err := lockConfigFile(path)
	if err != nil {
		return err
	}
	defer releaseConfigLock(lock)

	current, err := os.ReadFile(path)
	if err != nil && !(os.IsNotExist(err) && original == nil) {
		return err
	}
	if (err == nil && original == nil) || !bytes.Equal(current, original) {
		return fmt.Errorf("配置文件已被其他程序修改，请重新打开后重试")
	}
	mode := os.FileMode(0600)
	if info, err := os.Stat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("配置路径不是普通文件")
		}
		mode = info.Mode().Perm() & 0600
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".tssh-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(mode); err != nil {
		return err
	}
	if _, err := file.Write(content); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	// Recheck immediately before replacing the file, including external creation.
	current, err = os.ReadFile(path)
	if err != nil && !(os.IsNotExist(err) && original == nil) {
		return err
	}
	if (err == nil && original == nil) || !bytes.Equal(current, original) {
		return fmt.Errorf("配置文件已被其他程序修改，请重新打开后重试")
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	return nil
}
