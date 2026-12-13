package internal

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"unicode/utf8"
)

func DefaultProfileConfig() ProfileConfig {
	return ProfileConfig{
		ServerPort: 443,
		LocalAddr:  "127.0.0.1",
		LocalPort:  1080,
		LogLevel:   1,
	}
}

func NormalizeProfileConfig(c ProfileConfig) ProfileConfig {
	c.ServerAddr = strings.TrimSpace(c.ServerAddr)
	c.Password = strings.TrimSpace(c.Password)
	c.SNI = strings.TrimSpace(c.SNI)
	c.LocalAddr = strings.TrimSpace(c.LocalAddr)
	if c.ServerPort == 0 {
		c.ServerPort = 443
	}
	if c.LocalAddr == "" {
		c.LocalAddr = "127.0.0.1"
	}
	if c.LocalPort == 0 {
		c.LocalPort = 1080
	}
	if c.SNI == "" {
		c.SNI = c.ServerAddr
	}
	return c
}

var hostPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func ValidateProfile(p *Profile, existing []Profile) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("配置名称不能为空")
	}
	if utf8.RuneCountInString(p.Name) > 64 {
		return errors.New("配置名称不能超过 64 个字符")
	}
	for _, other := range existing {
		if other.ID != p.ID && strings.EqualFold(strings.TrimSpace(other.Name), p.Name) {
			return errors.New("配置名称已存在")
		}
	}
	p.Config = NormalizeProfileConfig(p.Config)
	c := p.Config
	if c.ServerAddr == "" {
		return errors.New("服务器地址不能为空")
	}
	if strings.Contains(c.ServerAddr, "://") || strings.ContainsAny(c.ServerAddr, "/ ") {
		return errors.New("服务器地址只填写域名或 IP，不要包含协议或路径")
	}
	host := strings.Trim(c.ServerAddr, "[]")
	if net.ParseIP(host) == nil && !hostPattern.MatchString(host) {
		return errors.New("服务器地址格式不正确")
	}
	if c.ServerPort < 1 || c.ServerPort > 65535 {
		return errors.New("服务器端口必须在 1-65535 之间")
	}
	if c.Password == "" {
		return errors.New("密码不能为空")
	}
	if c.LocalPort < 1 || c.LocalPort > 65535 {
		return errors.New("本地端口必须在 1-65535 之间")
	}
	if strings.ContainsAny(c.LocalAddr, " /") {
		return errors.New("本地监听地址格式不正确")
	}
	if c.LogLevel < 0 || c.LogLevel > 5 {
		return errors.New("日志级别必须在 0-5 之间")
	}
	return nil
}

type wireConfig struct {
	RunType    string     `json:"run_type"`
	LocalAddr  string     `json:"local_addr"`
	LocalPort  int        `json:"local_port"`
	RemoteAddr string     `json:"remote_addr"`
	RemotePort int        `json:"remote_port"`
	Password   []string   `json:"password"`
	LogLevel   int        `json:"log_level"`
	SSL        wireSSL    `json:"ssl"`
	Mux        wireToggle `json:"mux"`
	Router     wireRouter `json:"router"`
}

type wireSSL struct {
	Verify           bool     `json:"verify"`
	VerifyHostname   bool     `json:"verify_hostname"`
	VerifySkipExpiry bool     `json:"verify_skip_expiry"`
	SNI              string   `json:"sni"`
	ALPN             []string `json:"alpn"`
}

type wireToggle struct {
	Enabled bool `json:"enabled"`
}

type wireRouter struct {
	Enabled bool     `json:"enabled"`
	Bypass  []string `json:"bypass,omitempty"`
}

func NormalizeDirectSites(list []string) []string {
	out := make([]string, 0, len(list))
	seen := make(map[string]struct{}, len(list))
	for _, rule := range list {
		rule = strings.TrimSpace(rule)
		if rule == "" {
			continue
		}
		if !strings.Contains(rule, ":") && !strings.Contains(rule, "/") {
			rule = "domain:" + rule
		}
		if _, ok := seen[rule]; ok {
			continue
		}
		seen[rule] = struct{}{}
		out = append(out, rule)
	}
	return out
}

func ValidateDirectRules(list []string) error {
	for _, rule := range list {
		switch {
		case strings.HasPrefix(rule, "regex:"), strings.HasPrefix(rule, "regexp:"):
			expr := rule[strings.Index(rule, ":")+1:]
			if _, err := regexp.Compile(expr); err != nil {
				return fmt.Errorf("直连规则正则无效: %s", rule)
			}
		case strings.HasPrefix(rule, "cidr:"):
			if _, _, err := net.ParseCIDR(strings.TrimPrefix(rule, "cidr:")); err != nil {
				return fmt.Errorf("直连规则 CIDR 无效: %s", rule)
			}
		case strings.HasPrefix(rule, "geosite:"), strings.HasPrefix(rule, "geoip:"):
			code := rule[strings.Index(rule, ":")+1:]
			if code == "" || strings.HasPrefix(code, "@") || strings.HasSuffix(code, "@") {
				return fmt.Errorf("直连规则分类无效: %s", rule)
			}
		}
	}
	return nil
}

// RenderConfig builds the JSON accepted by the trojan-go core.
func RenderConfig(c ProfileConfig, directSites []string) ([]byte, error) {
	c = NormalizeProfileConfig(c)
	rules := NormalizeDirectSites(directSites)
	if err := ValidateDirectRules(rules); err != nil {
		return nil, err
	}
	cfg := wireConfig{
		RunType:    "client",
		LocalAddr:  c.LocalAddr,
		LocalPort:  c.LocalPort,
		RemoteAddr: c.ServerAddr,
		RemotePort: c.ServerPort,
		Password:   []string{c.Password},
		LogLevel:   c.LogLevel,
		SSL: wireSSL{
			Verify:           c.VerifyTLS,
			VerifyHostname:   c.VerifyTLS,
			VerifySkipExpiry: c.VerifyTLS,
			SNI:              c.SNI,
			ALPN:             []string{"http/1.1"},
		},
		Mux:    wireToggle{Enabled: c.Mux},
		Router: wireRouter{Enabled: c.Router || len(rules) > 0, Bypass: rules},
	}
	return json.MarshalIndent(cfg, "", "  ")
}
