package sbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"time"
	"unsafe"

	box "github.com/sagernet/sing-box"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

// Probe defaults mirror infra/egress manager probe settings so proxy-pool
// speed tests and 出口代理「测试代理」agree on healthy vs unhealthy.
const (
	ProbeProviderIPInfo     = "ipinfo"
	ProbeProviderCloudflare = "cloudflare"

	IPInfoIPv4Endpoint     = "https://ipinfo.io/json"
	IPInfoIPv6Endpoint     = "https://v6.ipinfo.io/json"
	CloudflareIPv4Endpoint = "https://1.1.1.1/cdn-cgi/trace"
	CloudflareIPv6Endpoint = "https://[2606:4700:4700::1111]/cdn-cgi/trace"

	// DefaultProbeProvider matches domain.DefaultOperationsConfig().
	DefaultProbeProvider = ProbeProviderCloudflare
	// DefaultProbeTimeout matches egressProbeTimeout in infra/egress.
	DefaultProbeTimeout = 15 * time.Second
	// DefaultUserAgent matches infra/egress.DefaultUserAgent.
	DefaultUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36"

	// DefaultProbeURL is the IPv4 endpoint for DefaultProbeProvider (kept for tests).
	DefaultProbeURL = CloudflareIPv4Endpoint
)

type ProbeResult struct {
	URI       string
	Healthy   bool
	LatencyMS int
	Error     string
	ExitIP    string
	Provider  string
}

// NormalizeProbeProvider maps unknown values to the egress default.
func NormalizeProbeProvider(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case ProbeProviderIPInfo:
		return ProbeProviderIPInfo
	case ProbeProviderCloudflare:
		return ProbeProviderCloudflare
	default:
		return DefaultProbeProvider
	}
}

// ProbeEndpoints returns the IPv4/IPv6 endpoints used by egress 测试代理.
func ProbeEndpoints(provider string) (ipv4, ipv6 string) {
	if NormalizeProbeProvider(provider) == ProbeProviderIPInfo {
		return IPInfoIPv4Endpoint, IPInfoIPv6Endpoint
	}
	return CloudflareIPv4Endpoint, CloudflareIPv6Endpoint
}

// DecodeProbeIP accepts ipinfo JSON {"ip":"..."} and Cloudflare cdn-cgi/trace
// lines (`ip=...`), matching infra/egress.decodeProbeIP.
func DecodeProbeIP(body []byte) (string, error) {
	var payload struct {
		IP string `json:"ip"`
	}
	if json.Unmarshal(body, &payload) == nil && strings.TrimSpace(payload.IP) != "" {
		return strings.TrimSpace(payload.IP), nil
	}
	for _, line := range strings.Split(string(body), "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if found && key == "ip" && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value), nil
		}
	}
	return "", errors.New("probe response does not contain an IP address")
}

// ProbeURI spins up a temporary sing-box mixed inbound for the node URI, then
// runs the same dual-family HTTPS probe as egress 测试代理.
func ProbeURI(ctx context.Context, uri, provider string, timeout time.Duration, skipCertVerify bool) ProbeResult {
	uri = strings.TrimSpace(uri)
	result := ProbeResult{URI: uri, Provider: NormalizeProbeProvider(provider)}
	if uri == "" {
		result.Error = "empty proxy uri"
		return result
	}
	if timeout <= 0 {
		timeout = DefaultProbeTimeout
	}

	tag := "probe-" + safeTagPart(uri)
	outbound, err := buildNodeOutbound(tag, uri, skipCertVerify)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	instance, port, err := startTempProxyBox(ctx, tag, outbound)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer instance.Close()

	localProxy := fmt.Sprintf("http://127.0.0.1:%d", port)
	pr := ProbeHTTPProxy(ctx, localProxy, provider, timeout)
	pr.URI = uri
	return pr
}

