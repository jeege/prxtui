package core

import (
	"encoding/json"
	"strings"
	"testing"

	"prxtui/internal/model"
)

func TestBuildXrayProbeConfig(t *testing.T) {
	cfg := model.DefaultConfig()
	targets := []ProbeTarget{
		{Profile: model.Profile{ID: "a", ConfigType: model.TypeVMess, Remarks: "A", Address: "a.example.com", Port: 443, Password: "u"}, Port: 20001},
		{Profile: model.Profile{ID: "b", ConfigType: model.TypeShadowsocks, Remarks: "B", Address: "b.example.com", Port: 8388, Password: "p", Proto: model.ProtocolExtra{SsMethod: "aes-128-gcm"}}, Port: 20002},
	}
	data, err := BuildProbeConfig(cfg, model.CoreXray, targets)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"dns", "stats", "metrics", "policy"} {
		if _, ok := root[key]; ok {
			t.Fatalf("probe config should not contain %s", key)
		}
	}
	inbounds := root["inbounds"].([]any)
	if len(inbounds) != 2 {
		t.Fatalf("inbounds = %d, want 2", len(inbounds))
	}
	first := inbounds[0].(map[string]any)
	if first["protocol"] != "socks" || first["tag"] != "in-0" || first["port"].(float64) != 20001 {
		t.Fatalf("unexpected first inbound: %+v", first)
	}
	routing := root["routing"].(map[string]any)
	rules := routing["rules"].([]any)
	if len(rules) != 2 {
		t.Fatalf("rules = %d, want 2", len(rules))
	}
	rule := rules[1].(map[string]any)
	if rule["outboundTag"] != "out-1" {
		t.Fatalf("rule = %+v", rule)
	}
	raw := string(data)
	if !strings.Contains(raw, `"out-0"`) || !strings.Contains(raw, `"out-1"`) {
		t.Fatalf("missing outbound tags: %s", raw)
	}
}

func TestBuildSingBoxProbeConfig(t *testing.T) {
	cfg := model.DefaultConfig()
	targets := []ProbeTarget{
		{Profile: model.Profile{ID: "a", ConfigType: model.TypeVLESS, Remarks: "A", Address: "a.example.com", Port: 443, Password: "u"}, Port: 20001},
	}
	data, err := BuildProbeConfig(cfg, model.CoreSingBox, targets)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"dns", "experimental"} {
		if _, ok := root[key]; ok {
			t.Fatalf("probe config should not contain %s", key)
		}
	}
	inbounds := root["inbounds"].([]any)
	if len(inbounds) != 1 {
		t.Fatalf("inbounds = %d, want 1", len(inbounds))
	}
	first := inbounds[0].(map[string]any)
	if first["type"] != "mixed" || first["listen_port"].(float64) != 20001 {
		t.Fatalf("unexpected inbound: %+v", first)
	}
	route := root["route"].(map[string]any)
	rules := route["rules"].([]any)
	if len(rules) != 1 {
		t.Fatalf("rules = %d, want 1", len(rules))
	}
	rule := rules[0].(map[string]any)
	if rule["outbound"] != "out-0" {
		t.Fatalf("rule = %+v", rule)
	}
}

func TestBuildProbeConfigRejectsEmpty(t *testing.T) {
	if _, err := BuildProbeConfig(model.DefaultConfig(), model.CoreXray, nil); err == nil {
		t.Fatal("expected error for empty targets")
	}
}
