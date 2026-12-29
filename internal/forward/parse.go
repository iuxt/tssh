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

// Package forward parses SSH forwarding rules from command-line options and configuration.
package forward

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

// Bind represents a listener for dynamic, local or remote forwarding.
// A nil Addr uses the configured default. An empty address binds all interfaces.
// Port is -1 when Addr is a Unix socket path.
type Bind struct {
	Argument string
	Addr     *string
	Port     int
}

func (b *Bind) String() string {
	return b.Argument
}

// Rule describes a local or remote forward. Argument preserves the original
// specification. A port of -1 denotes a Unix socket on that side.
type Rule struct {
	Argument string
	BindAddr *string
	BindPort int
	DestHost string
	DestPort int
}

func (f *Rule) String() string {
	return f.Argument
}

var portOnlyRegexp = regexp.MustCompile(`^\d+$`)
var ipv6AndPortRegexp = regexp.MustCompile(`^\[([:\da-fA-F]+)\]:(\d+)$`)
var doubleIPv6Regexp = regexp.MustCompile(`^\[([:\da-fA-F]+)\]:(\d+):\[([:\da-fA-F]+)\]:(\d+)$`)
var firstIPv6Regexp = regexp.MustCompile(`^\[([:\da-fA-F]+)\]:(\d+):([^:]+):(\d+)$`)
var secondIPv6Regexp = regexp.MustCompile(`^([^:]+)?:(\d+):\[([:\da-fA-F]+)\]:(\d+)$`)
var middleIPv6Regexp = regexp.MustCompile(`^(\d+):\[([:\da-fA-F]+)\]:(\d+)$`)
var unixSocketRegexp = regexp.MustCompile(`^\/.+$`)

// IsIPv6Host reports whether host can be used as an IPv6 literal in a forwarding rule.
// The caller supplies the address without brackets.
func IsIPv6Host(host string) bool {
	return net.ParseIP(host) != nil && ipv6AndPortRegexp.MatchString(net.JoinHostPort(host, "0"))
}

// ParseBind parses a listening address and port or a Unix socket path.
func ParseBind(str string) (*Bind, error) {
	str = strings.TrimSpace(str)

	newBind := func(addr *string, port string) (*Bind, error) {
		p, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("invalid bind specification [%s]: %v", str, err)
		}
		return &Bind{str, addr, int(p)}, nil
	}

	if portOnlyRegexp.MatchString(str) {
		return newBind(nil, str)
	}

	tokens := strings.Split(str, "/")
	if len(tokens) == 2 && portOnlyRegexp.MatchString(tokens[1]) {
		return newBind(&tokens[0], tokens[1])
	}

	match := ipv6AndPortRegexp.FindStringSubmatch(str)
	if len(match) == 3 {
		return newBind(&match[1], match[2])
	}

	tokens = strings.Split(str, ":")
	if len(tokens) == 2 && portOnlyRegexp.MatchString(tokens[1]) {
		return newBind(&tokens[0], tokens[1])
	}

	if unixSocketRegexp.MatchString(str) {
		return &Bind{str, &str, -1}, nil
	}

	return nil, fmt.Errorf("invalid bind specification: %s", str)
}

// ParseEndpoints parses the two whitespace-separated endpoints of a configuration
// entry after token expansion. Pass the same string twice when there are no tokens.
func ParseEndpoints(str, expandedStr string) (*Rule, error) {
	tokens := strings.Fields(expandedStr)
	if len(tokens) != 2 {
		return nil, fmt.Errorf("invalid forwarding config: %s", str)
	}

	bind, err := ParseBind(tokens[0])
	if err != nil {
		return nil, fmt.Errorf("invalid forwarding config: %s", str)
	}

	newRule := func(host string, port string) (*Rule, error) {
		dPort, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("invalid forwarding config [%s]: %v", str, err)
		}
		return &Rule{str, bind.Addr, bind.Port, host, int(dPort)}, nil
	}

	dest := tokens[1]
	tokens = strings.Split(dest, "/")
	if len(tokens) == 2 && portOnlyRegexp.MatchString(tokens[1]) {
		return newRule(tokens[0], tokens[1])
	}

	match := ipv6AndPortRegexp.FindStringSubmatch(dest)
	if len(match) == 3 {
		return newRule(match[1], match[2])
	}

	tokens = strings.Split(dest, ":")
	if len(tokens) == 2 && portOnlyRegexp.MatchString(tokens[1]) {
		return newRule(tokens[0], tokens[1])
	}

	if unixSocketRegexp.MatchString(dest) {
		return &Rule{str, bind.Addr, bind.Port, dest, -1}, nil
	}

	return nil, fmt.Errorf("invalid forwarding config: %s", str)
}

