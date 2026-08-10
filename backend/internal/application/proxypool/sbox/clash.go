package sbox

// Clash/Mihomo subscription parsing adapted from easy-proxies (MIT).
// Converts full-protocol Clash proxies into standard URIs for sing-box outbounds.

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ParsedNode is a named proxy URI ready for sing-box outbound build / pool promotion.
type ParsedNode struct {
	Name string
	URI  string
}

func parseSubscriptionContent(content string) ([]ParsedNode, int, error) {
	content = strings.TrimSpace(strings.TrimPrefix(content, "\ufeff"))
	if content == "" {
		return nil, 0, fmt.Errorf("subscription content is empty")
	}

	// Quick check for YAML format (check first 16384 chars for "proxies:")
	sampleSize := 16384
	if len(content) < sampleSize {
		sampleSize = len(content)
	}
	if strings.Contains(content[:sampleSize], "proxies:") {
		return parseClashYAML(content)
	}

	// Check if it's base64 encoded (common for v2ray subscriptions)
	if decoded, ok := decodeBase64Subscription(content); ok {
		content = string(decoded)
		sampleSize = 16384
		if len(content) < sampleSize {
			sampleSize = len(content)
		}
		if strings.Contains(content[:sampleSize], "proxies:") {
			return parseClashYAML(content)
		}
	}

	// Parse as plain text (one URI per line)
	nodes, err := parseNodesFromContent(content)
	return nodes, 0, err
}

// ParseSubscriptionContent parses subscription content in various formats
// (base64, plain text, Clash YAML) into standard proxy URIs.
// skipped counts Clash entries that could not be converted.
func ParseSubscriptionContent(content string) ([]ParsedNode, int, error) {
	return parseSubscriptionContent(content)
}

// parseNodesFromContent parses nodes from plain text content (one URI per line)
func parseNodesFromContent(content string) ([]ParsedNode, error) {
	var nodes []ParsedNode
	lines := strings.Split(content, "\n")

	for _, line := range lines {
		line = strings.TrimSpace(line)

		// Skip empty lines and comments
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Check if it's a valid proxy URI
		if IsProxyURI(line) {
			nodes = append(nodes, ParsedNode{
				URI: line,
			})
		}
	}

	return nodes, nil
}

// isBase64 checks if a string looks like base64 encoded content (optimized version)
func isBase64(s string) bool {
	_, ok := decodeBase64Subscription(s)
	return ok
}

func decodeBase64Subscription(s string) ([]byte, bool) {
	// Remove whitespace
	s = strings.TrimSpace(s)
	if len(s) == 0 {
		return nil, false
	}

	// Remove newlines for checking
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, " ", "")

	// Quick check: if it contains proxy URI schemes, it's not base64
	if strings.Contains(s, "://") {
		return nil, false
	}

	// Check character set before trying decoders.
	// This is much faster than trying to decode
	for _, c := range s {
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') || c == '+' || c == '/' || c == '-' || c == '_' || c == '=') {
			return nil, false
		}
	}

	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		if decoded, err := enc.DecodeString(s); err == nil && containsProxyURI(string(decoded)) {
			return decoded, true
		}
	}

	if rem := len(s) % 4; rem != 0 {
		padded := s + strings.Repeat("=", 4-rem)
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
			if decoded, err := enc.DecodeString(padded); err == nil && containsProxyURI(string(decoded)) {
				return decoded, true
			}
		}
	}

	return nil, false
}

// IsProxyURI checks if a string is a shareable proxy node URI (not a subscription URL).
// http/https lines with a non-empty path are treated as subscription endpoints.
func IsProxyURI(s string) bool {
	s = strings.TrimSpace(s)
	lower := strings.ToLower(s)
	for _, scheme := range []string{
		"vmess://", "vless://", "trojan://", "ss://", "ssr://",
		"hysteria://", "hysteria2://", "hy2://", "tuic://",
		"socks4://", "socks5://", "socks://", "anytls://",
	} {
		if strings.HasPrefix(lower, scheme) {
			return true
		}
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return false
		}
		// Subscription endpoints almost always carry a path; bare proxy endpoints are host:port.
		if strings.Trim(u.EscapedPath(), "/") != "" {
			return false
		}
		return true
	}
	return false
}

