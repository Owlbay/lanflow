// Package rpc is Lanflow's local interface (docs/service-split.md §3–§5):
// a JSON-RPC 2.0 server, one message per line, over a unix socket
// (<DataDir>/run/lanflow.sock) or a per-user named pipe on Windows, that
// serves app.API to the window, `lanflow ctl` and `lanflow mcp`.
//
// The method names are those of app.API; parameters travel as a JSON array
// in declaration order and results as a JSON array of the non-error return
// values. A few methods exist only here (hello, subscribe, PatchUIState and
// the agent methods in agentops.go). Every call from ctl and MCP passes the
// permission levels of §4 (guard.go), and their writes are audited and can
// be undone (audit.go).
package rpc

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// ProtocolVersion changes whenever the wire format or the meaning of a
// method changes; client and server must agree (no cross-version support).
//
// 2: UpdateSettings (settings saved as a patch). A window of this
// version saves settings with nothing else, so it must not stay on a
// service without the method: the handshake fails and the window replaces
// that service (internal/split, protocolMismatch).
//
// 3: SaveOverride and PreviewOverride take the override's type (typ) before
// its text, so an older window or phone cannot call them (its two arguments
// would be refused as a parameter count mismatch instead of the handshake
// failing and the stale service being replaced).
//
// 4: ProbeAll, StopProbe, ProbeStability and ProbeReach, ProbeLists and
// UpdateProbeLists, ProbeHistory and ClearProbeHistory. The 检测 page does
// all of this with nothing else, so like 2 the window must not stay on a
// service without them.
//
// 5: CancelStart, CancelDelayTests and SuggestPort, with Status.CoreErrorKind
// and the test progress of ProxySnapshot. The window offers to cancel a start
// and a delay test with nothing else, so like 2 it must not stay on a service
// without them.
//
// 6: Notice says which event it is, its level and what it asks for instead of
// a Kind, and withdraws an earlier one; ErrorData has Told and Reason. A
// window of either side would show the other's notices as blank messages.
//
// 7: RetryNotice; Messages and what the window does with them (ReadMessages
// and so on); Permissions, RecheckPermissions, RequestPermissions,
// RunPermissionOp, CancelPermission and OpenPermissionSettings, with
// Permission, State and Op in ErrorData; InstallCACert, RegenerateCA,
// RemoveCACert and RemoveCaptureLeftoverRoots only say that they lack one, and
// CaptureStatus.CA can be "retired". The buttons of the window's
// notifications use the first and the bell the second with nothing else, and
// only through the others does a window get a permission a method lacks, so
// like 2 it must not stay on a service without them. CurrentWiFi, which adding
// a Wi-Fi rule begins with; NetInfo has the name only while there are rules.
// NotificationPermission, from which 概览 knows whether to offer notifications,
// with UIState.NotificationOfferClosed; Settings.CloseWindow, without which
// closing the window would ask each time, Settings.Notify, and
// AndroidChannelsOff. SetFront, without which a service would
// have the system tell what the window shows; Status.ChainsBroken. Kind
// "local-network", with Host in ErrorData. Unreadable and NewLocalKey, with Kind
// "new-key" and Backups in ErrorData; ConfigSyncStatus.Paused, NewKeyBackups
// and WriteFailed. LookForICloud,
// without which ConfigSyncStatus says nothing of iCloud while sync does not use it
// (ICloudUnknown). ConfigSyncStatus.Denied. UIState.ShortcutsConfirmed.
// SwitchCore, the only way to another core while TUN is on, and
// InstalledCore.Waiting and NeedsUser. AgentAsks, AnswerAgent, GotAgent,
// MissedAgent and SawAgent, without which the window would leave the agents' requests to a dialog
// of the system, and RetryTray.
// 8: RulesSince (sparse hit-count deltas for the Rules mirror) and
// OptimizeCustomRules (dedupe & partial-order sort for custom rules).
const ProtocolVersion = 8

// Level is how much a method may change or reveal (docs/service-split.md §4).
type Level string

const (
	LevelRead      Level = "read"      // status, lists, redacted settings, measurements
	LevelSensitive Level = "sensitive" // subscription contents, connection details, raw logs
	LevelWrite     Level = "write"     // configuration changes
	LevelDanger    Level = "danger"    // helper, core binary, backups, deleting subscriptions
	LevelUI        Level = "ui"        // only the window calls these (notice queue, UI state)
)

