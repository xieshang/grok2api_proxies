package proxypool

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/chenyme/grok2api/backend/internal/application/proxypool/sbox"
)

type parsedProxy struct {
	Name string
	URL  string
}

const (
	probeTimeout       = sbox.DefaultProbeTimeout
	maxPoolNodes       = 200
	defaultConcurrency = 16
)

// parseSubscriptionContent extracts full-protocol Clash/URI proxies via the
// embedded sing-box stack (vmess/vless/trojan/ss/hysteria2/tuic/http/socks...).
// Local listeners still expose plain HTTP mixed ports for egress.
func parseSubscriptionContent(content string) ([]parsedProxy, int, error) {
	nodes, skipped, err := sbox.ParseSubscriptionContent(content)
	if err != nil {
		return nil, skipped, err
	}
	out := make([]parsedProxy, 0, len(nodes))
	for _, n := range nodes {
		uri := strings.TrimSpace(n.URI)
		if uri == "" {
			skipped++
			continue
		}
		name := strings.TrimSpace(n.Name)
		if name == "" {
			name = uri
		}
		out = append(out, parsedProxy{Name: name, URL: uri})
	}
	if len(out) == 0 {
		return nil, skipped, fmt.Errorf("订阅中没有可用的代理节点")
	}
	return out, skipped, nil
}

func nodeKey(rawURL string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawURL)))
	return hex.EncodeToString(sum[:])
}
