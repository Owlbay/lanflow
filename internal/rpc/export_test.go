package rpc

import (
	"context"
	"net"
	"time"

	"lanflow/internal/app"
)

// SetConsentTimeout shortens the wait for the user in tests: d once the request
// is in sight, and twice that at most.
func SetConsentTimeout(d time.Duration) (restore func()) {
	old, limit := consentTimeout, consentCap
	consentTimeout, consentCap = d, 2*d
	return func() { consentTimeout, consentCap = old, limit }
}

// SetSelfExe makes the server take path for its own executable: peers,
// the test binary among them, are then some other program.
func SetSelfExe(path string) (restore func()) {
	old := selfExeOverride.Swap(&path)
	return func() { selfExeOverride.Store(old) }
}

// SetLimits changes the handshake timeout and the connection limit of
// the servers made from now on (0 keeps a value).
func SetLimits(handshake time.Duration, conns int) (restore func()) {
	oh, oc := handshakeTimeout, maxConns
	if handshake > 0 {
		handshakeTimeout = handshake
	}
	if conns > 0 {
		maxConns = conns
	}
	return func() { handshakeTimeout, maxConns = oh, oc }
}

// RawDial connects to the endpoint without a handshake.
func RawDial(ctx context.Context, dataDir string) (net.Conn, error) {
	return dialAddr(ctx, Endpoint(dataDir))
}

// Ask has prompt ask the user for c over api, for a caller that waits until ctx
// ends.
func Ask(ctx context.Context, api app.API, prompt PromptFunc, c Consent) (Answer, error) {
	return (&guard{api: api, prompt: prompt}).askLocked(&session{ctx: ctx}, c)
}