func containsProxyURI(s string) bool {

	schemes := []string{"vmess://", "vless://", "trojan://", "ss://", "ssr://", "hysteria://", "hysteria2://", "hy2://", "tuic://", "socks4://", "socks5://", "socks://", "http://", "https://", "anytls://"}
	lower := strings.ToLower(s)
	for _, scheme := range schemes {
		if strings.Contains(lower, scheme) {
			return true
		}
	}
	return false
}

// clashConfig represents a minimal Clash configuration for parsing proxies
// flexInt handles YAML values that may be either int or quoted string.
type flexInt int

func (fi *flexInt) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var intVal int
	if err := unmarshal(&intVal); err == nil {
		*fi = flexInt(intVal)
		return nil
	}
	var strVal string
	if err := unmarshal(&strVal); err != nil {
		return fmt.Errorf("cannot unmarshal port: expected int or string")
	}
	parsed, err := strconv.Atoi(strVal)
	if err != nil {
		return fmt.Errorf("cannot parse port %q as int: %w", strVal, err)
	}
	*fi = flexInt(parsed)
	return nil
}

// flexBool handles Clash/Mihomo fields that are often emitted as bools,
// quoted bools, or 0/1 numbers depending on the subscription provider.
type flexBool bool

func (fb *flexBool) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var boolVal bool
	if err := unmarshal(&boolVal); err == nil {
		*fb = flexBool(boolVal)
		return nil
	}

	var intVal int
	if err := unmarshal(&intVal); err == nil {
		switch intVal {
		case 0:
			*fb = false
			return nil
		case 1:
			*fb = true
			return nil
		default:
			return fmt.Errorf("cannot parse bool from int %d", intVal)
		}
	}

	var strVal string
	if err := unmarshal(&strVal); err != nil {
		return fmt.Errorf("cannot unmarshal bool: expected bool, 0/1, or string")
	}

	switch strings.ToLower(strings.TrimSpace(strVal)) {
	case "", "false", "0", "no", "n", "off":
		*fb = false
		return nil
	case "true", "1", "yes", "y", "on":
		*fb = true
		return nil
	default:
		return fmt.Errorf("cannot parse bool %q", strVal)
	}
}

type clashConfig struct {
	Proxies []clashProxy `yaml:"proxies"`
}

type clashProxy struct {
	Name              string                 `yaml:"name"`
	Type              string                 `yaml:"type"`
	Server            string                 `yaml:"server"`
	Port              flexInt                `yaml:"port"`
	Ports             string                 `yaml:"ports"`
	Username          string                 `yaml:"username"`
	UUID              string                 `yaml:"uuid"`
	Password          string                 `yaml:"password"`
	Cipher            string                 `yaml:"cipher"`
	AlterId           flexInt                `yaml:"alterId"`
	Network           string                 `yaml:"network"`
	TLS               flexBool               `yaml:"tls"`
	SkipCertVerify    flexBool               `yaml:"skip-cert-verify"`
	ServerName        string                 `yaml:"servername"`
	SNI               string                 `yaml:"sni"`
	Flow              string                 `yaml:"flow"`
	UDP               flexBool               `yaml:"udp"`
	UDPOverTCP        flexBool               `yaml:"udp-over-tcp"`
	WSOpts            *clashWSOptions        `yaml:"ws-opts"`
	GrpcOpts          *clashGrpcOptions      `yaml:"grpc-opts"`
	RealityOpts       *clashRealityOptions   `yaml:"reality-opts"`
	ClientFingerprint string                 `yaml:"client-fingerprint"`
	Obfs              string                 `yaml:"obfs"`
	ObfsPassword      string                 `yaml:"obfs-password"`
	Plugin            string                 `yaml:"plugin"`
	PluginOpts        map[string]interface{} `yaml:"plugin-opts"`
	// TUIC-specific fields
	ALPN                 []string `yaml:"alpn"`
	CongestionController string   `yaml:"congestion-controller"`
	UDPRelayMode         string   `yaml:"udp-relay-mode"`
}