// ParseArg parses the single argument to -L or -R.
func ParseArg(str string) (*Rule, error) {
	str = strings.TrimSpace(str)

	newRule := func(bindAddr *string, bindPort *string, destHost string, destPort *string) (*Rule, error) {
		bPort, dPort := -1, -1
		if bindPort != nil {
			v, err := strconv.ParseUint(*bindPort, 10, 16)
			if err != nil {
				return nil, fmt.Errorf("invalid forwarding specification [%s]: %v", str, err)
			}
			bPort = int(v)
		}
		if destPort != nil {
			v, err := strconv.ParseUint(*destPort, 10, 16)
			if err != nil {
				return nil, fmt.Errorf("invalid forwarding specification [%s]: %v", str, err)
			}
			dPort = int(v)
		}
		return &Rule{str, bindAddr, int(bPort), destHost, int(dPort)}, nil
	}

	tokens := strings.Split(str, "/")
	if len(tokens) == 3 && portOnlyRegexp.MatchString(tokens[0]) && portOnlyRegexp.MatchString(tokens[2]) {
		return newRule(nil, &tokens[0], tokens[1], &tokens[2])
	}
	if len(tokens) == 4 && portOnlyRegexp.MatchString(tokens[1]) && portOnlyRegexp.MatchString(tokens[3]) {
		return newRule(&tokens[0], &tokens[1], tokens[2], &tokens[3])
	}

	match := doubleIPv6Regexp.FindStringSubmatch(str)
	if len(match) == 5 {
		return newRule(&match[1], &match[2], match[3], &match[4])
	}
	match = firstIPv6Regexp.FindStringSubmatch(str)
	if len(match) == 5 {
		return newRule(&match[1], &match[2], match[3], &match[4])
	}
	match = secondIPv6Regexp.FindStringSubmatch(str)
	if len(match) == 5 {
		return newRule(&match[1], &match[2], match[3], &match[4])
	}
	match = middleIPv6Regexp.FindStringSubmatch(str)
	if len(match) == 4 {
		return newRule(nil, &match[1], match[2], &match[3])
	}

	tokens = strings.Split(str, ":")
	if len(tokens) == 3 && portOnlyRegexp.MatchString(tokens[0]) && portOnlyRegexp.MatchString(tokens[2]) {
		return newRule(nil, &tokens[0], tokens[1], &tokens[2])
	}
	if len(tokens) == 4 && portOnlyRegexp.MatchString(tokens[1]) && portOnlyRegexp.MatchString(tokens[3]) {
		return newRule(&tokens[0], &tokens[1], tokens[2], &tokens[3])
	}

	if len(tokens) == 2 && portOnlyRegexp.MatchString(tokens[0]) && unixSocketRegexp.MatchString(tokens[1]) {
		return newRule(nil, &tokens[0], tokens[1], nil)
	}
	if len(tokens) == 3 && portOnlyRegexp.MatchString(tokens[1]) && unixSocketRegexp.MatchString(tokens[2]) {
		return newRule(&tokens[0], &tokens[1], tokens[2], nil)
	}
	if len(tokens) == 3 && portOnlyRegexp.MatchString(tokens[2]) && unixSocketRegexp.MatchString(tokens[0]) {
		return newRule(&tokens[0], nil, tokens[1], &tokens[2])
	}
	if len(tokens) == 2 && unixSocketRegexp.MatchString(tokens[0]) && unixSocketRegexp.MatchString(tokens[1]) {
		return newRule(&tokens[0], nil, tokens[1], nil)
	}

	return nil, fmt.Errorf("invalid forwarding specification: %s", str)
}