// ProbeHTTPProxy probes through an already-running HTTP/HTTPS/SOCKS-compatible
// proxy URL (typically http://127.0.0.1:<pool-port>), matching how egress
// tests built-in pool nodes.
func ProbeHTTPProxy(ctx context.Context, httpProxyURL, provider string, timeout time.Duration) ProbeResult {
	httpProxyURL = strings.TrimSpace(httpProxyURL)
	provider = NormalizeProbeProvider(provider)
	result := ProbeResult{URI: httpProxyURL, Provider: provider}
	if httpProxyURL == "" {
		result.Error = "empty proxy url"
		return result
	}
	if timeout <= 0 {
		timeout = DefaultProbeTimeout
	}

	ipv4URL, ipv6URL := ProbeEndpoints(provider)
	type familyOutcome struct {
		family    string
		latencyMS int
		exitIP    string
		err       error
	}
	outcomes := make(chan familyOutcome, 2)
	for _, item := range []struct {
		family, endpoint string
	}{
		{"ipv4", ipv4URL},
		{"ipv6", ipv6URL},
	} {
		go func(family, endpoint string) {
			latency, exitIP, err := probeOneEndpoint(ctx, httpProxyURL, endpoint, family, timeout)
			outcomes <- familyOutcome{family: family, latencyMS: latency, exitIP: exitIP, err: err}
		}(item.family, item.endpoint)
	}

	var ipv4, ipv6 familyOutcome
	for range 2 {
		current := <-outcomes
		if current.family == "ipv4" {
			ipv4 = current
		} else {
			ipv6 = current
		}
	}

	// Match egress: healthy when either family succeeds; prefer IPv4 exit IP;
	// latency is the max of the two family latencies when both ran.
	if ipv4.err == nil && ipv4.exitIP != "" {
		result.Healthy = true
		result.ExitIP = ipv4.exitIP
		result.LatencyMS = maxInt(1, ipv4.latencyMS)
		if ipv6.latencyMS > result.LatencyMS {
			result.LatencyMS = ipv6.latencyMS
		}
		return result
	}
	if ipv6.err == nil && ipv6.exitIP != "" {
		result.Healthy = true
		result.ExitIP = ipv6.exitIP
		result.LatencyMS = maxInt(1, ipv6.latencyMS)
		if ipv4.latencyMS > result.LatencyMS {
			result.LatencyMS = ipv4.latencyMS
		}
		return result
	}

	errorsByFamily := make([]string, 0, 2)
	if ipv4.err != nil {
		errorsByFamily = append(errorsByFamily, "IPv4: "+ipv4.err.Error())
		result.LatencyMS = maxInt(result.LatencyMS, ipv4.latencyMS)
	}
	if ipv6.err != nil {
		errorsByFamily = append(errorsByFamily, "IPv6: "+ipv6.err.Error())
		result.LatencyMS = maxInt(result.LatencyMS, ipv6.latencyMS)
	}
	if result.LatencyMS <= 0 {
		result.LatencyMS = 1
	}
	result.Error = strings.Join(errorsByFamily, "; ")
	if result.Error == "" {
		result.Error = "IPv4 和 IPv6 代理探测均失败"
	}
	return result
}

