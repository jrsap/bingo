package bingo

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeUpstash struct {
	mu       sync.Mutex
	value    string
	hasValue bool
	failSet  bool
	commands [][]string
}

func (f *fakeUpstash) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Authorization") != "Bearer test-token" {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "unauthorized"})
		return
	}
	var command []string
	if err := json.NewDecoder(r.Body).Decode(&command); err != nil || len(command) < 2 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.commands = append(f.commands, append([]string(nil), command...))
	w.Header().Set("Content-Type", "application/json")

	switch command[0] {
	case "GET":
		if command[1] != upstashSnapshotKey {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !f.hasValue {
			_ = json.NewEncoder(w).Encode(map[string]any{"result": nil})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": f.value})
	case "SET":
		if len(command) != 3 || command[1] != upstashSnapshotKey {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if f.failSet {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		f.value = command[2]
		f.hasValue = true
		_ = json.NewEncoder(w).Encode(map[string]string{"result": "OK"})
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func (f *fakeUpstash) setFailSet(fail bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failSet = fail
}

func (f *fakeUpstash) setValue(value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.value = value
	f.hasValue = true
}

func (f *fakeUpstash) Commands() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	commands := make([][]string, len(f.commands))
	for i, command := range f.commands {
		commands[i] = append([]string(nil), command...)
	}
	return commands
}

func TestUpstashStorePersistsAcrossRestarts(t *testing.T) {
	fake := &fakeUpstash{}
	service := httptest.NewServer(fake)
	defer service.Close()

	store, err := NewUpstashStore(service.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	card, err := store.Create("Remote game", 3, makeItems(8))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetChecked(card.ID, 0, true); err != nil {
		t.Fatal(err)
	}

	reloaded, err := NewUpstashStore(service.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := reloaded.Get(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Version != 2 || !persisted.Squares[0].Checked {
		t.Fatalf("unexpected reloaded card: %+v", persisted)
	}

	if _, err := reloaded.Reset(card.ID); err != nil {
		t.Fatal(err)
	}
	reloadedAgain, err := NewUpstashStore(service.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	reset, err := reloadedAgain.Get(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reset.Version != 3 || reset.Squares[0].Checked || !reset.Squares[4].Checked {
		t.Fatalf("unexpected reset card after reload: %+v", reset)
	}

	commands := fake.Commands()
	expected := []string{"GET", "SET", "SET", "GET", "SET", "GET"}
	if len(commands) != len(expected) {
		t.Fatalf("expected %d commands, got %d", len(expected), len(commands))
	}
	for i, name := range expected {
		if commands[i][0] != name {
			t.Fatalf("command %d was %s, expected %s", i, commands[i][0], name)
		}
	}
}

func TestUpstashStoreRollsBackFailedRemoteSave(t *testing.T) {
	fake := &fakeUpstash{}
	service := httptest.NewServer(fake)
	defer service.Close()

	store, err := NewUpstashStore(service.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	card, err := store.Create("Remote game", 3, makeItems(8))
	if err != nil {
		t.Fatal(err)
	}
	fake.setFailSet(true)
	if _, err := store.SetChecked(card.ID, 0, true); err == nil {
		t.Fatal("expected the remote save to fail")
	}
	fetched, err := store.Get(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fetched.Version != 1 || fetched.Squares[0].Checked {
		t.Fatal("failed remote save was not rolled back")
	}

	fake.setFailSet(false)
	reloaded, err := NewUpstashStore(service.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := reloaded.Get(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Version != 1 || persisted.Squares[0].Checked {
		t.Fatal("failed mutation reached remote storage")
	}
}

func TestUpstashStoreRejectsInvalidConfiguration(t *testing.T) {
	tests := []struct {
		name     string
		endpoint string
		token    string
	}{
		{name: "missing values"},
		{name: "missing token", endpoint: "https://example.com"},
		{name: "missing endpoint", token: "test-token"},
		{name: "insecure remote endpoint", endpoint: "http://example.com", token: "test-token"},
		{name: "unsupported scheme", endpoint: "ftp://127.0.0.1", token: "test-token"},
		{name: "credentials in URL", endpoint: "https://user@example.com", token: "test-token"},
		{name: "query in URL", endpoint: "https://example.com/?key=value", token: "test-token"},
		{name: "invalid URL", endpoint: "://bad", token: "test-token"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := newUpstashSnapshotStore(test.endpoint, test.token); err == nil {
				t.Fatal("expected configuration to be rejected")
			}
		})
	}
}

func TestUpstashStoreHandlesRemoteErrors(t *testing.T) {
	t.Run("authentication", func(t *testing.T) {
		fake := &fakeUpstash{}
		service := httptest.NewServer(fake)
		defer service.Close()
		_, err := NewUpstashStore(service.URL, "wrong-token")
		if err == nil {
			t.Fatal("expected authentication to fail")
		}
		if strings.Contains(err.Error(), "wrong-token") {
			t.Fatal("error leaked the token")
		}
	})

	t.Run("invalid snapshot", func(t *testing.T) {
		fake := &fakeUpstash{}
		fake.setValue("not-json")
		service := httptest.NewServer(fake)
		defer service.Close()
		if _, err := NewUpstashStore(service.URL, "test-token"); err == nil || !strings.Contains(err.Error(), "decode Upstash store") {
			t.Fatalf("expected a snapshot decoding error, got %v", err)
		}
	})
}

func TestUpstashCommandFormat(t *testing.T) {
	fake := &fakeUpstash{}
	service := httptest.NewServer(fake)
	defer service.Close()
	store, err := NewUpstashStore(service.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create("Remote game", 3, makeItems(8)); err != nil {
		t.Fatal(err)
	}
	commands := fake.Commands()
	if len(commands) != 2 {
		t.Fatalf("expected GET and SET, got %s", fmt.Sprint(commands))
	}
	if commands[1][0] != "SET" || commands[1][1] != upstashSnapshotKey || !strings.Contains(commands[1][2], `"cards"`) {
		t.Fatalf("unexpected SET command: %q", commands[1])
	}
}
