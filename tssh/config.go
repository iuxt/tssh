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
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/google/shlex"
	"github.com/mitchellh/go-homedir"
	"github.com/trzsz/ssh_config"
)

var userHomeDir string

func (c *tsshConfig) resolveHomeDir(path string) string {
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~\\") {
		return filepath.Join(c.home, path[2:])
	}
	return path
}

type sshHost struct {
	Alias         string
	Host          string
	Port          string
	User          string
	IdentityFile  string
	ProxyCommand  string
	ProxyJump     string
	RemoteCommand string
	GroupLabels   string
}

type tsshConfig struct {
	home             string
	configPath       string
	exConfigPath     string
	loadConfig       sync.Once
	loadExConfig     sync.Once
	loadHosts        sync.Once
	config           *ssh_config.Config
	exConfig         *ssh_config.Config
	allHosts         []*sshHost
	wildcardPatterns []*ssh_config.Pattern
}

var userConfig *tsshConfig

func initUserConfig(configFile string) (err error) {
	userConfig, err = newUserConfig(configFile)
	userHomeDir = userConfig.home
	return err
}

func newUserConfig(configFile string) (*tsshConfig, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		home, err = homedir.Dir()
	}
	if home == "" {
		warning("Failed to obtain the home directory. Using the current directory as the home directory.")
	}
	c := &tsshConfig{
		home:         home,
		configPath:   filepath.Join(home, ".tssh", "config"),
		exConfigPath: filepath.Join(home, ".tssh", "password"),
	}
	if configFile != "" {
		c.configPath = c.resolveHomeDir(configFile)
	}
	return c, err
}

func (args *sshArgs) settings() *tsshConfig {
	if args.library != nil {
		return args.library.config
	}
	return userConfig
}

func loadConfig(path string) *ssh_config.Config {
	file, err := os.Open(path)
	if err != nil {
		warning("open config [%s] failed: %v", path, err)
		return nil
	}
	defer func() { _ = file.Close() }()
	debug("open config [%s] success", path)

	config, err := ssh_config.Decode(file)
	if err != nil {
		warning("decode config [%s] failed: %v", path, err)
		return nil
	}
	debug("decode config [%s] success", path)
	return config
}

func (c *tsshConfig) doLoadConfig() {
	c.loadConfig.Do(func() {
		if c.configPath == "" {
			debug("no ssh configuration file path")
			return
		}
		c.config = loadConfig(c.configPath)
	})
}

func (c *tsshConfig) doLoadExConfig() {
	c.loadExConfig.Do(func() {
		if c.exConfigPath == "" {
			debug("no extended configuration file path")
			return
		}
		if !isFileExist(c.exConfigPath) {
			debug("extended config [%s] does not exist", c.exConfigPath)
			return
		}
		c.exConfig = loadConfig(c.exConfigPath)
	})
}

func (c *tsshConfig) getConfig(alias, key string) string {
	c.doLoadConfig()

	if c.config != nil {
		value, err := c.config.Get(alias, key)
		if err != nil {
			warning("get user config [%s] for [%s] failed: %v", key, alias, err)
		} else if value != "" {
			return value
		}
	}

	// These options have runtime defaults. Never mutate the parser's
	// process-wide defaults during concurrent logins.
	switch strings.ToLower(key) {
	case "loglevel", "ciphers", "xauthlocation", "forwardx11trusted":
		return ""
	}
	return ssh_config.Default(key)
}

func (c *tsshConfig) getConfigSplits(alias, key string) []string {
	c.doLoadConfig()

	if c.config != nil {
		values, err := c.config.GetSplits(alias, key)
		if err != nil {
			warning("get user config splits [%s] for [%s] failed: %v", key, alias, err)
		} else if len(values) > 0 {
			return values
		}
	}

	if value := ssh_config.Default(key); value != "" {
		values, err := shlex.Split(value)
		if err != nil {
			warning("split default [%s] value [%s] failed: %v", key, value, err)
		} else if len(values) > 0 {
			return values
		}
	}

	return nil
}

