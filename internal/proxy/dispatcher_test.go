package proxy

import (
	"context"
	"errors"
	"net"
	"testing"

	"clash2proxy/internal/model"
	"clash2proxy/internal/store"
)

type mockDialer struct {
	failIDs map[int64]bool
	dialed  []int64
}

func (m *mockDialer) DialNode(ctx context.Context, nodeID int64, host string, port uint16) (net.Conn, error) {
	m.dialed = append(m.dialed, nodeID)
	if m.failIDs[nodeID] {
		return nil, errors.New("dial timeout")
	}
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

func TestDispatcherExitIPDedupStickyAndRetry(t *testing.T) {
	st := store.NewMemoryStore(50)
	md := &mockDialer{failIDs: map[int64]bool{}}
	d := NewDispatcher(md, st)

	// Nodes 1 & 2 share ExitIP 1.1.1.1, Node 3 has ExitIP 2.2.2.2 (all US), Node 4 is JP
	nodes := []model.Node{
		{ID: 1, Name: "US-1a", Enabled: true, Alive: true, ProbedRegion: "US", ExitIP: "1.1.1.1"},
		{ID: 2, Name: "US-1b", Enabled: true, Alive: true, ProbedRegion: "US", ExitIP: "1.1.1.1"},
		{ID: 3, Name: "US-2", Enabled: true, Alive: true, ProbedRegion: "US", ExitIP: "2.2.2.2"},
		{ID: 4, Name: "JP-1", Enabled: true, Alive: true, ProbedRegion: "JP", ExitIP: "3.3.3.3"},
	}
	settings := model.DefaultSystemSettings()
	settings.MaxRetryCount = 3
	d.Reload(nodes, nil, settings)

	// 1. Rotating US should alternate between distinct ExitIPs 1.1.1.1 and 2.2.2.2
	conn1, n1, _, err := d.DialWithRetry(context.Background(), DispatchRequest{AccountID: 1, Region: "US", TargetHost: "example.com", TargetPort: 443})
	if err != nil {
		t.Fatalf("dial 1: %v", err)
	}
	conn1.Close()
	conn2, n2, _, err := d.DialWithRetry(context.Background(), DispatchRequest{AccountID: 1, Region: "US", TargetHost: "example.com", TargetPort: 443})
	if err != nil {
		t.Fatalf("dial 2: %v", err)
	}
	conn2.Close()
	if n1.ExitIP == n2.ExitIP {
		t.Fatalf("expected distinct exit IPs across consecutive rotating requests, both got %s", n1.ExitIP)
	}

	// 2. Strict region: requesting DE (nonexistent) MUST fail without cross-region fallback
	if _, _, _, err := d.DialWithRetry(context.Background(), DispatchRequest{AccountID: 1, Region: "DE", TargetHost: "example.com", TargetPort: 443}); !errors.Is(err, ErrNoAvailableNode) {
		t.Fatalf("expected ErrNoAvailableNode for DE, got %v", err)
	}

	// 3. Sticky session keeps same node
	c3, s1, _, err := d.DialWithRetry(context.Background(), DispatchRequest{AccountID: 1, Region: "US", SessionID: "job1", StickyMinutes: 5, TargetHost: "example.com", TargetPort: 443})
	if err != nil {
		t.Fatalf("sticky 1: %v", err)
	}
	c3.Close()
	c4, s2, _, err := d.DialWithRetry(context.Background(), DispatchRequest{AccountID: 1, Region: "US", SessionID: "job1", StickyMinutes: 5, TargetHost: "example.com", TargetPort: 443})
	if err != nil {
		t.Fatalf("sticky 2: %v", err)
	}
	c4.Close()
	if s1.ID != s2.ID {
		t.Fatalf("expected sticky session to reuse node %d, got %d", s1.ID, s2.ID)
	}

	// 4. Transparent retry when first chosen node fails
	md.failIDs[s1.ID] = true
	c5, s3, retries, err := d.DialWithRetry(context.Background(), DispatchRequest{AccountID: 1, Region: "US", SessionID: "job1", StickyMinutes: 5, TargetHost: "example.com", TargetPort: 443})
	if err != nil {
		t.Fatalf("expected transparent retry to succeed, got %v", err)
	}
	c5.Close()
	if s3.ID == s1.ID || retries < 1 {
		t.Fatalf("expected failover to a different US node with retries>=1, got node=%d retries=%d", s3.ID, retries)
	}

	// 5. Pool-level CF-shield exclusion: block nodes 1 & 2 in pool 10 -> pool 10 must only pick node 3
	pools := []model.NodePool{
		{ID: 10, Name: "CF Clean US", Regions: []string{"US"}, TargetProbeURL: "https://target.example.com", ExcludeCFBlocked: true},
	}
	md.failIDs = map[int64]bool{}
	d.Reload(nodes, pools, settings)
	st.SetPoolBlockedNodes(10, map[int64]string{1: "cf-mitigated", 2: "cf-mitigated"})

	for i := 0; i < 4; i++ {
		c, picked, _, err := d.DialWithRetry(context.Background(), DispatchRequest{AccountID: 1, PoolID: 10, Region: "US", TargetHost: "target.example.com", TargetPort: 443})
		if err != nil {
			t.Fatalf("pool 10 dial %d: %v", i, err)
		}
		c.Close()
		if picked.ID != 3 {
			t.Fatalf("expected pool 10 to only pick unblocked node 3, got %d", picked.ID)
		}
	}
}
