package approvals

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStorePersistsDecisionAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	a, err := store.Create("xiaoyi", "telegram", "123", "", "Deploy production", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.Stat(filepath.Join(dir, a.ApprovalID+".json")); err != nil || got.Mode().Perm() != 0o600 {
		t.Fatalf("state permissions: info=%v err=%v", got, err)
	}
	got, changed, err := store.Decide(a.ApprovalID, StatusApproved, "42")
	if err != nil || !changed || got.Status != StatusApproved || got.Actor != "42" {
		t.Fatalf("decision=%+v changed=%t err=%v", got, changed, err)
	}
	restarted := NewStore(dir)
	loaded, err := restarted.Get(a.ApprovalID)
	if err != nil || loaded.Status != StatusApproved || loaded.Actor != "42" {
		t.Fatalf("restarted state=%+v err=%v", loaded, err)
	}
	_, changed, err = restarted.Decide(a.ApprovalID, StatusRejected, "43")
	if err != nil || changed {
		t.Fatalf("repeated decision changed=%t err=%v", changed, err)
	}
}

func TestStoreExpiresPendingApproval(t *testing.T) {
	store := NewStore(t.TempDir())
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	a, err := store.Create("xiaoyi", "feishu", "oc_x", "cli_x", "Delete records", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return now.Add(time.Minute) }
	got, changed, err := store.Decide(a.ApprovalID, StatusApproved, "ou_x")
	if err != nil || changed || got.Status != StatusExpired {
		t.Fatalf("expiry decision=%+v changed=%t err=%v", got, changed, err)
	}
}

func TestStoreSetMessageIDOnlyWhilePending(t *testing.T) {
	store := NewStore(t.TempDir())
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	a, err := store.Create("xiaoyi", "feishu", "oc_x", "cli_x", "Deploy", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetMessageID(a.ApprovalID, "om_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetMessageID(a.ApprovalID, "om_2"); err == nil {
		t.Fatal("expected second message ID to be rejected")
	}
	if _, _, err := store.Decide(a.ApprovalID, StatusApproved, "ou_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetMessageID(a.ApprovalID, "om_3"); err == nil {
		t.Fatal("expected decided approval message ID to be rejected")
	}
}
