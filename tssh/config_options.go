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
	"math"
	"runtime"
	"strconv"
	"strings"

	"github.com/google/shlex"
)

func getOptionConfig(args *sshArgs, option string) string {
	if value := args.Option.get(option); value != "" {
		return value
	}
	return args.settings().getConfig(args.Destination, option)
}

func getOptionConfigSplits(args *sshArgs, option string) []string {
	if value := args.Option.get(option); value != "" {
		values, err := splitOptionConfigValue(value, option, runtime.GOOS)
		if err != nil {
			warning("split option [%s] value [%s] failed: %v", option, value, err)
		}
		return values
	}
	return args.settings().getConfigSplits(args.Destination, option)
}

func splitOptionConfigValue(value, option, goos string) ([]string, error) {
	if goos == "windows" && (strings.EqualFold(option, "UserKnownHostsFile") ||
		strings.EqualFold(option, "GlobalKnownHostsFile")) {
		// shlex treats backslashes as escapes, but Windows paths use them as separators.
		value = strings.ReplaceAll(value, `\`, "/")
	}
	return shlex.Split(value)
}

func getAllOptionConfig(args *sshArgs, option string) []string {
	return append(args.Option.getAll(option), args.settings().getAllConfig(args.Destination, option)...)
}

func getAllOptionConfigSplits(args *sshArgs, option string) []string {
	var all []string
	for _, value := range args.Option.getAll(option) {
		values, err := shlex.Split(value)
		if err != nil {
			warning("split option [%s] value [%s] failed: %v", option, value, err)
		} else if len(values) > 0 {
			all = append(all, values...)
		}
	}
	values := args.settings().getConfigSplits(args.Destination, option)
	if len(values) > 0 {
		all = append(all, values...)
	}
	return all
}

func convertSshTime(str string) (uint32, error) {
	if str == "" {
		return 0, fmt.Errorf("empty time string")
	}

	var total uint32
	for i := 0; i < len(str); {
		start := i
		// parse integer
		for i < len(str) && str[i] >= '0' && str[i] <= '9' {
			i++
		}
		if start == i {
			return 0, fmt.Errorf("invalid char '%c' at position %d", str[i], i)
		}

		val64, err := strconv.ParseUint(str[start:i], 10, 32)
		if err != nil {
			return 0, fmt.Errorf("value overflow at position %d", start)
		}
		val := uint32(val64)

		// determine multiplier
		multiplier := uint32(1)
		if i < len(str) {
			switch str[i] {
			case 's', 'S':
				multiplier = 1
			case 'm', 'M':
				multiplier = 60
			case 'h', 'H':
				multiplier = 60 * 60
			case 'd', 'D':
				multiplier = 24 * 60 * 60
			case 'w', 'W':
				multiplier = 7 * 24 * 60 * 60
			default:
				return 0, fmt.Errorf("invalid time unit '%c'", str[i])
			}
			i++
		}

		// check overflow
		if val != 0 && multiplier > math.MaxUint32/val {
			return 0, fmt.Errorf("time value overflow")
		}
		val *= multiplier
		if total > math.MaxUint32-val {
			return 0, fmt.Errorf("total seconds overflow")
		}
		total += val
	}

	return total, nil
}

func wildcardToRegexp(pattern string) string {
	var buf strings.Builder
	for _, c := range pattern {
		switch c {
		case '*':
			buf.WriteString(".*")
		case '?':
			buf.WriteByte('.')
		case '(', ')', '[', ']', '{', '}', '.', '+', ',', '-', '^', '$', '|', '\\':
			buf.WriteByte('\\')
			buf.WriteRune(c)
		default:
			buf.WriteRune(c)
		}
	}
	return buf.String()
}
