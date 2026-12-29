package tssh

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"maps"
	"reflect"
	"strconv"
	"strings"

	"trzsz-ssh/internal/configfile"
	"trzsz-ssh/internal/forward"
)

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
					_, err = forward.ParseBind(value)
				} else {
					_, err = forward.ParseEndpoints(value, value)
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
	} else if err := configfile.Decode(data, &doc); err != nil {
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