// LevelHigh is not a level of the manifest: it is the Kind of the consent
// request for a high-impact write (guard.go, highImpact), which the user
// confirms once per connection whatever was allowed "always".
const LevelHigh Level = "high"

// Param is one parameter of a method.
type Param struct {
	Name string `json:"name"`
	Type string `json:"type"` // Go type as written in app.API
}

// Method is one entry of the manifest.
type Method struct {
	Name    string   `json:"name"`
	Params  []Param  `json:"params,omitempty"`
	Results []string `json:"results,omitempty"` // Go types, error excluded
	Error   bool     `json:"error,omitempty"`   // the last result is an error
	Level   Level    `json:"level"`
	Doc     string   `json:"doc,omitempty"`
	// Agent marks the methods that exist only on the local interface
	// (agentops.go), not in app.API.
	Agent bool `json:"agent,omitempty"`
}

// Client kinds, declared in the handshake.
const (
	KindUI  = "ui"
	KindCtl = "ctl"
	KindMCP = "mcp"
)

// Identity is who a connection says it is: "ui", "ctl" or "mcp:<name>".
type Identity struct {
	Kind string
	Name string // the MCP client's name; "" for ui and ctl
}

func (id Identity) String() string {
	if id.Kind == KindMCP {
		return KindMCP + ":" + id.Name
	}
	return id.Kind
}

// Agent reports whether permission checks apply (everything but the window).
func (id Identity) Agent() bool { return id.Kind != KindUI }

// ParseIdentity parses the handshake's client field.
func ParseIdentity(s string) (Identity, error) {
	kind, name, _ := strings.Cut(strings.TrimSpace(s), ":")
	switch kind {
	case KindUI, KindCtl:
		if name != "" {
			return Identity{}, fmt.Errorf(i18n.T("客户端身份无效: %q"), s)
		}
		return Identity{Kind: kind}, nil
	case KindMCP:
		name = strings.TrimSpace(name)
		if name == "" {
			name = "unknown"
		}
		// CtlGrant is the name `lanflow ctl` is remembered under.
		if len(name) > 64 || strings.ContainsAny(name, "\r\n\t") || strings.EqualFold(name, CtlGrant) || strings.EqualFold(name, CtlHighGrant) {
			return Identity{}, fmt.Errorf(i18n.T("客户端名称无效: %q"), name)
		}
		return Identity{Kind: KindMCP, Name: name}, nil
	}
	return Identity{}, fmt.Errorf(i18n.T("客户端身份无效: %q（应为 ui、ctl 或 mcp:<名称>）"), s)
}

// ---- wire format ----

// maxLine bounds one message (connection lists can be large).
const maxLine = 64 << 20

// maxKeptLineBuf is the largest per-connection read buffer retained between
// RPC messages so one huge response does not pin megabytes forever.
const maxKeptLineBuf = 256 << 10

var errLineTooLong = errors.New("rpc: message exceeds maxLine")

// readLine reads a single '\n'-terminated line from br into buf (without the
// trailing '\r'/'\n'), bounded by maxLen. The returned slice aliases buf until
// the next call; buffers larger than maxKeptLineBuf are released before returning.
func readLine(br *bufio.Reader, buf *bytes.Buffer, maxLen int) ([]byte, error) {
	if buf.Cap() > maxKeptLineBuf {
		*buf = bytes.Buffer{}
	} else {
		buf.Reset()
	}
	for {
		frag, err := br.ReadSlice('\n')
		if len(frag) > 0 {
			if buf.Len()+len(frag) > maxLen {
				return nil, errLineTooLong
			}
			// Fast path: full line fits in bufio.Reader's buffer with no prior fragments.
			if err == nil && buf.Len() == 0 {
				if n := len(frag); n > 0 && frag[n-1] == '\n' {
					frag = frag[:n-1]
					if n = len(frag); n > 0 && frag[n-1] == '\r' {
						frag = frag[:n-1]
					}
				}
				return frag, nil
			}
			buf.Write(frag)
		}
		if err == nil {
			b := buf.Bytes()
			if n := len(b); n > 0 && b[n-1] == '\n' {
				b = b[:n-1]
				if n = len(b); n > 0 && b[n-1] == '\r' {
					b = b[:n-1]
				}
			}
			return b, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) && buf.Len() > 0 {
			b := buf.Bytes()
			if n := len(b); n > 0 && b[n-1] == '\r' {
				b = b[:n-1]
			}
			return b, nil
		}
		return nil, err
	}
}

