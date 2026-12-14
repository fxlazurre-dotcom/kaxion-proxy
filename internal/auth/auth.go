// Package auth handles Microsoft/Xbox device-code sign-in for kaxiom and exposes an
// oauth2.TokenSource that gophertunnel can use to authenticate to Xbox Live, PlayFab
// and Minecraft multiplayer services.
package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/df-mc/go-xsapi/v2"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	gtauth "github.com/sandertv/gophertunnel/minecraft/auth"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
	"golang.org/x/oauth2"

	"kaxiom/internal/config"
)

// DeviceCode is shown to the user during the device authorization flow.
type DeviceCode struct {
	VerificationURI string
	UserCode        string
}

// Profile is the public Xbox/Minecraft identity of the signed-in account.
type Profile struct {
	Gamertag string `json:"gamertag"`
	XUID     string `json:"xuid"`
	UUID     string `json:"uuid"`
}

// cacheFile is what gets written to token.json.
type cacheFile struct {
	Token   *oauth2.Token `json:"token"`
	Profile Profile       `json:"profile"`
}

// Manager owns the signed-in session and persists the refresh token.
type Manager struct {
	mu      sync.RWMutex
	token   *oauth2.Token
	profile Profile
	src     oauth2.TokenSource

	path   string
	logger func(level, format string, args ...any)
}

// SetLogger installs a sink for verbose auth diagnostics (used by /debug).
func (m *Manager) SetLogger(fn func(level, format string, args ...any)) {
	m.mu.Lock()
	m.logger = fn
	m.mu.Unlock()
}

func (m *Manager) debugf(format string, args ...any) {
	m.mu.RLock()
	fn := m.logger
	m.mu.RUnlock()
	if fn != nil {
		fn("debug", format, args...)
	}
}

// NewManager creates a Manager that persists its cache in the kaxiom config directory.
func NewManager() *Manager {
	return &Manager{path: config.Path("token.json")}
}

// Load restores a previously cached session. It reports whether a token was found.
func (m *Manager) Load() bool {
	data, err := os.ReadFile(m.path)
	if err != nil {
		return false
	}
	var c cacheFile
	if err := json.Unmarshal(data, &c); err != nil || c.Token == nil || c.Token.RefreshToken == "" {
		return false
	}
	m.mu.Lock()
	m.token = c.Token
	m.profile = c.Profile
	m.mu.Unlock()
	// Rebuild the source lazily so a token refreshed by an older process is used.
	_ = m.TokenSource()
	return true
}

