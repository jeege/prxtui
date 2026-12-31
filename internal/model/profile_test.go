package model

import "testing"

func TestConfigKey(t *testing.T) {
	a := Profile{
		ID: "1", ConfigType: TypeVLESS, Remarks: "A", Address: "Example.com", Port: 443,
		Password: "u", Network: "tcp", Sni: "sni.example.com", Delay: 100, SubID: "s1", IsSub: true, CreatedAt: 1,
	}
	b := Profile{
		ID: "2", ConfigType: TypeVLESS, Remarks: "B", Address: " example.com ", Port: 443,
		Password: "u", Network: "raw", Sni: "sni.example.com",
	}
	if a.ConfigKey() != b.ConfigKey() {
		t.Fatalf("config keys should match:\n%s\n%s", a.ConfigKey(), b.ConfigKey())
	}
	c := b
	c.Transport.Path = "/ws"
	if a.ConfigKey() == c.ConfigKey() {
		t.Fatal("different transport path should not match")
	}
	d := b
	d.Password = "other"
	if a.ConfigKey() == d.ConfigKey() {
		t.Fatal("different password should not match")
	}
}

func TestSortProfilesByDelay(t *testing.T) {
	profiles := []Profile{
		{ID: "untested1", Delay: 0},
		{ID: "slow", Delay: 200},
		{ID: "failed", Delay: DelayFailed},
		{ID: "fast", Delay: 50},
		{ID: "untested2", Delay: 0},
		{ID: "mid", Delay: 120},
	}
	got := SortProfilesByDelay(profiles)
	want := []string{"fast", "mid", "slow", "untested1", "untested2", "failed"}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("index %d = %s, want %s (order: %+v)", i, got[i].ID, id, got)
		}
	}
	if profiles[0].ID != "untested1" {
		t.Fatal("input slice should not be modified")
	}
}