// message is any JSON-RPC 2.0 message: request (ID and Method), response
// (ID and Result or Error) or notification (Method without ID).
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// Error codes. The -32000 range is the server's own.
const (
	CodeParse          = -32700
	CodeInvalidRequest = -32600
	CodeNoMethod       = -32601
	CodeInvalidParams  = -32602
	CodeApp            = -32000 // the method returned an error; Message is the user-facing text
	CodeDenied         = -32001 // the permission level forbids the call for this client
	CodeConsent        = -32002 // the user declined, or could not be asked
	CodeHandshake      = -32003 // hello missing or protocol mismatch
)

// Error is a JSON-RPC error object; it is also the error the client
// returns, so callers can test Code.
type Error struct {
	Code    int        `json:"code"`
	Message string     `json:"message"`
	Data    *ErrorData `json:"data,omitempty"`
}

// ErrorData names well-known errors so the client can map them back.
type ErrorData struct {
	Kind string `json:"kind,omitempty"` // e.g. "tun-changing"
	// Reason is what the error comes down to, in a sentence of the user's
	// language (app.Reason), when it is of a kind known there.
	Reason string `json:"reason,omitempty"`
	// Told: a notice told the user already (app.Told).
	Told bool `json:"told,omitempty"`
	// Permission, State and Op are those of an app.AuthError (Kind
	// "auth-needed").
	Permission app.Permission   `json:"permission,omitempty"`
	State      perm.State       `json:"state,omitempty"`
	Op         app.PermissionOp `json:"op,omitempty"`
	// Host is that of an app.LocalNetworkError (Kind "local-network").
	Host string `json:"host,omitempty"`
	// Backups is that of an app.NewKeyError (Kind "new-key").
	Backups int `json:"backups,omitempty"`
	// PID is the serving process, on a refused handshake: a window of
	// another protocol version ends that service to start its own.
	PID int `json:"pid,omitempty"`
	// Version is that service's Lanflow version, with PID; a service that does
	// not say is older than this field.
	Version string `json:"version,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// Reason is ErrorData.Reason, for app.Reason in the window.
func (e *Error) Reason() string {
	if e.Data == nil {
		return ""
	}
	return e.Data.Reason
}

// Hello is the handshake request, the first message of a connection.
type Hello struct {
	Protocol int    `json:"protocol"`
	Version  string `json:"version"` // the client's Lanflow version
	Client   string `json:"client"`  // ui, ctl or mcp:<name>
	// Reveal asks for sensitive reads (ctl --reveal); the user still
	// confirms them in the window.
	Reveal bool `json:"reveal,omitempty"`
	// Interactive: ctl was started by a person at a terminal (stdin and
	// stdout are terminals). The server believes it only from Lanflow's
	// own executable (peer.go); any other ctl connection is a script or an
	// agent, whose writes ask the user like those of MCP.
	Interactive bool `json:"interactive,omitempty"`
}

// Welcome is the handshake answer.
type Welcome struct {
	Protocol int    `json:"protocol"`
	Version  string `json:"version"` // the server's Lanflow version
	Client   string `json:"client"`  // the identity as understood
	// PID is the serving process, for restarting a service that no longer
	// answers (docs/service-split.md S3); 0 from older versions.
	PID int `json:"pid,omitempty"`
}

// UICommand is the params of the "ui" notification: the service process
// asks the window process to act (docs/service-split.md S2, windowops.go).
type UICommand struct {
	Cmd string `json:"cmd"` // UIShow, UIToggle, UIAskQuit, UIQuit
	Arg string `json:"arg,omitempty"`
}

// UI commands.
const (
	UIShow    = "show"     // bring the window up; Arg: "" or what to open (OpenArg)
	UIToggle  = "toggle"   // the window shortcut: close the window when it is in front, else show it
	UIAskQuit = "ask-quit" // the tray's 退出 Lanflow while the system proxy is on: confirm in the window
	UIQuit    = "quit"     // the service is quitting: close the window without asking
)

// Changed is the params of the "changed" notification.
type Changed struct {
	Topic string `json:"topic"`
}