type clashWSOptions struct {
	Path    string            `yaml:"path"`
	Headers map[string]string `yaml:"headers"`
}

type clashGrpcOptions struct {
	GrpcServiceName string `yaml:"grpc-service-name"`
}

type clashRealityOptions struct {
	PublicKey string `yaml:"public-key"`
	ShortID   string `yaml:"short-id"`
}

// parseClashYAML parses Clash YAML format and converts to NodeConfig
func parseClashYAML(content string) ([]ParsedNode, int, error) {
	var clash clashConfig
	if err := yaml.Unmarshal([]byte(content), &clash); err != nil {
		return nil, 0, fmt.Errorf("parse clash yaml: %w", err)
	}

	var nodes []ParsedNode
	skipped := 0
	for _, proxy := range clash.Proxies {
		uri := convertClashProxyToURI(proxy)
		if uri == "" {
			skipped++
			continue
		}
		nodes = append(nodes, ParsedNode{
			Name: proxy.Name,
			URI:  uri,
		})
	}
	if len(nodes) == 0 {
		return nil, skipped, fmt.Errorf("clash subscription has no convertible proxies")
	}
	return nodes, skipped, nil
}

// convertClashProxyToURI converts a Clash proxy config to a standard URI
func convertClashProxyToURI(p clashProxy) string {
	switch strings.ToLower(p.Type) {
	case "vmess":
		return buildVMessURI(p)
	case "vless":
		return buildVLESSURI(p)
	case "trojan":
		return buildTrojanURI(p)
	case "anytls":
		return buildAnyTLSURI(p)
	case "ss", "shadowsocks":
		return buildShadowsocksURI(p)
	case "hysteria2", "hy2":
		return buildHysteria2URI(p)
	case "tuic":
		return buildTUICURI(p)
	case "http", "https":
		return buildHTTPProxyURI(p)
	case "socks", "socks5", "socks5h", "socks4", "socks4a":
		return buildSOCKSURI(p)
	default:
		return ""
	}
}

func buildVMessURI(p clashProxy) string {
	params := url.Values{}
	if p.Network != "" && p.Network != "tcp" {
		params.Set("type", p.Network)
	}
	if p.TLS {
		params.Set("security", "tls")
		if p.ServerName != "" {
			params.Set("sni", p.ServerName)
		} else if p.SNI != "" {
			params.Set("sni", p.SNI)
		}
	}
	if p.WSOpts != nil {
		if p.WSOpts.Path != "" {
			params.Set("path", p.WSOpts.Path)
		}
		if host, ok := p.WSOpts.Headers["Host"]; ok {
			params.Set("host", host)
		}
	}
	if p.ClientFingerprint != "" {
		params.Set("fp", p.ClientFingerprint)
	}

	query := ""
	if len(params) > 0 {
		query = "?" + params.Encode()
	}

	return fmt.Sprintf("vmess://%s@%s:%d%s#%s", p.UUID, p.Server, int(p.Port), query, url.QueryEscape(p.Name))
}

