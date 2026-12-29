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
	"net"
	"os/user"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var kDefaultConnectTimeout = 10 * time.Second

type proxyJump struct {
	client SshClient
	name   string
}

type sshParam struct {
	args          *sshArgs
	host          string
	port          string
	user          string
	addr          string
	proxies       []string
	command       string
	control       bool
	proxy         *proxyJump
	ipv4          bool
	ipv6          bool
	loginComplete atomic.Bool
	lastRead      atomic.Int64
	jumpPath      []string
	questions     *loginQuestions
}

func (p *sshParam) setNetworkAddressFamily(conn net.Conn) {
	remoteAddr := conn.RemoteAddr()
	tcpAddr, ok := remoteAddr.(*net.TCPAddr)
	if !ok {
		return
	}
	if tcpAddr.IP.To4() != nil {
		p.ipv4 = true
	} else if tcpAddr.IP.To16() != nil {
		p.ipv6 = true
	}
}

func joinHostPort(host, port string) string {
	if !strings.HasPrefix(host, "[") && strings.ContainsRune(host, ':') {
		return fmt.Sprintf("[%s]:%s", host, port)
	}
	return fmt.Sprintf("%s:%s", host, port)
}

func parseDestination(dest string) (user, host, port string) {
	// user
	// idx := strings.Index(dest, "@")
	idx := strings.LastIndexByte(dest, '@')
	if idx >= 0 {
		user = strings.TrimSpace(dest[:idx])
		dest = dest[idx+1:]
	}

	// port
	idx = strings.Index(dest, "]:")
	if idx > 0 && dest[0] == '[' { // ipv6 port
		port = strings.TrimSpace(dest[idx+2:])
		dest = dest[1:idx]
	} else {
		tokens := strings.Split(dest, ":")
		if len(tokens) == 2 { // ipv4 port
			port = strings.TrimSpace(tokens[1])
			dest = tokens[0]
		}
	}

	host = strings.TrimSpace(dest)
	return
}

func canonicalizeHost(args *sshArgs, host string) (string, error) {
	maxDots := 1
	if canonicalizeMaxDots := args.settings().getConfig(host, "CanonicalizeMaxDots"); canonicalizeMaxDots != "" {
		if val, err := strconv.ParseUint(canonicalizeMaxDots, 10, 16); err != nil {
			args.warning("CanonicalizeMaxDots [%s] invalid: %v", canonicalizeMaxDots, err)
		} else {
			maxDots = int(val)
		}
	}
	if dotCount := strings.Count(host, "."); dotCount >= maxDots {
		return host, nil
	}

	domains := args.settings().getConfigSplits(host, "CanonicalDomains")
	if len(domains) == 0 {
		return host, nil
	}

	timeout := getConnectTimeout(args)
	for _, domain := range domains {
		candidate := fmt.Sprintf("%s.%s", host, domain)
		if _, err := lookupHostWithTimeout(candidate, timeout); err == nil {
			return candidate, nil
		}
	}

	if strings.ToLower(args.settings().getConfig(host, "CanonicalizeFallbackLocal")) == "no" {
		return "", fmt.Errorf("could not resolve canonical hostname for [%s]", host)
	}

	return host, nil
}

func localLoginName() (string, error) {
	current, err := user.Current()
	if err != nil {
		return "", fmt.Errorf("get current user failed: %v", err)
	}
	return current.Username[strings.LastIndexByte(current.Username, '\\')+1:], nil
}

