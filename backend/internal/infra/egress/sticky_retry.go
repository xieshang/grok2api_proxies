package egress

import (
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
)

// do retries only the connection phase of a proxy-pool request.
// Once the request is written to the upstream tunnel, replaying a POST could
// duplicate generation or billing and is therefore never attempted here.
func (l *Lease) do(request *http.Request) (*http.Response, error) {
	if l == nil || l.client == nil {
		return nil, errors.New("出口客户端未初始化")
	}
	if !l.proxyPool {
		return l.client.Do(request)
	}
	current := request
	for attempt := 0; ; attempt++ {
		written := false
		trace := &httptrace.ClientTrace{WroteRequest: func(httptrace.WroteRequestInfo) {
			written = true
		}}
		traced := current.WithContext(httptrace.WithClientTrace(current.Context(), trace))
		response, err := l.client.Do(traced)
		if err == nil && !retryableResinResponse(response) {
			return response, nil
		}
		if attempt >= proxyPoolRetryLimit || written || !safeProxyConnectionFailure(err, response) {
			if safeProxyConnectionFailure(err, response) {
				l.client.CloseIdleConnections()
			}
			if err != nil {
				return nil, err
			}
			return response, nil
		}
		if l.clearanceManager != nil {
			newAffinity := l.NodeName + "-retry-" + strconv.Itoa(attempt+1)
			if newLease, acquireErr := l.clearanceManager.AcquireAlternate(request.Context(), l.Scope, newAffinity, l.NodeID); acquireErr == nil && newLease != nil && newLease.NodeID != 0 && newLease.client != nil {
				l.client = newLease.client
				l.NodeID = newLease.NodeID
				l.ProxyURL = newLease.ProxyURL
			}
		}
		next, cloneErr := cloneRequestBody(request)
		if cloneErr != nil {
			l.client.CloseIdleConnections()
			if err != nil {
				return nil, err
			}
			return response, nil
		}
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		l.client.CloseIdleConnections()
		current = next
	}
}

func cloneRequestBody(request *http.Request) (*http.Request, error) {
	if request == nil {
		return nil, errors.New("请求为空")
	}
	if request.Body == nil || request.Body == http.NoBody {
		return request.Clone(request.Context()), nil
	}
	if request.GetBody == nil {
		return nil, errors.New("请求体不可重放")
	}
	body, err := request.GetBody()
	if err != nil {
		return nil, err
	}
	cloned := request.Clone(request.Context())
	cloned.Body = body
	return cloned, nil
}

// safeProxyConnectionFailure 判断是否应该进行连接重试。
// 包含连接重置、断开、EOF 等代理侧瞬时故障。
// 对于本地代理 (127.0.0.1) 的 connection reset，我们也允许重试（请求可能尚未完整转发到上游）。
func safeProxyConnectionFailure(err error, response *http.Response) bool {
	if response != nil {
		resinError := strings.ToUpper(strings.TrimSpace(response.Header.Get("X-Resin-Error")))
		return response.StatusCode >= http.StatusBadGateway && (resinError == "UPSTREAM_CONNECT_FAILED" || resinError == "NO_AVAILABLE_NODES")
	}
	if err == nil {
		return false
	}
	value := strings.ToLower(err.Error())
	for _, marker := range []string{
		"proxyconnect", "socks connect", "socks5: authentication", "tls handshake timeout",
		"connection refused", "no route to host",
		"connection reset", "connection reset by peer", "broken pipe", "wsarecv", "forcibly closed", "unexpected eof",
	} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	var tlsError *tls.RecordHeaderError
	return errors.As(err, &tlsError)
}

func retryableResinResponse(response *http.Response) bool {
	if response == nil {
		return false
	}
	resinError := strings.ToUpper(strings.TrimSpace(response.Header.Get("X-Resin-Error")))
	return (resinError == "UPSTREAM_CONNECT_FAILED" || resinError == "NO_AVAILABLE_NODES") && response.StatusCode >= 502
}