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
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"trzsz-ssh/internal/configfile"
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

func (d *hostConfigDocument) save(content []byte, home string) (*tsshConfig, error) {
	index, err := parseConfig(content)
	if err != nil {
		return nil, err
	}
	if err = configfile.Write(d.path, d.original, content); err != nil {
		return nil, err
	}
	return &tsshConfig{configPath: d.configPath, home: home, config: index, original: content}, nil
}

func setEditorOption(host *yaml.Node, key string, values []string) error {
	if key == "profile" {
		if len(values) == 0 {
			return configfile.Set(host, key, nil)
		}
		return configfile.Set(host, key, values[0])
	}
	for _, binding := range hostBindings {
		if !strings.EqualFold(binding.key, key) {
			continue
		}
		if len(values) == 0 {
			return configfile.Set(host, binding.path, nil)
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
		return configfile.Set(host, binding.path, value)
	}
	return fmt.Errorf("未知字段 %s", key)
}