func (c *tsshConfig) getAllConfig(alias, key string) []string {
	c.doLoadConfig()

	var values []string
	if c.config != nil {
		vals, err := c.config.GetAll(alias, key)
		if err != nil {
			warning("get all user config [%s] for [%s] failed: %v", key, alias, err)
		} else if len(vals) > 0 {
			values = append(values, vals...)
		}
	}
	if len(values) > 0 {
		return values
	}

	if value := ssh_config.Default(key); value != "" {
		values = append(values, value)
	}
	return values
}

func (c *tsshConfig) getAllConfigSplits(alias, key string) []string {
	c.doLoadConfig()

	var values []string
	if c.config != nil {
		vals, err := c.config.GetAllSplits(alias, key)
		if err != nil {
			warning("get all user config splits [%s] for [%s] failed: %v", key, alias, err)
		} else if len(vals) > 0 {
			values = append(values, vals...)
		}
	}
	if len(values) > 0 {
		return values
	}

	if value := ssh_config.Default(key); value != "" {
		vals, err := shlex.Split(value)
		if err != nil {
			warning("split default [%s] value [%s] failed: %v", key, value, err)
		} else if len(vals) > 0 {
			values = append(values, vals...)
		}
	}
	return values
}

func (c *tsshConfig) getExConfig(alias, key string) string {
	c.doLoadExConfig()

	if c.exConfig != nil {
		value, err := c.exConfig.Get(alias, key)
		if err != nil {
			warning("get extended config [%s] for [%s] failed: %v", key, alias, err)
		} else if value != "" {
			debug("get extended config [%s] for [%s] success", key, alias)
			return value
		}
	}

	if value := c.getConfig(alias, key); value != "" {
		debug("get extended config [%s] for [%s] success", key, alias)
		return value
	}

	debug("no extended config [%s] for [%s]", key, alias)
	return ""
}

func (c *tsshConfig) getAllExConfig(alias, key string) []string {
	c.doLoadExConfig()

	var values []string
	if c.exConfig != nil {
		vals, err := c.exConfig.GetAll(alias, key)
		if err != nil {
			warning("get all extended config [%s] for [%s] failed: %v", key, alias, err)
		} else if len(vals) > 0 {
			values = append(values, vals...)
		}
	}
	if vals := c.getAllConfig(alias, key); len(vals) > 0 {
		values = append(values, vals...)
	}

	return values
}

func getConfig(alias, key string) string      { return userConfig.getConfig(alias, key) }
func getAllConfig(alias, key string) []string { return userConfig.getAllConfig(alias, key) }
func getExConfig(alias, key string) string    { return userConfig.getExConfig(alias, key) }

func getAllHosts() []*sshHost {
	userConfig.loadHosts.Do(func() {
		userConfig.doLoadConfig()
		if userConfig.config != nil {
			userConfig.collectHosts(userConfig.config.Hosts, nil, make(map[string]bool))
		}
		userConfig.applyHostOrder()
		addAfterLoginFunc(func() { userConfig.allHosts = nil; userConfig.wildcardPatterns = nil })
	})

	return userConfig.allHosts
}

// Only explicit, active Host patterns define selectable aliases. Match
// blocks still contribute options and can contain scoped Includes.
func (c *tsshConfig) collectHosts(hosts []*ssh_config.Host, parents []*ssh_config.Host, seen map[string]bool) {
	for _, host := range hosts {
		scopes := append(parents, host)
		for _, pattern := range host.Patterns {
			if host.IsMatch() || pattern.Not() {
				continue
			}
			alias := pattern.String()
			if strings.ContainsAny(alias, "*?") {
				if alias != "*" {
					c.wildcardPatterns = append(c.wildcardPatterns, pattern)
				}
				continue
			}
			if seen[alias] || slices.ContainsFunc(scopes, func(scope *ssh_config.Host) bool { return !scope.Matches(alias) }) {
				continue
			}
			seen[alias] = true
			if strings.EqualFold(c.getConfig(alias, "HideHost"), "yes") {
				continue
			}
			c.allHosts = append(c.allHosts, &sshHost{
				Alias:         alias,
				Host:          c.getConfig(alias, "HostName"),
				Port:          c.getConfig(alias, "Port"),
				User:          c.getConfig(alias, "User"),
				IdentityFile:  c.getConfig(alias, "IdentityFile"),
				ProxyCommand:  c.getConfig(alias, "ProxyCommand"),
				ProxyJump:     c.getConfig(alias, "ProxyJump"),
				RemoteCommand: c.getConfig(alias, "RemoteCommand"),
				GroupLabels:   c.getGroupLabels(alias),
			})
		}
		for _, node := range host.Nodes {
			if inc, ok := node.(*ssh_config.Include); ok {
				for _, path := range inc.GetPaths() {
					if cfg := inc.GetFiles()[path]; cfg != nil {
						c.collectHosts(cfg.Hosts, scopes, seen)
					}
				}
			}
		}
	}
}

