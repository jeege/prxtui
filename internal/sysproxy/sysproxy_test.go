package sysproxy

import (
	"strings"
	"testing"

	"prxtui/internal/model"
)

func TestBypass(t *testing.T) {
	cfg := &model.Config{Proxy: model.ProxyConfig{
		Exceptions:    "localhost, *.local",
		NotProxyLocal: true,
	}}
	b := Bypass(cfg)
	for _, want := range []string{"localhost", "*.local", "127.0.0.1", "::1"} {
		if !strings.Contains(b, want) {
			t.Fatalf("bypass %q missing %q", b, want)
		}
	}
	if strings.Count(b, "localhost") != 1 {
		t.Fatalf("duplicate localhost in %q", b)
	}
}

func TestSplitAddr(t *testing.T) {
	host, port, err := splitAddr("127.0.0.1:10808")
	if err != nil || host != "127.0.0.1" || port != 10808 {
		t.Fatalf("got %s %d %v", host, port, err)
	}
	if _, _, err := splitAddr("bad"); err == nil {
		t.Fatal("expected error")
	}
}
