package nettest

import (
	"context"
	"sync"
	"testing"

	"prxtui/internal/model"
)

func TestRunRealBatchWithoutCoreReportsEachProfileOnce(t *testing.T) {
	cfg := model.DefaultConfig()
	profiles := []model.Profile{
		{ID: "a", ConfigType: model.TypeVLESS, Remarks: "A", Address: "a.example.com", Port: 443, Password: "u"},
		{ID: "b", ConfigType: model.TypeVMess, Remarks: "B", Address: "b.example.com", Port: 443, Password: "u"},
		{ID: "bad", ConfigType: model.TypeVLESS, Remarks: "bad", Address: "", Port: 0},
	}
	var mu sync.Mutex
	counts := map[string]int{}
	errs := map[string]error{}
	RunRealBatch(context.Background(), cfg, t.TempDir(), profiles, func(r Result) {
		mu.Lock()
		defer mu.Unlock()
		counts[r.ProfileID]++
		errs[r.ProfileID] = r.Err
	})
	for _, p := range profiles {
		if counts[p.ID] != 1 {
			t.Fatalf("profile %s callback count = %d, want 1", p.ID, counts[p.ID])
		}
		if errs[p.ID] == nil {
			t.Fatalf("profile %s should fail without core binary", p.ID)
		}
	}
}
