package sbox

import (
	"net/url"
	"strings"
	"testing"
)

func TestParseSubscriptionContent_FullClash(t *testing.T) {
	content := "\nproxies:\n  - name: \"http-ok\"\n    type: http\n    server: 1.2.3.4\n    port: 8080\n    username: u\n    password: p\n  - name: \"vmess-ok\"\n    type: vmess\n    server: v.example.com\n    port: 443\n    alterId: \"2\"\n    uuid: cbb3f877-d1fb-344c-87a9-d153bffd5484\n    network: ws\n    tls: true\n  - name: \"vless-ok\"\n    type: vless\n    server: vl.example.com\n    port: 443\n    uuid: cbb3f877-d1fb-344c-87a9-d153bffd5484\n    tls: true\n    network: tcp\n  - name: \"trojan-ok\"\n    type: trojan\n    server: tr.example.com\n    port: 443\n    password: secret\n  - name: \"ss-ok\"\n    type: ss\n    server: ss.example.com\n    port: 8388\n    cipher: aes-256-gcm\n    password: secret\n  - name: \"socks-ok\"\n    type: socks5\n    server: 5.6.7.8\n    port: \"1080\"\n  - name: \"hy2-ok\"\n    type: hysteria2\n    server: hy2.example.com\n    port: 443\n    password: hy2pass\n    sni: hy2.example.com\n    skip-cert-verify: true\n  - name: \"tuic-ok\"\n    type: tuic\n    server: tuic.example.com\n    port: 443\n    uuid: cbb3f877-d1fb-344c-87a9-d153bffd5484\n    password: tuicpass\n    sni: tuic.example.com\n  - name: \"unknown-skip\"\n    type: snell\n    server: sn.example.com\n    port: 9102\n"

	nodes, skipped, err := ParseSubscriptionContent(content)
	if err != nil {
		t.Fatalf("ParseSubscriptionContent: %v", err)
	}
	if len(nodes) < 8 {
		t.Fatalf("want >=8 nodes, got %d: %+v", len(nodes), nodes)
	}
	if skipped < 1 {
		t.Fatalf("want skipped snell >=1, got %d", skipped)
	}
	joined := ""
	for _, n := range nodes {
		joined += n.URI + "\n"
	}
	for _, want := range []string{"http://", "vmess://", "vless://", "trojan://", "ss://", "socks", "hysteria2://", "tuic://"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %s in:\n%s", want, joined)
		}
	}
}

func TestParseSubscriptionContent_Hysteria2Ports(t *testing.T) {
	content := "\nproxies:\n  - name: \"test-hy2\"\n    type: \"hysteria2\"\n    server: example.com\n    ports: 10000-20000\n    password: \"secret\"\n    obfs: \"salamander\"\n    obfs-password: \"obfs-secret\"\n    sni: \"hy2.example.com\"\n    skip-cert-verify: true\n"

	nodes, skipped, err := ParseSubscriptionContent(content)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if skipped != 0 || len(nodes) != 1 {
		t.Fatalf("nodes=%d skipped=%d", len(nodes), skipped)
	}
	u, err := url.Parse(nodes[0].URI)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "hysteria2" {
		t.Fatalf("scheme=%q", u.Scheme)
	}
	q := u.Query()
	if q.Get("ports") == "" && q.Get("mport") == "" {
		t.Fatalf("expected ports in query, got %s", nodes[0].URI)
	}
	if q.Get("obfs") != "salamander" {
		t.Fatalf("obfs=%q uri=%s", q.Get("obfs"), nodes[0].URI)
	}
}

func TestParseSubscriptionContent_URILines(t *testing.T) {
	content := "socks5://1.2.3.4:1080\nhttp://u:p@5.6.7.8:8080\n# comment\nss://YWVzLTI1Ni1nY206c2VjcmV0@ss.example.com:8388#ss1\n"
	nodes, skipped, err := ParseSubscriptionContent(content)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(nodes) < 3 {
		t.Fatalf("want >=3, got %d skipped=%d", len(nodes), skipped)
	}
}

func TestIsProxyURI(t *testing.T) {
	if !IsProxyURI("vmess://abc") {
		t.Fatal("vmess should be proxy uri")
	}
	if IsProxyURI("https://example.com/sub") {
		t.Fatal("https subscription url should not count as proxy uri line")
	}
}
