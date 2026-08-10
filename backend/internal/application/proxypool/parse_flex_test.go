package proxypool

import (
	"os"
	"strings"
	"testing"
)

func TestParseClashYAML_FullProtocols(t *testing.T) {
	content := `
proxies:
  - name: "http-ok"
    type: http
    server: 1.2.3.4
    port: 8080
    username: u
    password: p
  - name: "vmess-str-alter"
    type: vmess
    server: v.example.com
    port: 443
    alterId: "2"
    uuid: cbb3f877-d1fb-344c-87a9-d153bffd5484
    network: ws
    tls: true
  - name: "vless-ok"
    type: vless
    server: vl.example.com
    port: 443
    uuid: cbb3f877-d1fb-344c-87a9-d153bffd5484
    tls: true
    network: tcp
  - name: "trojan-ok"
    type: trojan
    server: tr.example.com
    port: 443
    password: secret
  - name: "ss-ok"
    type: ss
    server: ss.example.com
    port: 8388
    cipher: aes-256-gcm
    password: secret
  - name: "socks-ok"
    type: socks5
    server: 5.6.7.8
    port: "1080"
  - name: "unknown-skip"
    type: snell
    server: sn.example.com
    port: 9102
`
	out, skipped, err := parseSubscriptionContent(content)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(out) < 6 {
		t.Fatalf("want >=6 usable proxies (full clash), got %d: %+v", len(out), out)
	}
	if skipped < 1 {
		t.Fatalf("want skipped >= 1 for snell, got %d", skipped)
	}
	joined := ""
	for _, p := range out {
		joined += p.URL + "\n"
	}
	for _, want := range []string{"http://", "vmess://", "vless://", "trojan://", "ss://", "socks"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing scheme %s in output:\n%s", want, joined)
		}
	}
}

func TestParseClashYAML_RealSample(t *testing.T) {
	data, err := os.ReadFile(`/tmp/_sub_clash.yaml`)
	if err != nil {
		t.Skip(err)
	}
	out, skipped, err := parseSubscriptionContent(string(data))
	if err != nil {
		t.Fatalf("parse real sample failed: %v", err)
	}
	t.Logf("usable=%d skipped=%d", len(out), skipped)
	if len(out) < 1 {
		t.Fatalf("expected some convertible nodes, got %d", len(out))
	}
}
