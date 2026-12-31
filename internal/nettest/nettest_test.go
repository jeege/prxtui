package nettest

import (
	"context"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"prxtui/internal/model"
)

func TestTcpLatencyAndBatch(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("listen failed: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	p := model.Profile{ID: "p1", Address: "127.0.0.1", Port: addr.Port, ConfigType: model.TypeSocks}
	ms, err := TcpLatency(context.Background(), &p, time.Second)
	if err != nil || ms <= 0 {
		t.Fatalf("latency = %d, err = %v", ms, err)
	}
	cfg := model.DefaultConfig()
	cfg.SpeedTest.Concurrency = 1
	var results []Result
	profiles := []model.Profile{
		{ID: "a", Address: "127.0.0.1", Port: addr.Port},
		{ID: "b", Address: "127.0.0.1", Port: addr.Port},
	}
	RunBatch(context.Background(), cfg, profiles, func(r Result) { results = append(results, r) })
	if len(results) != 2 {
		t.Fatalf("results = %d", len(results))
	}
	for _, r := range results {
		if r.Err != nil || r.LatencyMs <= 0 {
			t.Fatalf("unexpected batch result: %+v", r)
		}
	}
}

func TestRunBatchCallbackWhenContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cfg := model.DefaultConfig()
	cfg.SpeedTest.Concurrency = 1
	profiles := make([]model.Profile, 50)
	for i := range profiles {
		profiles[i] = model.Profile{ID: fmt.Sprint(i), Address: "127.0.0.1", Port: 1}
	}
	var mu sync.Mutex
	got := map[string]bool{}
	RunBatch(ctx, cfg, profiles, func(r Result) {
		mu.Lock()
		got[r.ProfileID] = true
		mu.Unlock()
	})
	if len(got) != len(profiles) {
		t.Fatalf("callbacks = %d, want %d", len(got), len(profiles))
	}
}
