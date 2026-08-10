package proxypool

import (
	"context"
	"fmt"
	"strings"

	"github.com/chenyme/grok2api/backend/internal/application/proxypool/sbox"
)

// RestartListeners rebuilds the embedded multi-port sing-box instance so each
// healthy pool node is reachable as http://127.0.0.1:<port> (mixed inbound).
func (s *Service) RestartListeners(ctx context.Context) error {
	nodes, err := s.ListValidNodes(ctx)
	if err != nil {
		return err
	}

	specs := make([]sbox.NodeSpec, 0, len(nodes))
	for _, node := range nodes {
		if node.Port == 0 {
			continue
		}
		proxyURL, decErr := s.cipher.Decrypt(node.ProxyURL)
		if decErr != nil || strings.TrimSpace(proxyURL) == "" {
			continue
		}
		tag := strings.TrimSpace(node.Name)
		if tag == "" {
			tag = fmt.Sprintf("p%d", node.Port)
		}
		specs = append(specs, sbox.NodeSpec{
			Tag:  tag,
			Port: node.Port,
			URI:  proxyURL,
		})
	}

	s.mu.Lock()
	if s.runtime == nil {
		s.runtime = sbox.NewRuntime(false)
	}
	rt := s.runtime
	s.mu.Unlock()

	return rt.Restart(ctx, specs)
}
