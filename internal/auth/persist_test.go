package auth

import (
	"os"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

// isolateConfig points the config directory at dir so tests never touch the
// real %AppData%\kaxiom\token.json. Call it once per test, before creating managers.
func isolateConfig(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
}

func TestSessionPersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	isolateConfig(t, dir)
	m := NewManager()

	// Simulate a finished device-code sign-in: token + profile saved to disk.
	m.mu.Lock()
	m.token = &oauth2.Token{
		AccessToken:  "access-1",
		RefreshToken: "refresh-1",
		TokenType:    "Bearer",
		Expiry:       time.Now().Add(time.Hour),
	}
	m.profile = Profile{Gamertag: "Steve", XUID: "2535000000000000", UUID: "11111111-2222-3333-4444-555555555555"}
	m.mu.Unlock()
	if err := m.save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := os.Stat(m.TokenPath()); err != nil {
		t.Fatalf("token file missing after save: %v", err)
	}

	// "Restart": a brand new manager must restore the session from disk.
	m2 := NewManager()
	if !m2.Load() {
		t.Fatal("Load() = false, session was not restored")
	}
	if !m2.SignedIn() {
		t.Error("restored manager is not SignedIn")
	}
	if tok := m2.Token(); tok == nil || tok.RefreshToken != "refresh-1" || tok.AccessToken != "access-1" {
		t.Errorf("restored token = %+v", tok)
	}
	if p := m2.Profile(); p.Gamertag != "Steve" || p.XUID != "2535000000000000" {
		t.Errorf("restored profile = %+v", p)
	}
	if m2.TokenSource() == nil {
		t.Error("TokenSource() is nil after Load")
	}

	// Logging out is the only thing that removes the cached session.
	m2.Logout()
	if m2.SignedIn() || m2.TokenSource() != nil {
		t.Error("Logout did not clear the in-memory session")
	}
	m3 := NewManager()
	if m3.Load() {
		t.Error("Load() restored a session after Logout")
	}
}

func TestLoadRejectsIncompleteCache(t *testing.T) {
	isolateConfig(t, t.TempDir())
	m := NewManager()
	// Access token without refresh token is useless after expiry: ignore it.
	if err := os.WriteFile(m.TokenPath(), []byte(`{"token":{"access_token":"only-access"},"profile":{"gamertag":"X"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m2 := NewManager()
	if m2.Load() {
		t.Error("Load() accepted a cache without refresh token")
	}
	// Corrupted file must not panic or restore anything.
	if err := os.WriteFile(m.TokenPath(), []byte(`{not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	if m3 := NewManager(); m3.Load() {
		t.Error("Load() accepted a corrupted cache")
	}
}
