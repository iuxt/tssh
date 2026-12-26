package tssh

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"reflect"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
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

type configValue struct {
	key, source string
	values      []string
}
type configValues map[string]configValue

func (v configValues) set(key, source string, values ...string) {
	v[strings.ToLower(key)] = configValue{key, source, values}
}

func (v configValues) first(key string) string {
	if vals := v[strings.ToLower(key)].values; len(vals) > 0 {
		return vals[0]
	}
	return ""
}

func (v configValues) apply(h yamlHost, source string) error {
	o := h.Options
	if o.ProxyJump != nil && o.ProxyCommand != nil {
		return fmt.Errorf("proxy_jump 和 proxy_command 不能同时设置")
	}
	if o.ProxyJump != nil {
		delete(v, "proxycommand")
	}
	if o.ProxyCommand != nil {
		delete(v, "proxyjump")
	}
	// A more specific credential replaces all fallback methods for that credential.
	c := o.Credentials
	if c.Password != nil || c.EncPassword != nil || c.PasswordCommand != nil {
		delete(v, "password")
		delete(v, "encpassword")
		delete(v, "passwordcommand")
	}
	if c.Passphrase != nil || c.EncPassphrase != nil || c.PassphraseCommand != nil {
		delete(v, "passphrase")
		delete(v, "encpassphrase")
		delete(v, "passphrasecommand")
	}
	rv := reflect.ValueOf(h)
	for _, binding := range hostBindings {
		field := rv.FieldByIndex(binding.index)
		if field.IsNil() {
			continue
		}
		if binding.kind == reflect.Slice {
			values := field.Interface().([]string)
			for _, item := range values {
				if strings.ContainsAny(item, "\r\n\x00") {
					return fmt.Errorf("%s 包含换行或空字符", binding.path)
				}
			}
			v.set(binding.key, source, values...)
			continue
		}
		var value string
		switch binding.kind {
		case reflect.Bool:
			value = "no"
			if field.Elem().Bool() {
				value = "yes"
			}
		case reflect.String:
			value = field.Elem().String()
			switch binding.key {
			case "ControlMaster", "ControlPersist", "RequestTTY", "StrictHostKeyChecking", "CanonicalizeHostname":
				if value == "true" {
					value = "yes"
				} else if value == "false" {
					value = "no"
				}
			}
		default:
			value = strconv.FormatUint(field.Elem().Uint(), 10)
		}
		if strings.ContainsAny(value, "\r\n\x00") {
			return fmt.Errorf("%s 包含换行或空字符", binding.path)
		}
		if err := validateHostField(binding.key, value); err != nil {
			return err
		}
		v.set(binding.key, source, value)
	}
	if o.Forwards != nil {
		for _, k := range []string{"localforward", "remoteforward", "dynamicforward"} {
			delete(v, k)
		}
		for _, f := range o.Forwards {
			key := map[string]string{"local": "LocalForward", "remote": "RemoteForward", "dynamic": "DynamicForward"}[f.Type]
			if key == "" || f.Listen == "" || (f.Type == "dynamic") != (f.Target == "") || strings.ContainsAny(f.Listen+f.Target, " \t\r\n\x00") {
				return fmt.Errorf("forwards 需要有效的 type、listen 和对应的 target")
			}
			value := f.Listen
			if f.Target != "" {
				value += " " + f.Target
			}
			if !strings.Contains(value, "%") {
				var err error
				if f.Type == "dynamic" {
					_, err = parseBindCfg(value)
				} else {
					_, err = parseForwardEndpoints(value, value)
				}
				if err != nil {
					return fmt.Errorf("forwards 中的 %s 规则地址或端口无效", f.Type)
				}
			}
			previous := v[strings.ToLower(key)].values
			v.set(key, source, append(previous, value)...)
		}
	}
	if c.Answers != nil {
		for k := range v {
			if isAnswerKey(k) {
				delete(v, k)
			}
		}
		for i, a := range c.Answers {
			suffix := strconv.Itoa(i + 1)
			answer, totp, otp := "QuestionAnswer"+suffix, "TotpSecret"+suffix, "OtpCommand"+suffix
			if a.Question != "" {
				answer = fmt.Sprintf("%x", a.Question)
				totp = "totp" + answer
				otp = "otp" + answer
			}
			for key, val := range map[string]string{answer: a.Answer, answer + "Command": a.Command, totp: a.TOTP, otp: a.OTP} {
				if val != "" {
					v.set(key, source, val)
				}
			}
		}
	}
	for prefix, steps := range map[string][]yamlExpect{"Expect": o.Expect, "CtrlExpect": o.CtrlExpect} {
		if steps == nil {
			continue
		}
		for key := range v {
			if strings.HasPrefix(key, strings.ToLower(prefix)) && key[len(key)-1] >= '0' && key[len(key)-1] <= '9' {
				delete(v, key)
			}
		}
		v.set(prefix+"Count", source, strconv.Itoa(len(steps)))
		for i, step := range steps {
			if step.Pattern == "" {
				return fmt.Errorf("%s[%d] 缺少 pattern", prefix, i)
			}
			if (step.Send != "" && (step.OTP != "" || step.TOTP != "")) || (step.OTP != "" && step.TOTP != "") {
				return fmt.Errorf("%s[%d] 只能指定一种发送方式", prefix, i)
			}

			suffix := strconv.Itoa(i + 1)
			v.set(prefix+"Pattern"+suffix, source, step.Pattern)
			for key, val := range map[string]string{"SendText": step.Send, "SendTotp": step.TOTP, "SendOtp": step.OTP} {
				if val != "" {
					v.set(prefix+key+suffix, source, val)
				}
			}
			if len(step.Cases) > 0 {
				v.set(prefix+"CaseSendText"+suffix, source, step.Cases...)
			}
		}
	}
	return nil
}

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

