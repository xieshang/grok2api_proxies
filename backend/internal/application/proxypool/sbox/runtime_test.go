package sbox

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func startLocalHTTPProxy(t *testing.T) (addr string, closeFn func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodConnect {
				hj, ok := w.(http.Hijacker)
				if !ok {
					http.Error(w, "no hijack", 500)
					return
				}
				client, _, err := hj.Hijack()
				if err != nil {
					return
				}
				_, _ = client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
				_ = client.Close()
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	return ln.Addr().String(), func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		_ = ln.Close()
	}
}

func TestRuntime_RestartListeningAndClose(t *testing.T) {
	proxyAddr, stopProxy := startLocalHTTPProxy(t)
	defer stopProxy()

	rt := NewRuntime(true)
	defer func() { _ = rt.Close() }()

	p1 := freePort(t)
	p2 := freePort(t)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	err := rt.Restart(ctx, []NodeSpec{
		{Tag: "n1", Port: p1, URI: "http://" + proxyAddr},
		{Tag: "n2", Port: p2, URI: "http://" + proxyAddr},
	})
	if err != nil {
		t.Fatalf("Restart: %v", err)
	}
	if !rt.Listening(p1) || !rt.Listening(p2) {
		t.Fatalf("ports not marked listening")
	}

	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(p1))), time.Second)
	if err != nil {
		t.Fatalf("dial mixed: %v", err)
	}
	_ = c.Close()

	if err := rt.Restart(ctx, nil); err != nil {
		t.Fatalf("Restart empty: %v", err)
	}
	if rt.Listening(p1) || rt.Listening(p2) {
		t.Fatal("expected ports released after empty restart")
	}
}

func TestProbeURI_EmptyAndBad(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := ProbeURI(ctx, "", DefaultProbeProvider, time.Second, true)
	if r.Healthy || r.Error == "" {
		t.Fatalf("empty uri should fail: %+v", r)
	}
	r2 := ProbeURI(ctx, "http://127.0.0.1:1", DefaultProbeProvider, time.Second, true)
	if r2.Healthy {
		t.Fatalf("dead upstream should be unhealthy: %+v", r2)
	}
}

func TestProbeURI_LocalHTTPProxy(t *testing.T) {
	// DecodeProbeIP + local proxy dial path are covered by TestDecodeProbeIP_JSONAndTrace
	// and TestProbeHTTPProxy_LocalOrigin. ProbeURI against DefaultProbeProvider needs
	// public endpoints; here we only assert empty/bad already covered and provider normalize.
	if got := NormalizeProbeProvider(""); got != DefaultProbeProvider {
		t.Fatalf("NormalizeProbeProvider empty = %q", got)
	}
	if got := NormalizeProbeProvider("ipinfo"); got != ProbeProviderIPInfo {
		t.Fatalf("NormalizeProbeProvider ipinfo = %q", got)
	}
	ipv4, ipv6 := ProbeEndpoints(ProbeProviderIPInfo)
	if ipv4 != IPInfoIPv4Endpoint || ipv6 != IPInfoIPv6Endpoint {
		t.Fatalf("ipinfo endpoints = %q %q", ipv4, ipv6)
	}
	ipv4, ipv6 = ProbeEndpoints(ProbeProviderCloudflare)
	if ipv4 != CloudflareIPv4Endpoint || ipv6 != CloudflareIPv6Endpoint {
		t.Fatalf("cloudflare endpoints = %q %q", ipv4, ipv6)
	}
}

func TestDecodeProbeIP_JSONAndTrace(t *testing.T) {
	ip, err := DecodeProbeIP([]byte(`{"ip":"198.51.100.7"}`))
	if err != nil || ip != "198.51.100.7" {
		t.Fatalf("json decode = %q %v", ip, err)
	}
	ip, err = DecodeProbeIP([]byte("fl=x\nip=2001:db8::1\n"))
	if err != nil || ip != "2001:db8::1" {
		t.Fatalf("trace decode = %q %v", ip, err)
	}
	if _, err := DecodeProbeIP([]byte("no ip here")); err == nil {
		t.Fatal("expected decode error")
	}
}

func TestProbeHTTPProxy_LocalOrigin(t *testing.T) {
	originLN, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	origin := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ip":"203.0.113.44"}`))
	})}
	go func() { _ = origin.Serve(originLN) }()
	defer func() {
		_ = origin.Close()
		_ = originLN.Close()
	}()

	proxyAddr, stopProxy := startForwardingHTTPProxy(t)
	defer stopProxy()

	// Monkey-patch style: call probeOneEndpoint directly through local proxy to local origin.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	latency, exitIP, err := probeOneEndpoint(ctx, "http://"+proxyAddr, "http://"+originLN.Addr().String()+"/json", "ipv4", 3*time.Second)
	if err != nil || exitIP != "203.0.113.44" || latency <= 0 {
		t.Fatalf("probeOneEndpoint = ip=%q latency=%d err=%v", exitIP, latency, err)
	}
}

func startForwardingHTTPProxy(t *testing.T) (addr string, closeFn func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// sing-box HTTP outbound dials upstream proxies with CONNECT for any destination.
		if r.Method == http.MethodConnect {
			dest, err := net.DialTimeout("tcp", r.Host, 3*time.Second)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			hj, ok := w.(http.Hijacker)
			if !ok {
				_ = dest.Close()
				http.Error(w, "no hijack", http.StatusInternalServerError)
				return
			}
			clientConn, _, err := hj.Hijack()
			if err != nil {
				_ = dest.Close()
				return
			}
			_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
			go tunnelCopy(dest, clientConn)
			go tunnelCopy(clientConn, dest)
			return
		}
		target := r.URL.String()
		if !r.URL.IsAbs() {
			// Some clients send path-only; reconstruct from Host.
			target = "http://" + r.Host + r.URL.RequestURI()
		}
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, target, r.Body)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		outReq.Header = r.Header.Clone()
		resp, err := client.Do(outReq)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		defer resp.Body.Close()
		for k, vv := range resp.Header {
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})}
	go func() { _ = srv.Serve(ln) }()
	return ln.Addr().String(), func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		_ = ln.Close()
	}
}

func tunnelCopy(dst net.Conn, src net.Conn) {
	defer dst.Close()
	defer src.Close()
	_, _ = io.Copy(dst, src)
}

func freePort(t *testing.T) uint16 {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := uint16(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()
	return port
}


