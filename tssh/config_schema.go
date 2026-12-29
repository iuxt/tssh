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
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

type yamlConfig struct {
	Version  int                    `yaml:"version"`
	Defaults yamlOptions            `yaml:"defaults"`
	Profiles map[string]yamlOptions `yaml:"profiles"`
	Hosts    []yamlHost             `yaml:"hosts"`
}

type yamlHost struct {
	Name        string      `yaml:"name"`
	Profile     string      `yaml:"profile"`
	HostName    *string     `yaml:"host"`
	GroupLabels []string    `yaml:"tags"`
	HideHost    *bool       `yaml:"hidden"`
	Options     yamlOptions `yaml:",inline"`
}

type yamlCredentials struct {
	Password          *string      `yaml:"password"`
	EncPassword       *string      `yaml:"enc_password"`
	PasswordCommand   *string      `yaml:"password_command"`
	Passphrase        *string      `yaml:"passphrase"`
	EncPassphrase     *string      `yaml:"enc_passphrase"`
	PassphraseCommand *string      `yaml:"passphrase_command"`
	Answers           []yamlAnswer `yaml:"answers"`
}

type yamlAnswer struct {
	Question string `yaml:"question"`
	Answer   string `yaml:"answer"`
	Command  string `yaml:"command"`
	TOTP     string `yaml:"totp"`
	OTP      string `yaml:"otp"`
}

type yamlForward struct {
	Type   string `yaml:"type"`
	Listen string `yaml:"listen"`
	Target string `yaml:"target,omitempty"`
}

type yamlExpect struct {
	Pattern string   `yaml:"pattern"`
	Send    string   `yaml:"send"`
	TOTP    string   `yaml:"totp"`
	OTP     string   `yaml:"otp"`
	Cases   []string `yaml:"cases"`
}

// Pointers distinguish explicit false, zero and empty values from inheritance.
// Field names also identify the corresponding command-line option.
type yamlOptions struct {
	Credentials                  yamlCredentials `yaml:",inline"`
	Forwards                     []yamlForward   `yaml:"forwards"`
	Expect                       []yamlExpect    `yaml:"expect"`
	CtrlExpect                   []yamlExpect    `yaml:"ctrl_expect"`
	Transfer                     yamlTransfer    `yaml:"transfer"`
	Session                      yamlSession     `yaml:"session"`
	User                         *string         `yaml:"user"`
	AddressFamily                *string         `yaml:"address_family"`
	ProxyJump                    *string         `yaml:"proxy_jump"`
	ProxyCommand                 *string         `yaml:"proxy_command"`
	RemoteCommand                *string         `yaml:"remote_command"`
	LocalCommand                 *string         `yaml:"local_command"`
	ControlMaster                *string         `yaml:"control_master"`
	ControlPath                  *string         `yaml:"control_path"`
	ControlPersist               *string         `yaml:"control_persist"`
	StrictHostKeyChecking        *string         `yaml:"strict_host_key_checking"`
	RequestTTY                   *string         `yaml:"request_tty"`
	PreferredAuthentications     *string         `yaml:"preferred_authentications"`
	HostKeyAlias                 *string         `yaml:"host_key_alias"`
	IdentityAgent                *string         `yaml:"identity_agent"`
	Ciphers                      *string         `yaml:"ciphers"`
	HostKeyAlgorithms            *string         `yaml:"host_key_algorithms"`
	PubkeyAcceptedAlgorithms     *string         `yaml:"pubkey_accepted_algorithms"`
	MACs                         *string         `yaml:"macs"`
	KexAlgorithms                *string         `yaml:"kex_algorithms"`
	LogLevel                     *string         `yaml:"log_level"`
	EscapeChar                   *string         `yaml:"escape_char"`
	StreamLocalBindMask          *string         `yaml:"stream_local_bind_mask"`
	ForwardX11Timeout            *string         `yaml:"forward_x11_timeout"`
	XAuthLocation                *string         `yaml:"x_auth_location"`
	CanonicalizeHostname         *string         `yaml:"canonicalize_hostname"`
	DnsSrvName                   *string         `yaml:"dns_srv_name"`
	WaypipeClientPath            *string         `yaml:"waypipe_client_path"`
	WaypipeServerPath            *string         `yaml:"waypipe_server_path"`
	WaypipeClientOption          *string         `yaml:"waypipe_client_option"`
	WaypipeServerOption          *string         `yaml:"waypipe_server_option"`
	ExpectPassSleep              *string         `yaml:"expect_pass_sleep"`
	CtrlExpectPassSleep          *string         `yaml:"ctrl_expect_pass_sleep"`
	Port                         *uint16         `yaml:"port"`
	ConnectTimeout               *uint32         `yaml:"connect_timeout"`
	ServerAliveInterval          *uint32         `yaml:"server_alive_interval"`
	ServerAliveCountMax          *uint32         `yaml:"server_alive_count_max"`
	CanonicalizeMaxDots          *uint32         `yaml:"canonicalize_max_dots"`
	ExpectTimeout                *uint32         `yaml:"expect_timeout"`
	CtrlExpectTimeout            *uint32         `yaml:"ctrl_expect_timeout"`
	ExpectSleepMS                *uint32         `yaml:"expect_sleep_ms"`
	CtrlExpectSleepMS            *uint32         `yaml:"ctrl_expect_sleep_ms"`
	ConsoleEscapeTime            *uint32         `yaml:"console_escape_time"`
	IdentitiesOnly               *bool           `yaml:"identities_only"`
	PasswordAuthentication       *bool           `yaml:"password_authentication"`
	PubkeyAuthentication         *bool           `yaml:"pubkey_authentication"`
	KbdInteractiveAuthentication *bool           `yaml:"kbd_interactive_authentication"`
	GSSAPIAuthentication         *bool           `yaml:"gssapi_authentication"`
	ForwardAgent                 *bool           `yaml:"forward_agent"`
	ForwardX11                   *bool           `yaml:"forward_x11"`
	ForwardX11Trusted            *bool           `yaml:"forward_x11_trusted"`
	GatewayPorts                 *bool           `yaml:"gateway_ports"`
	ClearAllForwardings          *bool           `yaml:"clear_all_forwardings"`
	ExitOnForwardFailure         *bool           `yaml:"exit_on_forward_failure"`
	StreamLocalBindUnlink        *bool           `yaml:"stream_local_bind_unlink"`
	Compression                  *bool           `yaml:"compression"`
	PermitLocalCommand           *bool           `yaml:"permit_local_command"`
	CanonicalizeFallbackLocal    *bool           `yaml:"canonicalize_fallback_local"`
	EnableWaypipe                *bool           `yaml:"waypipe"`
	BatchMode                    *bool           `yaml:"batch_mode"`
	TCPKeepAlive                 *bool           `yaml:"tcp_keep_alive"`
	IdentityFile                 []string        `yaml:"identity_files"`
	CertificateFile              []string        `yaml:"certificate_files"`
	UserKnownHostsFile           []string        `yaml:"user_known_hosts_files"`
	GlobalKnownHostsFile         []string        `yaml:"global_known_hosts_files"`
	CanonicalDomains             []string        `yaml:"canonical_domains"`
	SendEnv                      []string        `yaml:"send_env"`
	SetEnv                       []string        `yaml:"set_env"`
}