// Never echo scalar values from YAML decoder errors: they may be credentials.
func decodeYAML(data []byte, out *yamlConfig) error {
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

type configIndex struct {
	hosts    []yamlHost
	defaults configValues
	profiles map[string]configValues
	byName   map[string]configValues
	// Flattened keys lose list order and manual placeholders needed by the editor.
	profileAnswers map[string][]yamlAnswer
}

func parseConfig(data []byte) (*configIndex, error) {
	var doc yamlConfig
	if len(bytes.TrimSpace(data)) == 0 {
		doc.Version = 1
	} else if err := decodeYAML(data, &doc); err != nil {
		return nil, err
	}
	if doc.Version != 1 {
		return nil, fmt.Errorf("配置需要 version: 1")
	}
	idx := &configIndex{hosts: doc.Hosts, defaults: configValues{}, byName: make(map[string]configValues, len(doc.Hosts))}
	if err := idx.defaults.apply(yamlHost{Options: doc.Defaults}, "全局"); err != nil {
		return nil, fmt.Errorf("defaults: %w", err)
	}
	idx.profiles = map[string]configValues{"": idx.defaults}
	idx.profileAnswers = map[string][]yamlAnswer{"": doc.Defaults.Credentials.Answers}
	for name, opts := range doc.Profiles {
		if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\r\n\x00") {
			return nil, fmt.Errorf("模板名不能为空或包含换行符")
		}
		v := maps.Clone(idx.defaults)
		if err := v.apply(yamlHost{Options: opts}, "模板 "+name); err != nil {
			return nil, fmt.Errorf("profiles.%s: %w", name, err)
		}
		idx.profiles[name] = v
		if answers := opts.Credentials.Answers; answers != nil {
			idx.profileAnswers[name] = answers
		}
	}
	for i, h := range doc.Hosts {
		if err := validateHostAlias(h.Name); err != nil {
			return nil, fmt.Errorf("hosts[%d]: %w", i, err)
		}
		if _, ok := idx.byName[h.Name]; ok {
			return nil, fmt.Errorf("别名已存在：%s", h.Name)
		}
		base, ok := idx.profiles[h.Profile]
		if !ok {
			return nil, fmt.Errorf("主机 %s 引用了未知模板 %s", h.Name, h.Profile)
		}
		v := maps.Clone(base)
		if err := v.apply(h, "配置"); err != nil {
			return nil, fmt.Errorf("主机 %s: %w", h.Name, err)
		}
		idx.byName[h.Name] = v
	}
	return idx, nil
}

func isAnswerKey(key string) bool {
	if strings.HasPrefix(key, "otpcommand") || strings.HasPrefix(key, "questionanswer") || strings.HasPrefix(key, "totpsecret") {
		return true
	}
	// Answers can also use a hex-encoded question as their configuration key.
	for _, prefix := range []string{"", "totp", "otp"} {
		candidate := strings.TrimSuffix(strings.TrimPrefix(key, prefix), "command")
		if len(candidate) > 0 {
			if _, err := hex.DecodeString(candidate); err == nil {
				return true
			}
		}
	}
	return false
}
