package server

import (
	"path/filepath"
	"testing"

	"github.com/p4gefau1t/trojan-go/common"
	shared "github.com/p4gefau1t/trojan-go/webui/internal"
)

func newTestStore(t *testing.T) (*Store, func()) {
	t.Helper()
	db, err := shared.OpenDB(filepath.Join(t.TempDir(), "server.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shared.InitServerDB(db); err != nil {
		db.Close()
		t.Fatal(err)
	}
	store := &Store{db: db}
	return store, func() { db.Close() }
}

func TestUpdateClientPassword(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()

	alice, _, err := store.CreateClient(shared.ClientInput{Username: "alice", Password: "old-password", Quota: -1})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := store.CreateClient(shared.ClientInput{Username: "bob", Password: "bob-password", Quota: -1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("UPDATE users SET download=100,upload=200 WHERE password=?", alice.Hash); err != nil {
		t.Fatal(err)
	}

	newHash, err := store.UpdateClient(alice.Hash, shared.ClientInput{Username: "alice", Password: "new-password", Quota: 1024})
	if err != nil {
		t.Fatal(err)
	}
	wantHash := common.SHA224String("new-password")
	if newHash != wantHash {
		t.Fatalf("new hash = %q, want %q", newHash, wantHash)
	}
	var oldUsers, oldClients, newUsers, newClients int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM users WHERE password=?", alice.Hash).Scan(&oldUsers); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow("SELECT COUNT(*) FROM web_clients WHERE hash=?", alice.Hash).Scan(&oldClients); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow("SELECT COUNT(*) FROM users WHERE password=?", newHash).Scan(&newUsers); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow("SELECT COUNT(*) FROM web_clients WHERE hash=?", newHash).Scan(&newClients); err != nil {
		t.Fatal(err)
	}
	if oldUsers != 0 || oldClients != 0 || newUsers != 1 || newClients != 1 {
		t.Fatalf("rows after update: old users=%d old clients=%d new users=%d new clients=%d", oldUsers, oldClients, newUsers, newClients)
	}
	clients, err := store.Clients()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range clients {
		if c.Hash == newHash {
			found = true
			if c.Username != "alice" || c.Quota != 1024 || c.Download != 100 || c.Upload != 200 {
				t.Fatalf("updated client = %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("updated client not found")
	}

	sameHash, err := store.UpdateClient(newHash, shared.ClientInput{Username: "alice", Password: "  ", Quota: -1})
	if err != nil {
		t.Fatal(err)
	}
	if sameHash != newHash {
		t.Fatalf("blank password changed hash to %q", sameHash)
	}

	if _, err := store.UpdateClient(newHash, shared.ClientInput{Username: "alice", Password: "bob-password", Quota: -1}); err == nil {
		t.Fatal("expected duplicate password error")
	}
	if _, _, err := store.CreateClient(shared.ClientInput{Username: "carol", Password: "bob-password", Quota: -1}); err == nil {
		t.Fatal("expected duplicate password error on create")
	}
	if _, err := store.UpdateClient(bob.Hash, shared.ClientInput{Username: "bob", Password: "bob-password", Quota: -1}); err != nil {
		t.Fatalf("keeping own password should succeed: %v", err)
	}
}
