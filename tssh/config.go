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
	home, configPath string
	loadConfig       sync.Once
	config           *configIndex
	original         []byte
	loadErr          error
	loadHosts        sync.Once
	allHosts         []*sshHost
}

var userConfig *tsshConfig

func initUserConfig(configFile string) (err error) {
	userConfig, err = newUserConfig(configFile)
	userHomeDir = userConfig.home
	return err
}

func newUserConfig(configFile string) (*tsshConfig, error) {
	c, err := configLocation(configFile)
	if err != nil {
		return c, err
	}
	c.doLoadConfig()
	return c, c.loadErr
}

func configLocation(configFile string) (*tsshConfig, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		home, err = homedir.Dir()
	}
	if home == "" {
		warning("Failed to obtain the home directory. Using the current directory as the home directory.")
	}
	c := &tsshConfig{
		home:       home,
		configPath: filepath.Join(home, ".tssh", "config.yaml"),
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

func (c *tsshConfig) doLoadConfig() {
	c.loadConfig.Do(func() {
		if c.config != nil {
			return
		}
		if c.configPath != "" {
			data, err := os.ReadFile(c.configPath)
			if err != nil && !os.IsNotExist(err) {
				c.loadErr = err
				return
			}
			c.original = data
		}
		index, err := parseConfig(c.original)
		if err != nil {
			c.loadErr = fmt.Errorf("%s: %w", c.configPath, err)
			return
		}
		c.config = index
	})
}

func (c *tsshConfig) values(alias string) configValues {
	c.doLoadConfig()
	if c.config == nil {
		return nil
	}
	if v, ok := c.config.byName[alias]; ok {
		return v
	}
	return c.config.defaults
}

var configDefaults = map[string]string{
	"port": "22", "addressfamily": "any", "canonicalizemaxdots": "1", "canonicalizefallbacklocal": "yes", "canonicalizehostname": "no",
	"preferredauthentications": "gssapi-with-mic,hostbased,publickey,keyboard-interactive,password",
	"passwordauthentication":   "yes", "pubkeyauthentication": "yes", "kbdinteractiveauthentication": "yes",
	"identitiesonly": "no", "forwardagent": "no", "forwardx11": "no", "forwardx11timeout": "1200",
	"requesttty": "auto", "stricthostkeychecking": "ask", "serveraliveinterval": "0", "serveralivecountmax": "3",
	"clearallforwardings": "no", "exitonforwardfailure": "no", "gatewayports": "no", "streamlocalbindmask": "0177",
	"streamlocalbindunlink": "no", "controlmaster": "no", "controlpersist": "no", "permitlocalcommand": "no",
	"compression": "no", "escapechar": "~", "gssapiauthentication": "no", "batchmode": "no", "tcpkeepalive": "yes",
	"userknownhostsfile":   "~/.ssh/known_hosts ~/.ssh/known_hosts2",
	"globalknownhostsfile": "/etc/ssh/ssh_known_hosts /etc/ssh/ssh_known_hosts2",
}

func (c *tsshConfig) getConfig(alias, key string) string {
	v := c.values(alias)
	lower := strings.ToLower(key)
	if _, ok := v[lower]; ok {
		return v.first(lower)
	}
	return configDefaults[lower]
}

func (c *tsshConfig) getAllConfig(alias, key string) []string {
	lower := strings.ToLower(key)
	if v, ok := c.values(alias)[lower]; ok {
		return slices.Clone(v.values)
	}
	if value := configDefaults[lower]; value != "" {
		return []string{value}
	}
	return nil
}

func (c *tsshConfig) getConfigSplits(alias, key string) []string {
	if v, ok := c.values(alias)[strings.ToLower(key)]; ok {
		values := slices.Clone(v.values)
		if runtime.GOOS == "windows" && (strings.EqualFold(key, "UserKnownHostsFile") || strings.EqualFold(key, "GlobalKnownHostsFile")) {
			for i, value := range values {
				values[i] = filepath.ToSlash(value)
			}
		}
		return values
	}
	return strings.Fields(configDefaults[strings.ToLower(key)])
}

func getConfig(alias, key string) string { return userConfig.getConfig(alias, key) }

func getAllConfig(alias, key string) []string { return userConfig.getAllConfig(alias, key) }

func getAllHosts() []*sshHost {
	c := userConfig
	c.loadHosts.Do(func() {
		c.doLoadConfig()
		if c.config == nil {
			return
		}
		for _, h := range c.config.hosts {
			v := c.config.byName[h.Name]
			if v.first("HideHost") == "yes" {
				continue
			}
			c.allHosts = append(c.allHosts, &sshHost{
				Alias: h.Name, Host: v.first("HostName"), Port: c.getConfig(h.Name, "Port"),
				User: v.first("User"), IdentityFile: v.first("IdentityFile"),
				ProxyCommand: v.first("ProxyCommand"), ProxyJump: v.first("ProxyJump"),
				RemoteCommand: v.first("RemoteCommand"), GroupLabels: strings.Join(v["grouplabels"].values, " "),
			})
		}
	})
	return c.allHosts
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
	values := args.settings().getConfigSplits(args.Destination, option)
	if len(values) > 0 {
		all = append(all, values...)
	}
	return all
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
	if value := param.args.settings().getConfig(alias, "enc"+key); value != "" {
		secret, err := decodeSecret(value)
		if err == nil && secret != "" {
			return secret
		}
		warning("decode encrypted configuration [enc%s] for [%s] failed", key, alias)
	}
	if command := param.args.settings().getConfig(alias, key+"Command"); command != "" {
		if secret := execSecretCommand(param, command); secret != "" {
			return secret
		}
	}
	return param.args.settings().getConfig(alias, key)
}
