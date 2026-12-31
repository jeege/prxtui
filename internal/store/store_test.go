package store

import (
	"testing"

	"prxtui/internal/model"
)

func TestOpenInitAndPersistence(t *testing.T) {
	home := t.TempDir()
	s, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if s.Config == nil || len(s.Routings) != 3 {
		t.Fatalf("default init failed: cfg=%v routings=%d", s.Config, len(s.Routings))
	}
	if model.ActiveRouting(s.Routings) == nil || !model.ActiveRouting(s.Routings).IsActive {
		t.Fatal("expected active routing")
	}
	p := s.AddProfile(model.Profile{
		ConfigType: model.TypeVLESS, Remarks: "node1", Address: "a.example.com", Port: 443, Password: "uuid",
	})
	if s.Config.IndexID != p.ID {
		t.Fatal("first profile should become active")
	}
	if err := s.SaveAll(); err != nil {
		t.Fatal(err)
	}
	// 重新打开验证持久化。
	s2, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.Profiles) != 1 || s2.Profiles[0].Remarks != "node1" || s2.Config.IndexID != p.ID {
		t.Fatalf("reload mismatch: %+v", s2.Profiles)
	}
}

func TestSubProfileRemoval(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sub := model.Subscription{ID: "sub1", Remarks: "s", URL: "https://example.com", Enabled: true}
	s.Subs = append(s.Subs, sub)
	s.AddProfile(model.Profile{ConfigType: model.TypeTrojan, Address: "a.example.com", Port: 443, Password: "p", SubID: "sub1", IsSub: true})
	s.AddProfile(model.Profile{ConfigType: model.TypeTrojan, Address: "b.example.com", Port: 443, Password: "p", SubID: "sub1", IsSub: true})
	s.AddProfile(model.Profile{ConfigType: model.TypeTrojan, Address: "c.example.com", Port: 443, Password: "p"})
	if s.SubProfileCount("sub1") != 2 {
		t.Fatalf("count = %d", s.SubProfileCount("sub1"))
	}
	s.Config.IndexID = s.Profiles[1].ID
	if removed := s.RemoveProfilesBySub("sub1"); removed != 2 {
		t.Fatalf("removed = %d", removed)
	}
	if len(s.Profiles) != 1 || s.Profiles[0].Address != "c.example.com" {
		t.Fatalf("profiles after remove: %+v", s.Profiles)
	}
	if s.Config.IndexID != s.Profiles[0].ID {
		t.Fatal("active profile should fall back to remaining profile")
	}
}

func TestBackupRestore(t *testing.T) {
	home := t.TempDir()
	s, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	s.AddProfile(model.Profile{ConfigType: model.TypeVMess, Remarks: "before", Address: "a.example.com", Port: 443, Password: "id"})
	if err := s.SaveAll(); err != nil {
		t.Fatal(err)
	}
	res, err := s.Backup()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.ListBackups()) != 1 {
		t.Fatal("backup not listed")
	}
	// 修改数据后恢复
	s.Profiles = nil
	s.Config.IndexID = ""
	if err := s.SaveAll(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(res.Path); err != nil {
		t.Fatal(err)
	}
	if len(s.Profiles) != 1 || s.Profiles[0].Remarks != "before" {
		t.Fatalf("restore mismatch: %+v", s.Profiles)
	}
}

func TestRemoveDuplicateProfiles(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// 活跃节点是后出现的重复项，应保留活跃节点并移除先出现的副本。
	s.Profiles = []model.Profile{
		{ID: "keep", ConfigType: model.TypeVLESS, Remarks: "keep", Address: "a.example.com", Port: 443, Password: "u"},
		{ID: "active-dup", ConfigType: model.TypeVLESS, Remarks: "active", Address: "a.example.com", Port: 443, Password: "u", Delay: 66},
		{ID: "other", ConfigType: model.TypeVLESS, Remarks: "other", Address: "b.example.com", Port: 443, Password: "u"},
		{ID: "other-dup", ConfigType: model.TypeVLESS, Remarks: "other-dup", Address: "b.example.com", Port: 443, Password: "u", Delay: 88},
	}
	s.Config.IndexID = "active-dup"
	if n := s.DuplicateProfileCount(); n != 2 {
		t.Fatalf("duplicate count = %d, want 2", n)
	}
	if n := s.RemoveDuplicateProfiles(); n != 2 {
		t.Fatalf("removed = %d, want 2", n)
	}
	if len(s.Profiles) != 2 {
		t.Fatalf("profiles = %+v", s.Profiles)
	}
	if s.Profiles[0].ID != "active-dup" || s.Profiles[0].Delay != 66 {
		t.Fatalf("active profile not kept: %+v", s.Profiles[0])
	}
	if s.Profiles[1].ID != "other" || s.Profiles[1].Delay != 88 {
		t.Fatalf("duplicate delay not merged: %+v", s.Profiles[1])
	}
	if s.Config.IndexID != "active-dup" || s.ActiveProfile() == nil {
		t.Fatalf("active profile broken: %q", s.Config.IndexID)
	}
	if n := s.DuplicateProfileCount(); n != 0 {
		t.Fatalf("duplicate count after cleanup = %d", n)
	}
}

func TestRemoveInvalidProfiles(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Profiles = []model.Profile{
		{ID: "bad-port", ConfigType: model.TypeVLESS, Remarks: "bad-port", Address: "a.example.com", Port: 0, Password: "u"},
		{ID: "good", ConfigType: model.TypeVLESS, Remarks: "good", Address: "b.example.com", Port: 443, Password: "u"},
		{ID: "bad-proto", ConfigType: "hysteria", Remarks: "bad-proto", Address: "c.example.com", Port: 443, Password: "u"},
		{ID: "bad-auth", ConfigType: model.TypeVLESS, Remarks: "bad-auth", Address: "d.example.com", Port: 443},
		{ID: "failed-delay", ConfigType: model.TypeVLESS, Remarks: "failed-delay", Address: "e.example.com", Port: 443, Password: "u", Delay: model.DelayFailed},
	}
	s.Config.IndexID = "bad-port"
	if n := s.InvalidProfileCount(); n != 4 {
		t.Fatalf("invalid count = %d, want 4", n)
	}
	if n := s.RemoveInvalidProfiles(); n != 4 {
		t.Fatalf("removed = %d, want 4", n)
	}
	if len(s.Profiles) != 1 || s.Profiles[0].ID != "good" {
		t.Fatalf("profiles = %+v", s.Profiles)
	}
	if s.Config.IndexID != "good" || s.ActiveProfile() == nil {
		t.Fatalf("active profile should fall back to good: %q", s.Config.IndexID)
	}
	if n := s.InvalidProfileCount(); n != 0 {
		t.Fatalf("invalid count after cleanup = %d", n)
	}
}