func buildVLESSURI(p clashProxy) string {
	params := url.Values{}
	params.Set("encryption", "none")

	if p.Network != "" && p.Network != "tcp" {
		params.Set("type", p.Network)
	}
	if p.Flow != "" {
		params.Set("flow", p.Flow)
	}
	if p.TLS {
		params.Set("security", "tls")
		if p.ServerName != "" {
			params.Set("sni", p.ServerName)
		} else if p.SNI != "" {
			params.Set("sni", p.SNI)
		}
	}
	if p.RealityOpts != nil {
		params.Set("security", "reality")
		if p.RealityOpts.PublicKey != "" {
			params.Set("pbk", p.RealityOpts.PublicKey)
		}
		if p.RealityOpts.ShortID != "" {
			params.Set("sid", p.RealityOpts.ShortID)
		}
		if p.ServerName != "" {
			params.Set("sni", p.ServerName)
		}
	}
	if p.WSOpts != nil {
		if p.WSOpts.Path != "" {
			params.Set("path", p.WSOpts.Path)
		}
		if host, ok := p.WSOpts.Headers["Host"]; ok {
			params.Set("host", host)
		}
	}
	if p.GrpcOpts != nil && p.GrpcOpts.GrpcServiceName != "" {
		params.Set("serviceName", p.GrpcOpts.GrpcServiceName)
	}
	if p.ClientFingerprint != "" {
		params.Set("fp", p.ClientFingerprint)
	}

	return fmt.Sprintf("vless://%s@%s:%d?%s#%s", p.UUID, p.Server, int(p.Port), params.Encode(), url.QueryEscape(p.Name))
}

func buildTrojanURI(p clashProxy) string {
	params := url.Values{}
	if p.ServerName != "" {
		params.Set("sni", p.ServerName)
	} else if p.SNI != "" {
		params.Set("sni", p.SNI)
	}
	if p.SkipCertVerify {
		params.Set("allowInsecure", "1")
	}
	if p.Network != "" && p.Network != "tcp" {
		params.Set("type", p.Network)
	}
	if p.WSOpts != nil {
		if p.WSOpts.Path != "" {
			params.Set("path", p.WSOpts.Path)
		}
		if host, ok := p.WSOpts.Headers["Host"]; ok {
			params.Set("host", host)
		}
	}
	if p.ClientFingerprint != "" {
		params.Set("fp", p.ClientFingerprint)
	}

	query := ""
	if len(params) > 0 {
		query = "?" + params.Encode()
	}

	return fmt.Sprintf("trojan://%s@%s:%d%s#%s", p.Password, p.Server, int(p.Port), query, url.QueryEscape(p.Name))
}

func buildAnyTLSURI(p clashProxy) string {
	params := url.Values{}
	if p.ServerName != "" {
		params.Set("sni", p.ServerName)
	} else if p.SNI != "" {
		params.Set("sni", p.SNI)
	}
	if p.SkipCertVerify {
		params.Set("allowInsecure", "1")
	}
	if p.ClientFingerprint != "" {
		params.Set("fp", p.ClientFingerprint)
	}

	query := ""
	if len(params) > 0 {
		query = "?" + params.Encode()
	}

	return fmt.Sprintf("anytls://%s@%s:%d%s#%s", p.Password, p.Server, int(p.Port), query, url.QueryEscape(p.Name))
}

func buildShadowsocksURI(p clashProxy) string {
	params := url.Values{}
	plugin := strings.ToLower(strings.TrimSpace(p.Plugin))
	if plugin == "obfs" {
		plugin = "obfs-local"
	}
	if plugin != "" {
		params.Set("plugin", plugin)
		if plugin == "obfs-local" {
			pluginOpts := make([]string, 0, 2)
			if mode := clashPluginOption(p.PluginOpts, "mode"); mode != "" {
				pluginOpts = append(pluginOpts, "obfs="+mode)
			}
			if host := clashPluginOption(p.PluginOpts, "host"); host != "" {
				pluginOpts = append(pluginOpts, "obfs-host="+host)
			}
			if len(pluginOpts) > 0 {
				params.Set("plugin_opts", strings.Join(pluginOpts, ";"))
			}
		}
	}
	if p.UDPOverTCP {
		params.Set("udp-over-tcp", "1")
	}

	userInfo := base64.StdEncoding.EncodeToString([]byte(p.Cipher + ":" + p.Password))
	query := ""
	if len(params) > 0 {
		query = "?" + params.Encode()
	}
	return fmt.Sprintf("ss://%s@%s:%d%s#%s", userInfo, p.Server, int(p.Port), query, url.QueryEscape(p.Name))
}

