package stats

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"prxtui/internal/model"
)

func TestParseOutboundStat(t *testing.T) {
	up, down := parseOutboundStat(json.RawMessage(`{"uplink":100,"downlink":200}`))
	if up != 100 || down != 200 {
		t.Fatalf("got %d/%d", up, down)
	}
	up, down = parseOutboundStat(json.RawMessage(`"{\"uplink\":5,\"downlink\":6}"`))
	if up != 5 || down != 6 {
		t.Fatalf("string form got %d/%d", up, down)
	}
}

func TestFormatBytes(t *testing.T) {
	if FormatBytes(512) != "512 B" {
		t.Fatalf("512 = %s", FormatBytes(512))
	}
	if FormatRate(2048) != "2.0 KB/s" {
		t.Fatalf("2048 = %s", FormatRate(2048))
	}
}

func TestPollerXray(t *testing.T) {
	round := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/debug/vars" {
			http.NotFound(w, r)
			return
		}
		round++
		if round == 1 {
			w.Write([]byte(`{"stats":{"outbound":{"proxy":{"uplink":1000,"downlink":2000},"direct":{"uplink":5,"downlink":5}}}}`))
			return
		}
		w.Write([]byte(`{"stats":{"outbound":{"proxy":{"uplink":1500,"downlink":2600},"direct":{"uplink":9,"downlink":9}}}}`))
	}))
	defer srv.Close()
	p := &Poller{core: model.CoreXray, metrics: srv.URL, client: srv.Client()}
	s1 := p.Snapshot(context.Background())
	if !s1.OK || s1.UpTotal != 1000 || s1.DownTotal != 2000 {
		t.Fatalf("first snapshot = %+v", s1)
	}
	s2 := p.Snapshot(context.Background())
	if s2.Up != 500 || s2.Down != 600 {
		t.Fatalf("delta = %+v", s2)
	}
}

func TestPollerSingBox(t *testing.T) {
	// pollSingBox 固定访问 127.0.0.1:<port>，此处直接验证 diff 逻辑。
	p := &Poller{}
	s1 := p.diff(100, 400, 1)
	s2 := p.diff(300, 900, 2)
	if s1.Up != 0 || s1.Down != 0 {
		t.Fatalf("first = %+v", s1)
	}
	if s2.Up != 200 || s2.Down != 500 || s2.Conns != 2 {
		t.Fatalf("second = %+v", s2)
	}
}