// ClearCache removes the persisted session file.
func (m *Manager) ClearCache() error {
	err := os.Remove(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// SignedIn reports whether a token is currently held (it may still need refreshing).
func (m *Manager) SignedIn() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.token != nil
}

// Token returns a copy of the current OAuth token, or nil when signed out.
func (m *Manager) Token() *oauth2.Token {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.token == nil {
		return nil
	}
	cp := *m.token
	return &cp
}

// Profile returns the cached Xbox profile.
func (m *Manager) Profile() Profile {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.profile
}

// TokenPath returns the location of the token cache file.
func (m *Manager) TokenPath() string { return m.path }

// TokenSource returns a single shared, auto-refreshing token source. The source
// persists refreshed tokens back to disk so the session survives restarts.
func (m *Manager) TokenSource() oauth2.TokenSource {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.token == nil {
		return nil
	}
	if m.src == nil {
		m.src = &persistingSource{m: m, inner: gtauth.RefreshTokenSourceWriter(m.token, io.Discard)}
	}
	return m.src
}

// persistingSource wraps gophertunnel's refresh token source and writes the newest
// token back to the cache whenever it changes.
type persistingSource struct {
	m     *Manager
	inner oauth2.TokenSource
}

func (p *persistingSource) Token() (*oauth2.Token, error) {
	p.m.debugf("auth: requesting access token (refresh)")
	tok, err := p.inner.Token()
	if err != nil {
		p.m.debugf("auth: token refresh failed: %v", err)
		return nil, err
	}
	p.m.mu.Lock()
	changed := p.m.token == nil || p.m.token.AccessToken != tok.AccessToken || p.m.token.RefreshToken != tok.RefreshToken
	if changed {
		cp := *tok
		p.m.token = &cp
	}
	p.m.mu.Unlock()
	p.m.debugf("auth: access token ok (changed=%v, expires %v)", changed, tok.Expiry.Format(time.RFC3339))
	if changed {
		_ = p.m.save()
	}
	return tok, nil
}

// codeWriter extracts the verification URL and user code from the device-auth
// message printed by gophertunnel ("Authenticate at <url> using the code <code>.").
type codeWriter struct {
	fn func(DeviceCode)
}

var deviceCodeRe = regexp.MustCompile(`(?i)Authenticate at (\S+) using the code ([A-Za-z0-9-]+)`)

func (w codeWriter) Write(p []byte) (int, error) {
	if m := deviceCodeRe.FindStringSubmatch(string(p)); m != nil && w.fn != nil {
		w.fn(DeviceCode{VerificationURI: strings.TrimRight(m[1], "."), UserCode: m[2]})
	}
	return len(p), nil
}

// Login runs the Microsoft device-code flow. onCode is called once with the URL and
// code the user has to enter in a browser. On success the token is cached and the
// Xbox profile is fetched.
func (m *Manager) Login(ctx context.Context, onCode func(DeviceCode)) error {
	conf := gtauth.AndroidConfig
	m.debugf("auth: starting Microsoft device-code flow")
	tok, err := conf.RequestLiveTokenContext(ctx, codeWriter{fn: func(dc DeviceCode) {
		m.debugf("auth: device code received, verification URI %s", dc.VerificationURI)
		if onCode != nil {
			onCode(dc)
		}
	}})
	if err != nil {
		m.debugf("auth: device-code flow failed: %v", err)
		return fmt.Errorf("device sign-in: %w", err)
	}
	m.debugf("auth: device-code flow completed, saving token to %s", m.path)
	m.mu.Lock()
	cp := *tok
	m.token = &cp
	m.profile = Profile{}
	m.src = nil
	m.mu.Unlock()
	_ = m.save()

	if _, err := m.RefreshProfile(ctx); err != nil {
		return fmt.Errorf("signed in, but loading Xbox profile failed: %w", err)
	}
	return nil
}

// Logout clears the in-memory session and the token cache.
func (m *Manager) Logout() {
	m.mu.Lock()
	m.token = nil
	m.profile = Profile{}
	m.src = nil
	m.mu.Unlock()
	_ = m.ClearCache()
}

func (m *Manager) save() error {
	m.mu.RLock()
	c := cacheFile{Token: m.token, Profile: m.profile}
	m.mu.RUnlock()
	if c.Token == nil {
		return nil
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(m.path, data, 0o600)
}

// RefreshProfile talks to Xbox Live / Minecraft services and reads the gamertag,
// XUID and UUID from the Minecraft authentication chain.
func (m *Manager) RefreshProfile(ctx context.Context) (Profile, error) {
	src := m.TokenSource()
	if src == nil {
		return Profile{}, errors.New("not signed in")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	httpClient := &http.Client{Timeout: 45 * time.Second}
	ctx = gtauth.WithContextClient(ctx, httpClient)

	m.debugf("auth: refreshing profile: signing in to Xbox Live (SISU/XSTS)")
	x, ok := src.(xsapi.TokenSource)
	if !ok {
		x = gtauth.ContextSession(ctx, src)
	}
	xbl, err := xsapi.ClientConfig{
		HTTPClient: httpClient,
		RTAMode:    xsapi.RTADisabled,
	}.New(ctx, x)
	if err != nil {
		m.debugf("auth: Xbox Live sign-in failed: %v", err)
		return Profile{}, fmt.Errorf("xbox live login: %w", err)
	}
	defer xbl.Close()

	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return Profile{}, fmt.Errorf("generate key: %w", err)
	}
	m.debugf("auth: requesting Minecraft authentication chain")
	chain, err := gtauth.RequestMinecraftChain(ctx, xbl, key)
	if err != nil {
		m.debugf("auth: Minecraft chain request failed: %v", err)
		return Profile{}, fmt.Errorf("request minecraft chain: %w", err)
	}
	id, err := parseChainIdentity(chain)
	if err != nil {
		m.debugf("auth: parsing Minecraft chain failed: %v", err)
		return Profile{}, err
	}
	m.debugf("auth: profile loaded: gamertag=%q xuid=%q", id.DisplayName, id.XUID)
	p := Profile{Gamertag: id.DisplayName, XUID: id.XUID, UUID: id.Identity}
	if p.Gamertag == "" {
		p.Gamertag = id.Identity
	}
	m.mu.Lock()
	m.profile = p
	m.mu.Unlock()
	_ = m.save()
	return p, nil
}

// parseChainIdentity extracts the identity data from the JWT chain returned by
// multiplayer.minecraft.net, mirroring gophertunnel's internal logic.
func parseChainIdentity(chainData string) (login.IdentityData, error) {
	chain := struct{ Chain []string }{}
	if err := json.Unmarshal([]byte(chainData), &chain); err != nil {
		return login.IdentityData{}, fmt.Errorf("read chain: %w", err)
	}
	if len(chain.Chain) < 2 {
		return login.IdentityData{}, errors.New("read chain: chain has fewer than 2 tokens")
	}
	claims := struct {
		ExtraData login.IdentityData `json:"extraData"`
	}{}
	tok, err := jwt.ParseSigned(chain.Chain[1], []jose.SignatureAlgorithm{jose.ES384})
	if err != nil {
		return login.IdentityData{}, fmt.Errorf("parse chain jwt: %w", err)
	}
	if err := tok.UnsafeClaimsWithoutVerification(&claims); err != nil {
		return login.IdentityData{}, fmt.Errorf("read chain claims: %w", err)
	}
	if claims.ExtraData.Identity == "" {
		return login.IdentityData{}, errors.New("read chain: no identity data")
	}
	return claims.ExtraData, nil
}