func getSshParam(args *sshArgs, proxy bool) (*sshParam, error) {
	param := &sshParam{args: args}

	// login dest
	destUser, destHost, destPort := parseDestination(args.Destination)
	if args.selectedAlias {
		destUser, destHost, destPort = "", args.Destination, ""
	}
	if destHost == "" {
		return nil, fmt.Errorf("invalid destination (empty host): %s", args.Destination)
	}

	args.originalDest = args.Destination
	args.Destination = destHost

	// login host
	param.host = destHost
	if hostName := getOptionConfig(args, "HostName"); hostName != "" {
		expandedHostName, err := expandTokens(hostName, param, "%h")
		if err != nil {
			return nil, fmt.Errorf("expand HostName [%s] failed: %v", hostName, err)
		}
		param.host = expandedHostName
	} else if canonicalize := strings.ToLower(args.settings().getConfig(destHost, "CanonicalizeHostname")); canonicalize != "" {
		if canonicalize == "always" || (!proxy && canonicalize == "yes") {
			host, err := canonicalizeHost(args, destHost)
			if err != nil {
				return nil, err
			}
			param.host, destHost = host, host
		}
	}

	// login user
	if args.LoginName != "" {
		param.user = args.LoginName
	} else if optionUser := args.Option.get("User"); optionUser != "" {
		param.user = optionUser
	} else if destUser != "" {
		param.user = destUser
	} else {
		userName := args.settings().getConfig(destHost, "User")
		if userName != "" {
			param.user = userName
		} else {
			name, err := localLoginName()
			if err != nil {
				return nil, err
			}
			param.user = name
		}
	}

	// login port
	if args.Port > 0 {
		param.port = strconv.Itoa(args.Port)
	} else if optionPort := args.Option.get("Port"); optionPort != "" {
		param.port = optionPort
	} else if destPort != "" {
		param.port = destPort
	} else {
		port := args.settings().getConfig(destHost, "Port")
		if port != "" {
			param.port = port
		} else {
			param.port = "22"
		}
	}

	// dns srv
	if dnsSrvName := getOptionConfig(args, "DnsSrvName"); dnsSrvName != "" {
		host, port, err := lookupDnsSrv(dnsSrvName)
		if err != nil {
			args.warning("lookup dns srv [%s] failed: %v", dnsSrvName, err)
		} else {
			args.debug("dns srv [%s] resolves to [%s:%s]", dnsSrvName, host, port)
			param.host = host
			param.port = port
		}
	}

	// login addr
	param.addr = joinHostPort(param.host, param.port)

	// login proxy
	getProxyParam(param)

	// expand proxy
	if param.command != "" {
		expandedCommand, err := expandTokens(param.command, param, "%hnpr")
		if err != nil {
			return nil, fmt.Errorf("expand ProxyCommand [%s] failed: %v", param.command, err)
		}
		param.command = expandedCommand
	}
	for i := 0; i < len(param.proxies); i++ {
		proxy := strings.TrimSpace(param.proxies[i])
		expandedProxy, err := expandTokens(proxy, param, "%hnpr")
		if err != nil {
			return nil, fmt.Errorf("expand ProxyJump [%s] failed: %v", proxy, err)
		}
		param.proxies[i] = expandedProxy
	}

	return param, nil
}

func getProxyParam(param *sshParam) {
	args := param.args
	proxyJump := args.ProxyJump // -J
	if proxyJump == "" {
		proxyJump = args.Option.get("ProxyJump")
	}
	if strings.ToLower(proxyJump) == "none" {
		return
	}
	if proxyJump != "" {
		param.proxies = strings.Split(proxyJump, ",")
		return
	}

	proxyCommand := args.Option.get("ProxyCommand")
	if strings.ToLower(proxyCommand) == "none" {
		return
	}
	if proxyCommand != "" {
		param.command = proxyCommand
		return
	}

	proxyJump = args.settings().getConfig(args.Destination, "ProxyJump")
	if strings.EqualFold(proxyJump, "none") {
		return
	}
	if proxyJump != "" {
		param.proxies = strings.Split(proxyJump, ",")
		return
	}

	proxyCommand = args.settings().getConfig(args.Destination, "ProxyCommand")
	if strings.EqualFold(proxyCommand, "none") {
		return
	}
	if proxyCommand != "" {
		param.command = proxyCommand
		return
	}
}

func getNetworkAddressFamily(args *sshArgs) string {
	if args.IPv4Only {
		if args.IPv6Only {
			return "tcp"
		}
		return "tcp4"
	}
	if args.IPv6Only {
		return "tcp6"
	}
	switch strings.ToLower(getOptionConfig(args, "AddressFamily")) {
	case "inet":
		return "tcp4"
	case "inet6":
		return "tcp6"
	default:
		return "tcp"
	}
}

func getConnectTimeout(args *sshArgs) time.Duration {
	connectTimeout := getOptionConfig(args, "ConnectTimeout")
	if connectTimeout == "" {
		return kDefaultConnectTimeout
	}
	value, err := strconv.ParseUint(connectTimeout, 10, 32)
	if err != nil {
		if strings.ToLower(connectTimeout) != "none" {
			args.warning("ConnectTimeout [%s] invalid: %v", connectTimeout, err)
		}
		return kDefaultConnectTimeout
	}
	if value <= 0 { // set a long time to avoid issue with 0
		return 1000 * time.Hour
	}
	return time.Duration(value) * time.Second
}
