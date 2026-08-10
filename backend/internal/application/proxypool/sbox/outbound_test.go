package sbox

import (
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

func TestBuildSingleNodeOutbound_Schemes(t *testing.T) {
	tests := []struct {
		name string
		uri  string
		want string
	}{
		{name: "http", uri: "http://127.0.0.1:8080", want: C.TypeHTTP},
		{name: "https", uri: "https://127.0.0.1:8443", want: C.TypeHTTP},
		{name: "socks5", uri: "socks5://127.0.0.1:1080", want: C.TypeSOCKS},
		{name: "socks", uri: "socks://user:pass@127.0.0.1:1080", want: C.TypeSOCKS},
		{name: "ss", uri: "ss://YWVzLTI1Ni1nY206c2VjcmV0@ss.example.com:8388", want: C.TypeShadowsocks},
		{name: "trojan", uri: "trojan://secret@tr.example.com:443?sni=tr.example.com", want: C.TypeTrojan},
		{name: "vless", uri: "vless://cbb3f877-d1fb-344c-87a9-d153bffd5484@vl.example.com:443?encryption=none&security=tls&sni=vl.example.com&type=tcp", want: C.TypeVLESS},
		{name: "hysteria2", uri: "hysteria2://secret@hy2.example.com:443?sni=hy2.example.com&insecure=1", want: C.TypeHysteria2},
		{name: "tuic", uri: "tuic://cbb3f877-d1fb-344c-87a9-d153bffd5484:pass@tuic.example.com:443?sni=tuic.example.com&alpn=h3", want: C.TypeTUIC},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := BuildSingleNodeOutbound("t-"+tt.name, tt.uri, true)
			if err != nil {
				t.Fatalf("BuildSingleNodeOutbound(%s): %v", tt.uri, err)
			}
			if out.Type != tt.want {
				t.Fatalf("type=%q want=%q", out.Type, tt.want)
			}
			if out.Tag == "" {
				t.Fatal("empty tag")
			}
		})
	}
}

func TestBuildSingleNodeOutbound_VMessJSON(t *testing.T) {
	// standard vmess base64 json link
	uri := "vmess://eyJ2IjoiMiIsInBzIjoidCIsImFkZCI6InYuZXhhbXBsZS5jb20iLCJwb3J0IjoiNDQzIiwiaWQiOiJjYmIzZjg3Ny1kMWZiLTM0NGMtODdhOS1kMTUzYmZmZDU0ODQiLCJhaWQiOiIwIiwic2N5IjoiYXV0byIsIm5ldCI6IndzIiwidHlwZSI6Im5vbmUiLCJob3N0Ijoidi5leGFtcGxlLmNvbSIsInBhdGgiOiIvd3MiLCJ0bHMiOiJ0bHMiLCJzbmkiOiJ2LmV4YW1wbGUuY29tIn0="
	out, err := BuildSingleNodeOutbound("vmess1", uri, true)
	if err != nil {
		t.Fatalf("vmess: %v", err)
	}
	if out.Type != C.TypeVMess {
		t.Fatalf("type=%q", out.Type)
	}
	opts, ok := out.Options.(*option.VMessOutboundOptions)
	if !ok {
		t.Fatalf("options type %T", out.Options)
	}
	if opts.Server != "v.example.com" || opts.ServerPort != 443 {
		t.Fatalf("server=%s:%d", opts.Server, opts.ServerPort)
	}
}

func TestBuildSingleNodeOutbound_Invalid(t *testing.T) {
	_, err := BuildSingleNodeOutbound("bad", "not-a-uri", false)
	if err == nil {
		t.Fatal("expected error")
	}
}
