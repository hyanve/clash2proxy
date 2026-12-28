package store

import (
	"testing"
	"time"

	"clash2proxy/internal/model"
)

func TestMemoryStoreCoreOperations(t *testing.T) {
	s := NewMemoryStore(3)

	// Sticky session TTL
	s.SetStickyNode("u1:US:s1", 42, 50*time.Millisecond)
	if id, ok := s.GetStickyNode("u1:US:s1"); !ok || id != 42 {
		t.Fatalf("expected sticky node 42, got %d (%v)", id, ok)
	}
	time.Sleep(70 * time.Millisecond)
	if _, ok := s.GetStickyNode("u1:US:s1"); ok {
		t.Fatalf("expected sticky session to expire")
	}

	// Concurrency limit
	if !s.TryAcquireConn(1, 1) {
		t.Fatalf("first conn should succeed")
	}
	if s.TryAcquireConn(1, 1) {
		t.Fatalf("second conn should be rejected by limit")
	}
	s.ReleaseConn(1)
	if !s.TryAcquireConn(1, 1) {
		t.Fatalf("conn after release should succeed")
	}

	// Traffic drain
	s.AddAccountTraffic(1, 1024)
	s.AddAccountTraffic(1, 512)
	drained := s.DrainAccountTraffic()
	if drained[1] != 1536 {
		t.Fatalf("expected 1536 bytes, got %d", drained[1])
	}
	if s.GetAccountPendingTraffic(1) != 0 {
		t.Fatalf("expected pending traffic reset to 0")
	}

	// Circuit breaker
	tripped, _ := s.RecordNodeFailure(7, 2, 100*time.Millisecond)
	if tripped || s.IsNodeInCooldown(7) {
		t.Fatalf("should not trip on 1st failure")
	}
	tripped, _ = s.RecordNodeFailure(7, 2, 100*time.Millisecond)
	if !tripped || !s.IsNodeInCooldown(7) {
		t.Fatalf("should trip on 2nd failure")
	}
	s.RecordNodeSuccess(7)
	if s.IsNodeInCooldown(7) {
		t.Fatalf("should clear cooldown on success")
	}

	// Ring buffer logs
	for i := 1; i <= 5; i++ {
		s.PushAccessLog(model.AccessLog{Target: "t"})
	}
	logs := s.ListAccessLogs(10)
	if len(logs) != 3 || logs[0].ID != 5 || logs[2].ID != 3 {
		t.Fatalf("unexpected ring buffer order: %+v", logs)
	}

	// Real-time speed & request rate sampling
	s.AddLiveTraffic(2048, 8192)
	s.IncLiveRequest()
	s.IncLiveRequest()
	s.SampleRealtime()
	rt := s.GetRealtimeTraffic()
	if rt.TxRateBps != 2048 || rt.RxRateBps != 8192 || rt.RequestsPerMin != 2 {
		t.Fatalf("unexpected realtime traffic snapshot: %+v", rt)
	}
	if len(rt.History) != realtimeHistoryCap {
		t.Fatalf("expected padded history len %d, got %d", realtimeHistoryCap, len(rt.History))
	}

	// 3-hop active connection + recent flow aggregation + Geo backfill
	cid := s.RegisterActiveConn(ActiveConnInfo{
		Protocol:     "https",
		AccountName:  "u1",
		Target:       "api.example.test:443",
		TargetHost:   "api.example.test",
		TargetRegion: "OTHER",
		NodeID:       10,
		NodeName:     "JP-01",
		ExitRegion:   "JP",
		ExitIP:       "203.0.113.10",
	})
	s.UpdateActiveConnBytes(cid, 500, 1500)
	s.BackfillTargetRegion("api.example.test", "US")

	snap := s.GetTrafficMapSnapshot("CN", 5*time.Minute)
	if len(snap.ActiveList) != 1 || snap.ActiveList[0].TargetRegion != "US" || snap.ActiveList[0].RxBytes != 1500 {
		t.Fatalf("unexpected active list after backfill: %+v", snap.ActiveList)
	}
	if len(snap.Flows) != 1 || snap.Flows[0].OriginRegion != "CN" || snap.Flows[0].ExitRegion != "JP" || snap.Flows[0].TargetRegion != "US" || snap.Flows[0].ActiveConns != 1 {
		t.Fatalf("unexpected active 3-hop flow: %+v", snap.Flows)
	}

	s.UnregisterActiveConn(cid)
	snapAfter := s.GetTrafficMapSnapshot("CN", 5*time.Minute)
	if len(snapAfter.ActiveList) != 0 || len(snapAfter.Flows) != 1 || snapAfter.Flows[0].Requests != 1 || snapAfter.Flows[0].RxBytes != 1500 {
		t.Fatalf("unexpected recent 3-hop flow after close: %+v", snapAfter)
	}
}
