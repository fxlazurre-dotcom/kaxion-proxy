package auth

import (
	"context"
	"os"
	"testing"
	"time"

	gtauth "github.com/sandertv/gophertunnel/minecraft/auth"
)

// TestLiveDeviceCodeStart checks that Microsoft's device authorization endpoint
// is reachable and that our writer parses the code gophertunnel prints. It only
// starts the flow and cancels it, it never completes a login. Enable with
// KAXIOM_LIVE_AUTH=1.
func TestLiveDeviceCodeStart(t *testing.T) {
	if os.Getenv("KAXIOM_LIVE_AUTH") == "" {
		t.Skip("set KAXIOM_LIVE_AUTH=1 to run the live device-code start check")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var got DeviceCode
	w := codeWriter{fn: func(dc DeviceCode) {
		got = dc
		cancel()
	}}
	start := time.Now()
	_, err := gtauth.AndroidConfig.RequestLiveTokenContext(ctx, w)
	t.Logf("RequestLiveTokenContext returned after %v: %v", time.Since(start).Round(time.Millisecond), err)
	if got.UserCode == "" || got.VerificationURI == "" {
		t.Fatalf("did not receive a device code (err=%v)", err)
	}
	t.Logf("device code received: %s @ %s", got.UserCode, got.VerificationURI)
}