func probeOneEndpoint(ctx context.Context, httpProxyURL, endpoint, family string, timeout time.Duration) (latencyMS int, exitIP string, err error) {
	startedAt := time.Now()
	client, buildErr := buildProbeClient(httpProxyURL, timeout)
	if buildErr != nil {
		return maxInt(1, int(time.Since(startedAt).Milliseconds())), "", buildErr
	}
	defer client.CloseIdleConnections()

	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, reqErr := http.NewRequestWithContext(probeCtx, http.MethodGet, endpoint, nil)
	if reqErr != nil {
		return maxInt(1, int(time.Since(startedAt).Milliseconds())), "", reqErr
	}
	req.Header.Set("User-Agent", DefaultUserAgent)

	resp, doErr := client.Do(req)
	latencyMS = maxInt(1, int(time.Since(startedAt).Milliseconds()))
	if doErr != nil {
		return latencyMS, "", doErr
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	latencyMS = maxInt(1, int(time.Since(startedAt).Milliseconds()))
	if readErr != nil {
		return latencyMS, "", readErr
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return latencyMS, "", fmt.Errorf("探测服务返回 HTTP %d", resp.StatusCode)
	}

	rawIP, decodeErr := DecodeProbeIP(body)
	if decodeErr != nil {
		return latencyMS, "", decodeErr
	}
	address, parseErr := netip.ParseAddr(rawIP)
	if parseErr != nil || (family == "ipv4" && !address.Is4()) || (family == "ipv6" && !address.Is6()) {
		return latencyMS, "", fmt.Errorf("探测服务未返回有效 %s 出口 IP", strings.ToUpper(family))
	}
	return latencyMS, address.String(), nil
}

func buildProbeClient(httpProxyURL string, timeout time.Duration) (*http.Client, error) {
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     false, // match egress probeBuildClient; mixed inbound may not speak h2c
		DisableKeepAlives:     true,
		MaxIdleConns:          8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
		ExpectContinueTimeout: time.Second,
	}
	if strings.TrimSpace(httpProxyURL) != "" {
		parsed, err := url.Parse(httpProxyURL)
		if err != nil {
			return nil, fmt.Errorf("解析代理: %w", err)
		}
		switch strings.ToLower(parsed.Scheme) {
		case "http", "https":
			transport.Proxy = http.ProxyURL(parsed)
		default:
			// Pool local mixed ports are always HTTP; other schemes fall back to ProxyURL best-effort.
			transport.Proxy = http.ProxyURL(parsed)
		}
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

// ProbeBatch probes many URIs concurrently with the egress-aligned provider.
func ProbeBatch(ctx context.Context, uris []string, provider string, timeout time.Duration, concurrency int, skipCertVerify bool) []ProbeResult {
	out := make([]ProbeResult, len(uris))
	if concurrency < 1 {
		concurrency = 8
	}
	provider = NormalizeProbeProvider(provider)
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, uri := range uris {
		wg.Add(1)
		go func(index int, raw string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[index] = ProbeURI(ctx, raw, provider, timeout, skipCertVerify)
		}(i, uri)
	}
	wg.Wait()
	return out
}

func startTempProxyBox(ctx context.Context, outboundTag string, outbound option.Outbound) (*box.Box, uint16, error) {
	addr := badoption.Addr(netip.AddrFrom4([4]byte{127, 0, 0, 1}))
	inboundTag := "test-in-" + safeTagPart(outboundTag)
	opts := option.Options{
		Log: &option.LogOptions{Level: "error"},
		Inbounds: []option.Inbound{
			{
				Type: C.TypeMixed,
				Tag:  inboundTag,
				Options: &option.HTTPMixedInboundOptions{
					ListenOptions: option.ListenOptions{
						Listen:     &addr,
						ListenPort: 0,
					},
				},
			},
		},
		Outbounds: []option.Outbound{outbound},
		Route:     &option.RouteOptions{Final: outboundTag},
	}
	// Use a detached context so request cancellation does not tear the box down
	// mid-probe; the caller still owns Close via defer.
	instance, err := box.New(box.Options{Context: include.Context(context.Background()), Options: opts})
	if err != nil {
		return nil, 0, fmt.Errorf("create test box: %w", err)
	}
	if err := instance.Start(); err != nil {
		_ = instance.Close()
		return nil, 0, fmt.Errorf("start test box: %w", err)
	}
	port, err := boxInboundPort(instance, inboundTag)
	if err != nil {
		_ = instance.Close()
		return nil, 0, err
	}
	return instance, port, nil
}

func boxInboundPort(instance *box.Box, tag string) (uint16, error) {
	in, ok := instance.Inbound().Get(tag)
	if !ok {
		return 0, fmt.Errorf("test inbound %s not found", tag)
	}
	v := reflect.ValueOf(in)
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	field := v.FieldByName("listener")
	if !field.IsValid() || !field.CanAddr() {
		return 0, fmt.Errorf("test inbound listener unavailable")
	}
	listenerValue := reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem()
	tcpGetter, ok := listenerValue.Interface().(interface{ TCPListener() net.Listener })
	if !ok {
		return 0, fmt.Errorf("test inbound listener unsupported")
	}
	tcpListener := tcpGetter.TCPListener()
	if tcpListener == nil {
		return 0, fmt.Errorf("test inbound tcp listener unavailable")
	}
	tcpAddr, ok := tcpListener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("test inbound address %s is not tcp", tcpListener.Addr())
	}
	return uint16(tcpAddr.Port), nil
}

func safeTagPart(s string) string {
	if len(s) > 24 {
		s = s[:24]
	}
	s = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, s)
	if s == "" {
		return "node"
	}
	return s
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
