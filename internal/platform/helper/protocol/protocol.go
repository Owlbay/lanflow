// Package protocol defines the wire format spoken between the Lanflow app
// and lanflow-helper: newline-delimited JSON, one request and one response
// per line, over a local endpoint (unix socket on macOS, named pipe on
// Windows). Both sides of the connection are implemented here so the client
// (internal/platform/helper) and the service (cmd/lanflow-helper) share one
// definition.
package protocol

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// Version is the protocol version. A server answers requests whose "v" is
// equal to its own; a mismatch yields an error response so the app can ask
// the user to reinstall the helper.
//
// It changes only when a request an older peer would accept means
// something else. Additions (OpStage, Response.ConfigPath in helper 0.1.4,
// Response.Cores in 0.1.14) keep it: the app already refuses a helper of another release
// (helper.Check compares the helper's version) and asks to reinstall it,
// while status and stop, which the app needs to end a core an older helper
// still runs, go on working across releases. An older helper answers an op
// it does not know with an error.
const Version = 1

// Endpoint names shared by client and service.
const (
	// SocketPath is the unix socket the helper listens on (macOS).
	SocketPath = "/var/run/lanflow-helper.sock"
	// PipeName is the named pipe the helper listens on (Windows).
	PipeName = `\\.\pipe\lanflow-helper`
)

// Operations.
const (
	OpPing   = "ping"
	OpStart  = "start"
	OpStop   = "stop"
	OpStatus = "status"
	// OpStage copies Spec.Config into the helper's own work directory once
	// more (checked and cleaned as at start) and answers with its path
	// there, for the app to hand to the running core's reload: the core
	// only loads files inside its work directory, which the user cannot
	// write. The other Spec fields are ignored.
	OpStage = "stage"
	// OpWait waits on the helper until the running core exits (or
	// WaitTimeout elapses, capped below Server.Timeout) and returns the
	// current status.
	OpWait = "wait"
)

// maxLine bounds a single request/response line (the spec carries a few
// paths and environment variables; 1 MiB is far above any legitimate size).
const maxLine = 1 << 20

// Spec is the wire form of core.Spec.
//
// WorkDir and Config name the user's files. The helper does not run the
// core on them: it copies the config (and the databases and provider
// files of WorkDir) into a work directory only root/SYSTEM can write and
// runs the core there.
type Spec struct {
	Bin        string   `json:"bin"`
	WorkDir    string   `json:"workDir"`
	Config     string   `json:"config"`
	Controller string   `json:"controller"`
	LogFile    string   `json:"logFile"`
	Env        []string `json:"env,omitempty"`
}

// Request is one line sent by the client.
type Request struct {
	V           int           `json:"v"`
	Op          string        `json:"op"`
	Spec        *Spec         `json:"spec,omitempty"`
	WaitTimeout time.Duration `json:"waitTimeout,omitempty"`
}

// Response is one line sent back by the service.
type Response struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	// Ping fields.
	Version  string `json:"version,omitempty"`
	Protocol int    `json:"protocol,omitempty"`
	CorePath string `json:"corePath,omitempty"`
	// Cores are the helper's copies of the cores it may run, CorePath first.
	// A helper that names them registers more without a restart
	// (`lanflow-helper register`); one before 0.1.14 names none.
	Cores []string `json:"cores,omitempty"`
	// RunningCore is the one of Cores that runs, "" for none.
	RunningCore string `json:"runningCore,omitempty"`
	// DataDir is the data directory it serves (symlinks resolved).
	DataDir string `json:"dataDir,omitempty"`
	// Status fields.
	Running   bool   `json:"running"`
	ExitError string `json:"exitError,omitempty"`
	PID       int    `json:"pid,omitempty"`
	// WorkDir is the user's work directory (symlinks resolved) the running
	// core was started for: what tells a Lanflow of another data directory
	// that this core is not its own. Empty from helpers before 0.1.8.
	WorkDir string `json:"workDir,omitempty"`
	// Stage field: the config's copy in the helper's work directory.
	ConfigPath string `json:"configPath,omitempty"`
}

// Err returns the response's error, or nil when OK.
func (r Response) Err() error {
	if r.OK {
		return nil
	}
	if r.Error == "" {
		return errors.New("权限组件返回了未知错误")
	}
	return errors.New(r.Error)
}

// Handler answers one request. It must not block for long: the service
// serializes connections per request, not per client.
type Handler func(ctx context.Context, req Request) Response