type yamlTransfer struct {
	EnableTrzsz           *bool   `yaml:"trzsz"`
	EnableZmodem          *bool   `yaml:"zmodem"`
	EnableDragFile        *bool   `yaml:"drag_file"`
	DragFileUploadCommand *string `yaml:"upload_command"`
	DefaultUploadPath     *string `yaml:"upload_path"`
	DefaultDownloadPath   *string `yaml:"download_path"`
	ProgressColorPair     *string `yaml:"progress_color_pair"`
}

type yamlSession struct {
	EnableOSC52               *bool   `yaml:"osc52"`
	EnableSessionLog          *bool   `yaml:"log"`
	EnableTerminalKeepAlive   *bool   `yaml:"terminal_keep_alive"`
	SetTerminalTitle          *bool   `yaml:"title"`
	TerminalKeepAliveInterval *uint32 `yaml:"terminal_keep_alive_interval"`
	TerminalKeepAliveChars    *string `yaml:"terminal_keep_alive_chars"`
}

// Compile the scalar/list bindings once. The editor uses the same YAML paths
// as the connection resolver, including fields nested in transfer and session.
type optionBinding struct {
	key, path string
	index     []int
	kind      reflect.Kind
}

func bindingsFor(t reflect.Type, prefix string, index []int) []optionBinding {
	var fields []optionBinding
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		idx := append(append([]int(nil), index...), i)
		path := prefix + strings.Split(f.Tag.Get("yaml"), ",")[0]
		switch f.Type.Kind() {
		case reflect.Struct:
			if path != prefix {
				path += "."
			}
			fields = append(fields, bindingsFor(f.Type, path, idx)...)
		case reflect.Pointer:
			fields = append(fields, optionBinding{f.Name, path, idx, f.Type.Elem().Kind()})
		case reflect.Slice:
			if f.Type.Elem().Kind() == reflect.String {
				fields = append(fields, optionBinding{f.Name, path, idx, reflect.Slice})
			}
		}
	}
	return fields
}

var hostBindings = bindingsFor(reflect.TypeOf(yamlHost{}), "", nil)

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
