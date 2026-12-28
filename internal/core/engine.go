package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"sync"

	"github.com/metacubex/mihomo/adapter"
	C "github.com/metacubex/mihomo/constant"

	"clash2proxy/internal/model"
)

// Dialer abstracts dialing a target host:port through a specific node ID.
type Dialer interface {
	DialNode(ctx context.Context, nodeID int64, host string, port uint16) (net.Conn, error)
}

// MihomoEngine manages live Mihomo Outbound Adapters keyed by node ID.
type MihomoEngine struct {
	mu      sync.RWMutex
	proxies map[int64]C.Proxy
	configs map[int64]string // cached rawConfig to avoid unnecessary rebuilds
}

func NewMihomoEngine() *MihomoEngine {
	return &MihomoEngine{
		proxies: make(map[int64]C.Proxy),
		configs: make(map[int64]string),
	}
}

// SyncNodes reconciles active Mihomo proxy adapters with the current node list.
func (e *MihomoEngine) SyncNodes(nodes []model.Node) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	keep := make(map[int64]struct{}, len(nodes))
	for _, n := range nodes {
		if !n.Enabled {
			continue
		}
		keep[n.ID] = struct{}{}
		if oldCfg, ok := e.configs[n.ID]; ok && oldCfg == n.RawConfig {
			continue
		}
		var mapping map[string]any
		if err := json.Unmarshal([]byte(n.RawConfig), &mapping); err != nil {
			continue
		}
		p, err := adapter.ParseProxy(mapping)
		if err != nil {
			continue
		}
		if old, exists := e.proxies[n.ID]; exists {
			_ = old.Close()
		}
		e.proxies[n.ID] = p
		e.configs[n.ID] = n.RawConfig
	}

	for id, p := range e.proxies {
		if _, ok := keep[id]; !ok {
			_ = p.Close()
			delete(e.proxies, id)
			delete(e.configs, id)
		}
	}
	return nil
}

// GetProxy returns the live Mihomo proxy adapter for a node ID.
func (e *MihomoEngine) GetProxy(nodeID int64) (C.Proxy, bool) {
	e.mu.RLock()
	p, ok := e.proxies[nodeID]
	e.mu.RUnlock()
	return p, ok
}

// AdapterCount returns the number of currently loaded Mihomo outbound adapters.
func (e *MihomoEngine) AdapterCount() int {
	e.mu.RLock()
	n := len(e.proxies)
	e.mu.RUnlock()
	return n
}

// DialNode establishes a TCP connection to host:port via the specified node's Mihomo adapter.
func (e *MihomoEngine) DialNode(ctx context.Context, nodeID int64, host string, port uint16) (net.Conn, error) {
	p, ok := e.GetProxy(nodeID)
	if !ok {
		return nil, fmt.Errorf("node %d adapter not loaded", nodeID)
	}
	meta := BuildMetadata(host, port)
	return p.DialContext(ctx, meta)
}

func BuildMetadata(host string, port uint16) *C.Metadata {
	meta := &C.Metadata{
		NetWork: C.TCP,
		Type:    C.HTTP,
		DstPort: port,
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		meta.DstIP = ip
	} else {
		meta.Host = host
	}
	return meta
}

func SplitHostPortUint16(addr string) (string, uint16, error) {
	h, pStr, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, err
	}
	p, err := strconv.ParseUint(pStr, 10, 16)
	if err != nil {
		return "", 0, err
	}
	return h, uint16(p), nil
}

func (e *MihomoEngine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for id, p := range e.proxies {
		_ = p.Close()
		delete(e.proxies, id)
		delete(e.configs, id)
	}
}
