package sbox

// Multi-port sing-box runtime adapted from easy-proxies boxmgr multi-port mode (MIT).
// Source: https://github.com/daimon3332/easy-proxies (fork of jasonwong1991/easy_proxies)
//
// One mixed inbound per node on 127.0.0.1:<port>, routed to that node's outbound.
// Egress still consumes plain http://export-host:port URLs.

import (
	"context"
	"fmt"
	"log"
	"net/netip"
	"strings"
	"sync"

	box "github.com/sagernet/sing-box"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

// NodeSpec describes one pool member to expose on a local mixed port.
type NodeSpec struct {
	Tag  string
	Port uint16
	URI  string
}

// Runtime owns a single multi-port sing-box instance for the built-in proxy pool.
type Runtime struct {
	mu       sync.RWMutex
	instance *box.Box
	ports    map[uint16]struct{}
	skipCert bool
	// root is the long-lived base context for the sing-box instance. It MUST
	// NOT be derived from request contexts: sing-box shuts the whole instance
	// down when its root context is cancelled, which would silently kill every
	// pool listener after the triggering HTTP request returns.
	root context.Context
}

// NewRuntime creates an empty runtime. Call Restart to load nodes.
func NewRuntime(skipCertVerify bool) *Runtime {
	return &Runtime{
		ports:    make(map[uint16]struct{}),
		skipCert: skipCertVerify,
		root:     context.Background(),
	}
}

// Listening reports whether the given local port is currently served by sing-box.
func (r *Runtime) Listening(port uint16) bool {
	if r == nil || port == 0 {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.ports[port]
	return ok
}

// Close shuts down the active sing-box instance.
func (r *Runtime) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closeLocked()
}

func (r *Runtime) closeLocked() error {
	var err error
	if r.instance != nil {
		err = r.instance.Close()
		r.instance = nil
	}
	r.ports = make(map[uint16]struct{})
	return err
}

// Restart rebuilds the multi-port sing-box instance from the given node specs.
// The ctx argument is best-effort (e.g. build deadlines); the sing-box instance
// itself always runs on the runtime's own long-lived root context so it survives
// the caller's ctx (request/app) going away.
// An empty node list closes any existing instance without error.
func (r *Runtime) Restart(ctx context.Context, nodes []NodeSpec) error {
	if r == nil {
		return fmt.Errorf("sbox runtime is nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	// Always tear down the previous instance first so ports are released.
	_ = r.closeLocked()

	if len(nodes) == 0 {
		return nil
	}

	opts, ports, err := buildMultiPortOptions(nodes, r.skipCert)
	if err != nil {
		return err
	}
	if len(opts.Inbounds) == 0 {
		return nil
	}

	instance, err := box.New(box.Options{
		Context: include.Context(r.root),
		Options: opts,
	})
	if err != nil {
		return fmt.Errorf("create multi-port sing-box: %w", err)
	}
	if err := instance.Start(); err != nil {
		_ = instance.Close()
		return fmt.Errorf("start multi-port sing-box: %w", err)
	}

	r.instance = instance
	r.ports = ports
	return nil
}

func buildMultiPortOptions(nodes []NodeSpec, skipCert bool) (option.Options, map[uint16]struct{}, error) {
	addr := badoption.Addr(netip.AddrFrom4([4]byte{127, 0, 0, 1}))
	outbounds := make([]option.Outbound, 0, len(nodes)+1)
	inbounds := make([]option.Inbound, 0, len(nodes))
	rules := make([]option.Rule, 0, len(nodes))
	ports := make(map[uint16]struct{}, len(nodes))
	usedTags := make(map[string]int, len(nodes))

	outbounds = append(outbounds, option.Outbound{
		Type: C.TypeDirect,
		Tag:  "direct",
	})

	for i, node := range nodes {
		if node.Port == 0 || strings.TrimSpace(node.URI) == "" {
			continue
		}
		tag := strings.TrimSpace(node.Tag)
		if tag == "" {
			tag = fmt.Sprintf("node-%d", i+1)
		}
		tag = sanitizeTag(tag)
		if tag == "" {
			tag = fmt.Sprintf("node-%d", i+1)
		}
		if n := usedTags[tag]; n > 0 {
			usedTags[tag] = n + 1
			tag = fmt.Sprintf("%s-%d", tag, n+1)
		} else {
			usedTags[tag] = 1
		}

		ob, err := buildNodeOutbound(tag, node.URI, skipCert)
		if err != nil {
			log.Printf("proxy_pool: skip outbound %q (port %d): %v", tag, node.Port, err)
			continue
		}
		outbounds = append(outbounds, ob)

		inboundTag := fmt.Sprintf("in-%s", tag)
		inbounds = append(inbounds, option.Inbound{
			Type: C.TypeMixed,
			Tag:  inboundTag,
			Options: &option.HTTPMixedInboundOptions{
				ListenOptions: option.ListenOptions{
					Listen:     &addr,
					ListenPort: node.Port,
				},
			},
		})
		rules = append(rules, option.Rule{
			Type: C.RuleTypeDefault,
			DefaultOptions: option.DefaultRule{
				RawDefaultRule: option.RawDefaultRule{
					Inbound: badoption.Listable[string]{inboundTag},
				},
				RuleAction: option.RuleAction{
					Action: C.RuleActionTypeRoute,
					RouteOptions: option.RouteActionOptions{
						Outbound: tag,
					},
				},
			},
		})
		ports[node.Port] = struct{}{}
	}

	if len(inbounds) == 0 {
		return option.Options{}, nil, nil
	}

	opts := option.Options{
		Log:       &option.LogOptions{Level: "error"},
		Inbounds:  inbounds,
		Outbounds: outbounds,
		Route: &option.RouteOptions{
			Rules: rules,
			Final: "direct",
		},
	}
	return opts, ports, nil
}