func (c *tsshConfig) getGroupLabels(alias string) string {
	var groupLabels []string
	addGroupLabel := func(groupLabel string) {
		if slices.Contains(groupLabels, groupLabel) {
			return
		}
		groupLabels = append(groupLabels, groupLabel)
	}
	for _, groupLabel := range c.getAllExConfig(alias, "GroupLabels") {
		for label := range strings.FieldsSeq(groupLabel) {
			addGroupLabel(label)
		}
	}
	return strings.Join(groupLabels, " ")
}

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
	values := args.settings().getAllConfigSplits(args.Destination, option)
	if len(values) > 0 {
		all = append(all, values...)
	}
	return all
}

func getExOptionConfig(args *sshArgs, option string) string {
	if value := args.Option.get(option); value != "" {
		return value
	}
	return args.settings().getExConfig(args.Destination, option)
}

func getAllExOptionConfig(args *sshArgs, option string) []string {
	return append(args.Option.getAll(option), args.settings().getAllExConfig(args.Destination, option)...)
}

var secretEncodeKey = []byte("THE_UNSAFE_KEY_FOR_ENCODING_ONLY")

func encodeSecret(secret []byte) (string, error) {
	aesCipher, err := aes.NewCipher(secretEncodeKey)
	if err != nil {
		return "", err
	}
	aesGCM, err := cipher.NewGCM(aesCipher)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aesGCM.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", aesGCM.Seal(nonce, nonce, secret, nil)), nil
}

func decodeSecret(secret string) (string, error) {
	cipherSecret, err := hex.DecodeString(secret)
	if err != nil {
		return "", err
	}
	aesCipher, err := aes.NewCipher(secretEncodeKey)
	if err != nil {
		return "", err
	}
	aesGCM, err := cipher.NewGCM(aesCipher)
	if err != nil {
		return "", err
	}
	nonceSize := aesGCM.NonceSize()
	if len(cipherSecret) < nonceSize {
		return "", fmt.Errorf("too short")
	}
	plainSecret, err := aesGCM.Open(nil, cipherSecret[:nonceSize], cipherSecret[nonceSize:], nil)
	if err != nil {
		return "", err
	}
	return string(plainSecret), nil
}

// Do not include authentication command arguments, output or errors in logs.
// Even a start error can contain the full executable name.
func runSecretCommand(argv []string) string {
	var out strings.Builder
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout = &out
	if startLoginCommand(cmd) != nil || cmd.Wait() != nil {
		warning("authentication command failed")
		return ""
	}
	return strings.TrimSpace(out.String())
}

func execSecretCommand(param *sshParam, command string) string {
	expanded, err := expandTokens(command, param, "%hnpr")
	if err != nil {
		warning("expand secret command failed")
		return ""
	}
	argv, err := splitCommandLine(expanded)
	if err != nil || len(argv) == 0 {
		warning("split secret command failed")
		return ""
	}
	return runSecretCommand(argv)
}

func getSecretConfig(param *sshParam, key string) string {
	alias := param.args.Destination
	if value := param.args.settings().getExConfig(alias, "enc"+key); value != "" {
		secret, err := decodeSecret(value)
		if err == nil && secret != "" {
			return secret
		}
		warning("decode encrypted configuration [enc%s] for [%s] failed", key, alias)
	}
	if command := param.args.settings().getExConfig(alias, key+"Command"); command != "" {
		if secret := execSecretCommand(param, command); secret != "" {
			return secret
		}
	}
	return param.args.settings().getExConfig(alias, key)
}
