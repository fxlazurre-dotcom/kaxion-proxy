package auth

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestCodeWriterParsesDeviceAuthMessage(t *testing.T) {
	var got DeviceCode
	w := codeWriter{fn: func(dc DeviceCode) { got = dc }}
	msg := "Authenticate at https://www.microsoft.com/link using the code ABCD1234.\n"
	n, err := w.Write([]byte(msg))
	if err != nil || n != len(msg) {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if got.VerificationURI != "https://www.microsoft.com/link" || got.UserCode != "ABCD1234" {
		t.Fatalf("parsed %+v", got)
	}
}

func TestCodeWriterIgnoresOtherOutput(t *testing.T) {
	called := false
	w := codeWriter{fn: func(DeviceCode) { called = true }}
	_, _ = w.Write([]byte("Authentication successful.\n"))
	if called {
		t.Fatal("callback must not fire for unrelated output")
	}
}

func b64(v any) string {
	data, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(data)
}

func TestParseChainIdentity(t *testing.T) {
	first := b64(map[string]any{"alg": "ES384"}) + "." + b64(map[string]any{"nbf": 1}) + ".c2ln"
	second := b64(map[string]any{"alg": "ES384"}) + "." + b64(map[string]any{
		"extraData": map[string]any{
			"XUID":        "2535000000000000",
			"identity":    "11111111-2222-3333-4444-555555555555",
			"displayName": "Steve",
		},
	}) + ".c2ln"
	chain, _ := json.Marshal(map[string]any{"chain": []string{first, second}})

	id, err := parseChainIdentity(string(chain))
	if err != nil {
		t.Fatalf("parseChainIdentity: %v", err)
	}
	if id.DisplayName != "Steve" || id.XUID != "2535000000000000" || id.Identity != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("unexpected identity: %+v", id)
	}
}

func TestParseChainIdentityErrors(t *testing.T) {
	if _, err := parseChainIdentity("not json"); err == nil {
		t.Error("expected error for invalid json")
	}
	chain, _ := json.Marshal(map[string]any{"chain": []string{"only-one"}})
	if _, err := parseChainIdentity(string(chain)); err == nil {
		t.Error("expected error for short chain")
	}
}