// Server serves the protocol on a listener.
type Server struct {
	Handler Handler
	// Authorize is called for every accepted connection before any request
	// is read; a non-nil error closes the connection. Nil accepts all.
	Authorize func(conn net.Conn) error
	// Logf receives diagnostic messages. Nil discards.
	Logf func(format string, args ...any)
	// Timeout bounds one request/response exchange (default 30 s).
	Timeout time.Duration
}

// Serve accepts connections until ctx is done or the listener fails. It
// closes the listener when ctx is done.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	go func() {
		<-ctx.Done()
		_ = l.Close()
	}()
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		go s.ServeConn(ctx, conn)
	}
}

// ServeConn handles one connection: authorize, then answer requests line
// by line until the client closes it.
func (s *Server) ServeConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() {
		_ = conn.Close()
	})
	defer stop()
	if s.Authorize != nil {
		if err := s.Authorize(conn); err != nil {
			s.logf("rejected connection: %v", err)
			return
		}
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	r := bufio.NewReaderSize(conn, 64<<10)
	for {
		_ = conn.SetDeadline(time.Now().Add(timeout))
		line, err := readLine(r)
		if err != nil {
			if !errors.Is(err, io.EOF) && ctx.Err() == nil {
				s.logf("read: %v", err)
			}
			return
		}
		var req Request
		var resp Response
		if err := json.Unmarshal(line, &req); err != nil {
			resp = Response{Error: "请求格式错误: " + err.Error()}
		} else if req.V != Version {
			resp = Response{Error: fmt.Sprintf("权限组件协议版本不匹配（组件 %d，应用 %d），请重新安装权限组件", Version, req.V), Protocol: Version}
		} else {
			resp = s.Handler(ctx, req)
		}
		// Refresh write deadline after Handler completes so a long-running
		// handler such as OpWait does not eat into the write timeout.
		_ = conn.SetWriteDeadline(time.Now().Add(timeout))
		if err := WriteMessage(conn, resp); err != nil {
			if ctx.Err() == nil {
				s.logf("write: %v", err)
			}
			return
		}
	}
}

func (s *Server) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}

// Dialer opens a connection to the helper endpoint.
type Dialer func(ctx context.Context) (net.Conn, error)

// Client issues requests; Call uses a fresh connection, while DialConn opens
// a persistent Conn that callers can reuse across serialized exchanges.
type Client struct {
	Dial Dialer
}

// Conn is a persistent client connection to the helper endpoint. Calls on a
// Conn must be serialized. After any transport error, timeout, or context
// cancellation, the underlying connection may be closed or out of sync;
// callers must Close it and dial a fresh Conn.
type Conn struct {
	conn net.Conn
	r    *bufio.Reader
}

// NewConn wraps an open net.Conn for repeated protocol calls.
func NewConn(conn net.Conn) *Conn {
	return &Conn{conn: conn, r: bufio.NewReaderSize(conn, 64<<10)}
}

// Close closes the underlying connection.
func (c *Conn) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// DialConn opens a persistent connection to the helper endpoint.
func (c *Client) DialConn(ctx context.Context) (*Conn, error) {
	conn, err := c.Dial(ctx)
	if err != nil {
		return nil, err
	}
	return NewConn(conn), nil
}

// Call sends req on this persistent connection and returns the response
// without closing the connection. Per-call deadlines and cancellation from ctx
// are enforced; if ctx cancels during the call, the underlying connection is
// closed to unblock I/O.
func (c *Conn) Call(ctx context.Context, req Request) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	req.V = Version
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(dl)
	} else {
		_ = c.conn.SetDeadline(time.Time{})
	}
	stop := context.AfterFunc(ctx, func() {
		_ = c.conn.Close()
	})
	defer stop()
	if err := WriteMessage(c.conn, req); err != nil {
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		return Response{}, err
	}
	line, err := readLine(c.r)
	if err != nil {
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		return Response{}, err
	}
	var resp Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return Response{}, fmt.Errorf("权限组件响应格式错误: %w", err)
	}
	return resp, resp.Err()
}

// Call sends req and returns the response. Transport failures and protocol
// errors are returned as errors; application errors (resp.OK == false)
// are returned via resp.Err() and the response is still returned.
func (c *Client) Call(ctx context.Context, req Request) (Response, error) {
	conn, err := c.DialConn(ctx)
	if err != nil {
		return Response{}, err
	}
	defer conn.Close()
	return conn.Call(ctx, req)
}

// WriteMessage writes v as one JSON line.
func WriteMessage(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}

func readLine(r *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		part, isPrefix, err := r.ReadLine()
		if err != nil {
			return nil, err
		}
		buf = append(buf, part...)
		if len(buf) > maxLine {
			return nil, errors.New("请求过长")
		}
		if !isPrefix {
			return buf, nil
		}
	}
}