func clashPluginOption(options map[string]interface{}, key string) string {
	if options == nil {
		return ""
	}
	value, ok := options[key]
	if !ok {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func buildHysteria2URI(p clashProxy) string {
	params := url.Values{}
	if p.ServerName != "" {
		params.Set("sni", p.ServerName)
	} else if p.SNI != "" {
		params.Set("sni", p.SNI)
	}
	if p.SkipCertVerify {
		params.Set("insecure", "1")
	}
	if p.Obfs != "" {
		params.Set("obfs", p.Obfs)
		if p.ObfsPassword != "" {
			params.Set("obfs-password", p.ObfsPassword)
		}
	}
	if strings.TrimSpace(p.Ports) != "" {
		params.Set("ports", normalizeHysteria2PortsValue(strings.TrimSpace(p.Ports)))
	}

	query := ""
	if len(params) > 0 {
		query = "?" + params.Encode()
	}

	port := int(p.Port)
	if port <= 0 {
		port = 443
	}

	return fmt.Sprintf("hysteria2://%s@%s:%d%s#%s", p.Password, p.Server, port, query, url.QueryEscape(p.Name))
}

func normalizeHysteria2PortsValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	parts := strings.Split(value, ",")
	normalized := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, ":") {
			normalized = append(normalized, part)
			continue
		}
		if strings.Count(part, "-") == 1 {
			normalized = append(normalized, strings.Replace(part, "-", ":", 1))
			continue
		}
		normalized = append(normalized, part)
	}

	return strings.Join(normalized, ",")
}

func buildTUICURI(p clashProxy) string {
	params := url.Values{}
	if p.ServerName != "" {
		params.Set("sni", p.ServerName)
	} else if p.SNI != "" {
		params.Set("sni", p.SNI)
	}
	if p.SkipCertVerify {
		params.Set("allowInsecure", "1")
	}
	if p.CongestionController != "" {
		params.Set("congestion_control", p.CongestionController)
	}
	if p.UDPRelayMode != "" {
		params.Set("udp_relay_mode", p.UDPRelayMode)
	}
	if len(p.ALPN) > 0 {
		params.Set("alpn", strings.Join(p.ALPN, ","))
	}

	query := ""
	if len(params) > 0 {
		query = "?" + params.Encode()
	}

	// TUIC URI format: tuic://uuid:password@server:port?params#name
	return fmt.Sprintf("tuic://%s:%s@%s:%d%s#%s", p.UUID, p.Password, p.Server, int(p.Port), query, url.QueryEscape(p.Name))
}

func buildHTTPProxyURI(p clashProxy) string {
	if strings.TrimSpace(p.Server) == "" || int(p.Port) <= 0 {
		return ""
	}
	scheme := "http"
	if strings.EqualFold(p.Type, "https") || bool(p.TLS) {
		scheme = "https"
	}
	u := &url.URL{Scheme: scheme, Host: netJoinHostPort(p.Server, int(p.Port))}
	if p.Username != "" || p.Password != "" {
		u.User = url.UserPassword(p.Username, p.Password)
	}
	if p.Name != "" {
		u.Fragment = p.Name
	}
	return u.String()
}

func buildSOCKSURI(p clashProxy) string {
	if strings.TrimSpace(p.Server) == "" || int(p.Port) <= 0 {
		return ""
	}
	typ := strings.ToLower(strings.TrimSpace(p.Type))
	scheme := "socks5"
	switch typ {
	case "socks4", "socks4a":
		scheme = "socks4"
	case "socks5h":
		scheme = "socks5h"
	}
	u := &url.URL{Scheme: scheme, Host: netJoinHostPort(p.Server, int(p.Port))}
	if p.Username != "" || p.Password != "" {
		u.User = url.UserPassword(p.Username, p.Password)
	}
	if p.Name != "" {
		u.Fragment = p.Name
	}
	return u.String()
}

func netJoinHostPort(host string, port int) string {
	host = strings.TrimSpace(host)
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		return fmt.Sprintf("[%s]:%d", host, port)
	}
	return fmt.Sprintf("%s:%d", host, port)
}
