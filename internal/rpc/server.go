package rpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// Options configure a Server.
type Options struct {
	API     app.API
	Version string // Lanflow's version, sent in the handshake
	// AuditDir is where audit.log goes (Lanflow's log directory); "" keeps
	// the audit in memory only.
	AuditDir string
	// Prompt asks the user to allow an agent's write or sensitive read
	// (the window's dialog). Nil: such calls are refused with a hint.
	Prompt PromptFunc
	// Host is the serving process's side of the window ops (windowops.go):
	// the service process of the split app, or the single process. Nil:
	// the window ops are refused.
	Host Host
}

// Server serves app.API on the local interface.
type Server struct {
	o     Options
	guard *guard
	audit *auditLog
	undo  *undoStack

	mu    sync.Mutex
	ls    []net.Listener
	conns map[*session]struct{}
	done  bool
	ui    *session // the window process that attached (AttachUI), nil when none

	frontMu sync.Mutex // one setFront at a time

	// the limits, as they were when the server was made
	handshakeTimeout time.Duration
	maxConns         int
}

// NewServer returns a server for o.API; call Serve with a listener.
func NewServer(o Options) *Server {
	s := &Server{o: o, conns: map[*session]struct{}{}, handshakeTimeout: handshakeTimeout, maxConns: maxConns}
	s.audit = openAudit(o.AuditDir)
	s.undo = &undoStack{}
	s.guard = &guard{api: o.API, prompt: o.Prompt}
	return s
}

// Start listens on the endpoint of dataDir and serves in the background.
func Start(dataDir string, o Options) (*Server, error) {
	l, err := Listen(dataDir)
	if err != nil {
		return nil, err
	}
	s := NewServer(o)
	go func() { _ = s.Serve(l) }()
	return s, nil
}

// Limits of the server (variables for tests; a server keeps the values it
// was made with). A client that stops reading
// (a suspended window, a stuck MCP host) is dropped rather than left to
// hold goroutines and memory in a service that runs for days.
var (
	handshakeTimeout = 10 * time.Second // from accept to the hello message
	writeTimeout     = 30 * time.Second // for one message to a client
	maxConns         = 64               // connections at a time
)

const (
	maxHello       = 64 << 10  // the hello message
	maxInFlight    = 128       // requests of one connection being served
	maxQueued      = 1024                // messages waiting for a client to read
	maxQueuedBytes = maxLine + (16 << 20) // room for one max-size response plus ordinary events
	flushTimeout   = 2 * time.Second
)

// Serve accepts connections on l until Close.
func (s *Server) Serve(l net.Listener) error {
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		_ = l.Close()
		return net.ErrClosed
	}
	s.ls = append(s.ls, l)
	s.mu.Unlock()
	for {
		c, err := l.Accept()
		if err != nil {
			s.mu.Lock()
			done := s.done
			s.mu.Unlock()
			if done || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		ss := s.register(c)
		if ss == nil {
			log.Printf("lanflow: local api: refused a connection: %d are open already", s.maxConns)
			_ = c.Close()
			continue
		}
		go s.serveConn(ss)
	}
}

// register makes the session of c; nil when the server is full.
func (s *Server) register(c net.Conn) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.conns) >= s.maxConns {
		return nil
	}
	ss := newSession(c)
	s.conns[ss] = struct{}{}
	return ss
}

func newSession(c net.Conn) *session {
	ctx, cancel := context.WithCancel(context.Background())
	return &session{c: c, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), wdone: make(chan struct{}), writeTimeout: writeTimeout}
}

// Close stops listening and ends every connection.
func (s *Server) Close() error {
	s.mu.Lock()
	s.done = true
	ls := s.ls
	s.ls = nil
	conns := make([]*session, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, l := range ls {
		_ = l.Close()
	}
	// What is queued (the window's quit command) goes out first.
	for _, c := range conns {
		c.finish()
	}
	deadline := time.After(flushTimeout)
	for _, c := range conns {
		select {
		case <-c.wdone:
		case <-deadline:
		}
		_ = c.c.Close()
	}
	s.audit.close()
	return nil
}

// session is one client connection.
type session struct {
	c      net.Conn
	ctx    context.Context
	cancel context.CancelFunc

	// Outgoing messages wait in queue for the writing goroutine
	// (writeLoop), so that nothing blocks on a slow client.
	qmu     sync.Mutex
	queue   []*outMsg
	qbytes  int
	topics  map[string]*outMsg // the queued "changed" of a topic
	closing bool               // close the connection once the queue is empty
	dead    bool               // the writer is gone
	wake    chan struct{}
	wdone   chan struct{} // closed when the writer ends
	// writeTimeout is how long one message may take to leave.
	writeTimeout time.Duration

	mu          sync.Mutex
	hello       bool
	id          Identity
	reveal      bool
	interactive bool            // ctl at a terminal, from Lanflow's own executable
	genuine     bool            // the peer is Lanflow's own executable (peer.go)
	pid         int             // the peer process, 0 when unknown
	exe         string          // and its executable, "" when unknown
	subs        map[string]bool // nil = not subscribed, empty = all
	off         func()
	win         context.Context // window(), while a call has asked for it
	winGone     context.CancelFunc

	// consent remembered for this connection (guard.go)
	askMu     sync.Mutex
	writeOK   bool
	sensitive int // 0 = not asked, 1 = allowed, -1 = refused
	high      int // high-impact writes, likewise

	// capture isolation (docs/capture.md §10): a connection that read
	// captured traffic cannot change anything, and one that changed
	// something cannot read captured traffic (guard.go)
	capRead bool
	acted   bool
}

// outMsg is one queued message.
type outMsg struct {
	b     []byte
	topic string        // of a "changed" notification, else ""
	done  chan struct{} // closed once written, when someone waits
	err   error         // of the write, set before done is closed
}

func (s *Server) serveConn(ss *session) {
	c := ss.c
	go ss.writeLoop()
	defer func() {
		// An answer still queued (a refused handshake) goes out first.
		ss.finish()
		select {
		case <-ss.wdone:
		case <-time.After(flushTimeout):
		}
		ss.cancel()
		ss.mu.Lock()
		off := ss.off
		ss.off = nil
		ss.mu.Unlock()
		if off != nil {
			off()
		}
		s.mu.Lock()
		delete(s.conns, ss)
		s.mu.Unlock()
		s.detachUI(ss)
		_ = c.Close()
	}()
	// The handshake: one short line, soon. A connection that sends
	// nothing does not stay.
	br := bufio.NewReaderSize(c, maxHello)
	_ = c.SetReadDeadline(time.Now().Add(s.handshakeTimeout))
	line, err := br.ReadSlice('\n')
	if err != nil {
		return
	}
	var m message
	if err := json.Unmarshal(line, &m); err != nil || m.Method == "" {
		ss.send(message{ID: json.RawMessage("null"), Error: &Error{Code: CodeHandshake, Message: i18n.T("第一条消息必须是 hello 握手")}})
		return
	}
	res, err := s.hello(ss, m.Params)
	s.reply(ss, m, res, err)
	if err != nil {
		return
	}
	_ = c.SetReadDeadline(time.Time{})

	sem := make(chan struct{}, maxInFlight)
	var lineBuf bytes.Buffer
	for {
		rawLine, err := readLine(br, &lineBuf, maxLine)
		if err != nil {
			break
		}
		var m message
		if err := json.Unmarshal(rawLine, &m); err != nil {
			ss.send(message{ID: json.RawMessage("null"), Error: &Error{Code: CodeParse, Message: i18n.T("无法解析请求")}})
			continue
		}
		if m.Method == "" {
			continue // a response or garbage: clients send none
		}
		// A client with maxInFlight requests under way waits here.
		select {
		case sem <- struct{}{}:
		case <-ss.ctx.Done():
			return
		}
		go func(m message) {
			defer func() { <-sem }()
			res, err := s.safeDispatch(ss, m.Method, m.Params)
			s.reply(ss, m, res, err)
		}(m)
	}
}

// safeDispatch is dispatch with a panic of the method turned into the
// call's error: one bad call must not take the service down (and leave
// the system proxy set).
func (s *Server) safeDispatch(ss *session, method string, params json.RawMessage) (res any, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("lanflow: local api: error: %s panicked: %v\n%s", method, r, debug.Stack())
			res, err = nil, &Error{Code: CodeApp, Message: i18n.Tf("Lanflow 内部错误（%s）: %v", method, r)}
		}
	}()
	res, err = s.dispatch(ss, method, params)
	if err != nil && ss.identity().Agent() {
		s.skippedForAgent(err)
	}
	return res, err
}

// skippedForAgent tells the service that an agent's call lacked a permission
// of the system: the agent gets the error, and the user is not asked
// (specs/permission-on-use/spec.md §3.5).
func (s *Server) skippedForAgent(err error) {
	a, ok := app.AuthNeeded(err)
	if !ok {
		return
	}
	if n, ok := s.service().(interface{ SkippedForAgent(*app.AuthError) }); ok {
		n.SkippedForAgent(a)
	}
}

// service is the API without what wraps it in the service process
// (split.Notices), for what only app.Service has.
func (s *Server) service() app.API {
	if w, ok := s.o.API.(interface{ Unwrap() app.API }); ok {
		return w.Unwrap()
	}
	return s.o.API
}

// promptFor runs the methods that make the system prompt for as long as the
// window ss is there; ok is false for the others. Closing the window quits
// its process, and a prompt after that would be about nothing the user sees.
func (s *Server) promptFor(ss *session, method string, args []reflect.Value) (res []any, err error, ok bool) {
	p, ok := s.service().(interface {
		RequestPermissionsFrom(window context.Context, ids []app.Permission) error
		RunPermissionOpFrom(window context.Context, op app.PermissionOp) error
		SwitchCoreFrom(window context.Context, version string) error
	})
	if !ok {
		return nil, nil, false
	}
	switch method {
	case "RequestPermissions":
		return []any{}, p.RequestPermissionsFrom(ss.window(), args[0].Interface().([]app.Permission)), true
	case "RunPermissionOp":
		return []any{}, p.RunPermissionOpFrom(ss.window(), args[0].Interface().(app.PermissionOp)), true
	case "SwitchCore":
		return []any{}, p.SwitchCoreFrom(ss.window(), args[0].Interface().(string)), true
	}
	return nil, nil, false
}

// window ends when the window of ss closes (DetachUI) or is gone.
func (ss *session) window() context.Context {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.win == nil {
		ss.win, ss.winGone = context.WithCancel(ss.ctx)
	}
	return ss.win
}

func (ss *session) windowGone() {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.win != nil {
		ss.winGone()
		ss.win = nil
	}
}

func (s *Server) reply(ss *session, m message, res any, err error) {
	if len(m.ID) == 0 {
		return // a notification
	}
	if err != nil {
		ss.send(message{ID: m.ID, Error: toError(err)})
		return
	}
	b, merr := json.Marshal(res)
	if merr != nil {
		ss.send(message{ID: m.ID, Error: &Error{Code: CodeApp, Message: i18n.Tf("无法编码结果: %s", merr.Error())}})
		return
	}
	// Marshal ID once (sanitizing UTF-8/whitespace) and assemble the JSON-RPC
	// response envelope directly around b to avoid re-scanning large payloads.
	idBytes, idErr := json.Marshal(m.ID)
	if idErr != nil {
		ss.send(message{ID: m.ID, Error: &Error{Code: CodeApp, Message: i18n.Tf("无法编码结果: %s", idErr.Error())}})
		return
	}
	wire := make([]byte, 0, len(idBytes)+len(b)+32)
	wire = append(wire, `{"jsonrpc":"2.0","id":`...)
	wire = append(wire, idBytes...)
	wire = append(wire, `,"result":`...)
	wire = append(wire, b...)
	wire = append(wire, "}\n"...)
	ss.enqueueBytes(wire, "", false)
}

func (ss *session) send(m message) { ss.enqueue(m, "", false) }

// enqueue queues m for the writer and returns at once. A "changed" of a
// topic replaces the one still waiting, at the end of the queue: answers
// computed before the newer change must not arrive after its only
// notification. With wait, the message's outMsg is returned to wait on.
func (ss *session) enqueue(m message, topic string, wait bool) *outMsg {
	m.JSONRPC = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return ss.enqueueBytes(append(b, '\n'), topic, wait)
}

func (ss *session) enqueueBytes(wire []byte, topic string, wait bool) *outMsg {
	om := &outMsg{b: wire, topic: topic}
	if wait {
		om.done = make(chan struct{})
	}
	ss.qmu.Lock()
	if ss.dead {
		ss.qmu.Unlock()
		return nil
	}
	if topic != "" {
		if old := ss.topics[topic]; old != nil {
			for i, q := range ss.queue {
				if q == old {
					ss.queue = append(ss.queue[:i], ss.queue[i+1:]...)
					ss.qbytes -= len(old.b)
					break
				}
			}
		}
		if ss.topics == nil {
			ss.topics = map[string]*outMsg{}
		}
		ss.topics[topic] = om
	}
	ss.queue = append(ss.queue, om)
	ss.qbytes += len(om.b)
	over := len(ss.queue) > maxQueued || ss.qbytes > maxQueuedBytes
	ss.qmu.Unlock()
	if over {
		log.Printf("lanflow: local api: %s does not read its messages: connection closed", ss.label())
		_ = ss.c.Close()
		return nil
	}
	select {
	case ss.wake <- struct{}{}:
	default:
	}
	return om
}

// finish lets the writer close the connection once the queue is empty.
func (ss *session) finish() {
	ss.qmu.Lock()
	ss.closing = true
	ss.qmu.Unlock()
	select {
	case ss.wake <- struct{}{}:
	default:
	}
}

// writeLoop is the one goroutine that writes to the connection. A write
// that does not finish within writeTimeout ends the connection: the
// client is not reading.
func (ss *session) writeLoop() {
	defer close(ss.wdone)
	defer func() {
		ss.qmu.Lock()
		ss.dead = true
		ss.queue, ss.topics, ss.qbytes = nil, nil, 0
		ss.qmu.Unlock()
	}()
	for {
		ss.qmu.Lock()
		for len(ss.queue) == 0 {
			closing := ss.closing
			ss.qmu.Unlock()
			if closing {
				_ = ss.c.Close()
				return
			}
			select {
			case <-ss.wake:
			case <-ss.ctx.Done():
				return
			}
			ss.qmu.Lock()
		}
		om := ss.queue[0]
		ss.queue[0] = nil
		ss.queue = ss.queue[1:]
		if len(ss.queue) == 0 {
			if cap(ss.queue) > 64 {
				ss.queue = nil
			} else {
				ss.queue = ss.queue[:0]
			}
		}
		ss.qbytes -= len(om.b)
		if om.topic != "" && ss.topics[om.topic] == om {
			delete(ss.topics, om.topic)
		}
		ss.qmu.Unlock()
		_ = ss.c.SetWriteDeadline(time.Now().Add(ss.writeTimeout))
		_, err := ss.c.Write(om.b)
		if om.done != nil {
			om.err = err
			close(om.done)
		}
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				log.Printf("lanflow: local api: %s did not read for %s: connection closed", ss.label(), ss.writeTimeout)
			}
			_ = ss.c.Close()
			return
		}
	}
}

// toError turns a method's error into the wire form.
func toError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	out := &Error{Code: CodeApp, Message: err.Error()}
	d := ErrorData{Kind: errKind(err), Reason: app.Reason(err), Told: app.Told(err)}
	if a, ok := app.AuthNeeded(err); ok {
		d.Permission, d.State, d.Op = a.Permission, a.State, a.Op
	}
	d.Host, _ = app.LocalNetworkHost(err)
	if n, ok := app.NewKeyNeeded(err); ok {
		d.Backups = n.Backups
	}
	if d != (ErrorData{}) {
		out.Data = &d
	}
	return out
}

func (s *Server) hello(ss *session, params json.RawMessage) (any, error) {
	var h Hello
	if err := json.Unmarshal(params, &h); err != nil {
		return nil, &Error{Code: CodeHandshake, Message: i18n.T("第一条消息必须是 hello 握手")}
	}
	if h.Protocol != ProtocolVersion {
		return nil, &Error{Code: CodeHandshake, Message: i18n.Tf("本机接口协议版本不一致（Lanflow %s 为 %d，客户端为 %d）：请重启 Lanflow，或使用同一版本的 lanflow 命令", s.o.Version, ProtocolVersion, h.Protocol),
			Data: &ErrorData{Kind: "protocol", PID: pid(), Version: s.o.Version}}
	}
	id, err := ParseIdentity(h.Client)
	if err != nil {
		return nil, &Error{Code: CodeHandshake, Message: err.Error()}
	}
	peerPID, exe, perr := peerProc(ss.c)
	genuine := perr == nil && sameExe(exe, selfExe())
	if id.Kind == KindUI && !genuine {
		// Only Lanflow's own window is the window (peer.go).
		log.Printf("lanflow: local api: refused a connection as %q from process %d (%s): not Lanflow's executable %s (%v)", KindUI, peerPID, exe, selfExe(), perr)
		// Kind "protocol" with the pid, as for another protocol version:
		// the window of another copy of Lanflow (run from a disk image
		// beside the installed one) ends this service and starts its own,
		// as it does after an update (split.Connect). Any other program
		// learns a pid it could list anyway.
		return nil, &Error{Code: CodeHandshake, Message: i18n.T("只有这份 Lanflow 自己的界面可以使用 ui 身份：其他程序请用 lanflow ctl 或 lanflow mcp"),
			Data: &ErrorData{Kind: "protocol", PID: pid(), Version: s.o.Version}}
	}
	ss.mu.Lock()
	ss.hello, ss.id, ss.reveal = true, id, h.Reveal && id.Kind == KindCtl
	ss.interactive = h.Interactive && id.Kind == KindCtl && genuine
	ss.genuine, ss.pid, ss.exe = genuine, peerPID, exe
	ss.mu.Unlock()
	if h.Version != "" && s.o.Version != "" && h.Version != s.o.Version {
		log.Printf("lanflow: local api: %s is version %s, Lanflow is %s", id, h.Version, s.o.Version)
	}
	return Welcome{Protocol: ProtocolVersion, Version: s.o.Version, Client: id.String(), PID: os.Getpid()}, nil
}

// dispatch runs one request after the handshake.
func (s *Server) dispatch(ss *session, method string, params json.RawMessage) (any, error) {
	switch method {
	case "hello":
		return nil, &Error{Code: CodeInvalidRequest, Message: i18n.T("握手已完成")}
	case "subscribe":
		return nil, s.subscribe(ss, params)
	}
	if op, ok := agentOps[method]; ok {
		return s.callAgentOp(ss, method, op, params)
	}
	m, ok := apiMethod(method)
	if !ok || method == "OnChange" || method == "UpdateUIState" {
		return nil, &Error{Code: CodeNoMethod, Message: i18n.Tf("没有这个方法: %s", method)}
	}
	return s.callAPI(ss, m, params)
}

// decodeArgs decodes a JSON array into the parameters described by types.
func decodeArgs(types []reflect.Type, params json.RawMessage) ([]reflect.Value, error) {
	var raw []json.RawMessage
	if len(params) > 0 && string(params) != "null" {
		if err := json.Unmarshal(params, &raw); err != nil {
			return nil, &Error{Code: CodeInvalidParams, Message: i18n.T("参数应为数组")}
		}
	}
	if len(raw) != len(types) {
		return nil, &Error{Code: CodeInvalidParams, Message: i18n.Tf("需要 %d 个参数，收到 %d 个", len(types), len(raw))}
	}
	args := make([]reflect.Value, len(raw))
	for i, r := range raw {
		v := reflect.New(types[i])
		if err := json.Unmarshal(r, v.Interface()); err != nil {
			return nil, &Error{Code: CodeInvalidParams, Message: i18n.Tf("参数 %d 无效: %v", i+1, err)}
		}
		args[i] = v.Elem()
	}
	return args, nil
}

func errNoMethod(name string) error {
	return &Error{Code: CodeNoMethod, Message: i18n.Tf("没有这个方法: %s", name)}
}

// invoke calls the API method name with args and splits the results.
func (s *Server) invoke(name string, args []reflect.Value) ([]any, error) {
	return invokeAPI(s.o.API, name, args)
}

// readForAgent is invoke for a client that asks once and does not wait for
// the event that brings newer data, as the window does.
func (s *Server) readForAgent(name string, args []reflect.Value) ([]any, error) {
	if name == "Rules" {
		if f, ok := freshRules(s.o.API); ok {
			return []any{f.FreshRules()}, nil
		}
	}
	return s.invoke(name, args)
}

// rulesFresher is the optional read of a service that can fetch the rules'
// hit counts before it answers (app.Service.FreshRules).
type rulesFresher interface{ FreshRules() []model.Rule }

// freshRules finds it in api or in the API it wraps.
func freshRules(api app.API) (rulesFresher, bool) {
	for api != nil {
		if f, ok := api.(rulesFresher); ok {
			return f, true
		}
		w, ok := api.(interface{ Unwrap() app.API })
		if !ok {
			break
		}
		api = w.Unwrap()
	}
	return nil, false
}

// agentRefused lists the API methods agents reach another way: the full
// settings structs they would write back hold redacted values.
var agentRefused = map[string]string{
	"SaveSettings": "agent 不能整体保存设置（读到的设置已脱敏）：请用 PatchSettings（lanflow ctl config set）只改需要的字段",
	// UpdateSettings takes two whole settings structs: an agent would build
	// them from the redacted ones it reads, and its PatchSettings is where
	// locked fields and high-impact changes are checked.
	"UpdateSettings": "agent 不能用整份设置提交修改（读到的设置已脱敏）：请用 PatchSettings（lanflow ctl config set）只改需要的字段",
	"ApplyDNS":       "agent 不能整体替换 DNS 设置：请用 PatchSettings 修改 DNS 下的字段",
	"ApplySniffer":   "agent 不能整体替换嗅探设置：请用 PatchSettings 修改 Sniffer 下的字段",
}

func (s *Server) callAPI(ss *session, m Method, params json.RawMessage) (any, error) {
	types, ok := ParamTypes(m.Name)
	if !ok {
		return nil, &Error{Code: CodeNoMethod, Message: i18n.Tf("没有这个方法: %s", m.Name)}
	}
	args, err := decodeArgs(types, params)
	if err != nil {
		return nil, err
	}
	id := ss.identity()
	if !id.Agent() {
		if res, err, ok := s.promptFor(ss, m.Name, args); ok {
			return res, err
		}
		return s.invoke(m.Name, args)
	}
	if why, ok := agentRefused[m.Name]; ok {
		err := &Error{Code: CodeDenied, Message: i18n.T(why)}
		s.audit.add(ss, m.Name, args, err)
		return nil, err
	}
	if id.Kind == KindMCP {
		if err := s.mcpRefuses(m.Name, args); err != nil {
			s.audit.add(ss, m.Name, args, err)
			return nil, err
		}
	}
	if err := s.applyFileRefuses(ss, m.Name, args); err != nil {
		s.audit.add(ss, m.Name, args, err)
		return nil, err
	}
	if err := s.guard.check(ss, m.Name, m.Level, isHighImpact(m.Name, args), summarize(m.Name, args)); err != nil {
		if m.Level != LevelRead {
			s.audit.add(ss, m.Name, args, err)
		}
		return nil, err
	}
	switch m.Name {
	case "EditSubscription":
		args[0] = reflect.ValueOf(keepSubscriptionURL(s.o.API, args[0].Interface().(model.Subscription)))
	case "SaveAggregate", "PreviewAggregate":
		args[1] = reflect.ValueOf(keepAggregateLinks(s.o.API, args[0].Interface().(model.Subscription), args[1].Interface().(model.AggregateSpec)))
	case "SaveManualNode":
		kept, err := keepManualNodeSecrets(s.o.API, args[0].Interface().(model.ManualNode))
		if err != nil {
			s.audit.add(ss, m.Name, args, err)
			return nil, err
		}
		args[0] = reflect.ValueOf(kept)
	}
	if m.Level == LevelRead || m.Level == LevelSensitive {
		res, err := s.readForAgent(m.Name, args)
		if m.Level == LevelSensitive {
			s.audit.addRead(ss, m.Name, args, err)
		}
		if err != nil {
			return nil, err
		}
		return redactResults(m.Name, res), nil
	}
	prep := s.prepareUndo(m.Name, args)
	res, err := s.invoke(m.Name, args)
	s.audit.add(ss, m.Name, args, err)
	if err != nil {
		return nil, err
	}
	if prep != nil {
		if restore, desc := prep(res); restore != nil {
			s.undo.push(undoEntry{client: id.String(), method: m.Name, desc: desc, high: isHighImpact(m.Name, args), restore: restore})
		}
	}
	return redactResults(m.Name, res), nil
}

func (ss *session) identity() Identity {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.id
}

// label names the connection in the log.
func (ss *session) label() string {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if !ss.hello {
		return "a client before its handshake"
	}
	return fmt.Sprintf("%s (pid %d)", ss.id, ss.pid)
}

// peer is the process at the other end (0 and "" when unknown) and
// whether it is Lanflow's own executable.
func (ss *session) peer() (pid int, exe string, genuine bool) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.pid, ss.exe, ss.genuine
}

// mcpPathRefused are the methods with a file path that MCP does not get
// at all: the agent would choose which local file Lanflow reads.
var mcpPathRefused = map[string]string{
	"ImportSubscriptionFile": "MCP 不开放从本地文件导入订阅：请在 Lanflow 界面中导入，或使用 lanflow ctl call ImportSubscriptionFile",
}

// mcpRefuses refuses what MCP may not call although its level allows it:
// the methods that read a local file of the caller's choice.
// ApplyConfigFile stays, for the sync file itself ("") and for files
// beside it (a preview of an edited copy).
func (s *Server) mcpRefuses(name string, args []reflect.Value) error {
	if why, ok := mcpPathRefused[name]; ok {
		return &Error{Code: CodeDenied, Message: i18n.T(why)}
	}
	if name != "ApplyConfigFile" || len(args) == 0 || args[0].Kind() != reflect.String || args[0].String() == "" {
		return nil
	}
	if !besideSyncFile(args[0].String(), s.o.API.ConfigSyncStatus().Path) {
		return denied("MCP 只能加载同步目录里的配置文件：请把文件放在 lanflow.yaml 所在的目录，或使用 lanflow ctl config sync apply")
	}
	return nil
}

// besideSyncFile reports whether path is a YAML file in the directory of
// the sync file, symbolic links resolved.
func besideSyncFile(path, syncFile string) bool {
	if syncFile == "" || !filepath.IsAbs(path) {
		return false
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
	default:
		return false
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(syncFile))
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Dir(real), dir)
	}
	return filepath.Dir(real) == dir
}

// subscribe registers the connection for "changed" notifications.
func (s *Server) subscribe(ss *session, params json.RawMessage) error {
	var p []json.RawMessage
	var topics []string
	if len(params) > 0 && string(params) != "null" {
		if err := json.Unmarshal(params, &p); err != nil || len(p) > 1 {
			return &Error{Code: CodeInvalidParams, Message: i18n.T("参数应为 [主题列表]")}
		}
		if len(p) == 1 {
			if err := json.Unmarshal(p[0], &topics); err != nil {
				return &Error{Code: CodeInvalidParams, Message: i18n.T("主题列表应为字符串数组")}
			}
		}
	}
	set := map[string]bool{}
	for _, t := range topics {
		set[t] = true
	}
	ss.mu.Lock()
	first := ss.subs == nil
	ss.subs = set
	ss.mu.Unlock()
	if !first {
		return nil
	}
	off := s.o.API.OnChange(func(t app.Topic) {
		ss.mu.Lock()
		want := ss.subs != nil && (len(ss.subs) == 0 || ss.subs[string(t)])
		ss.mu.Unlock()
		if !want {
			return
		}
		// Queued, one per topic: a slow client must not stall the
		// service's other listeners, nor pile up notifications.
		ss.enqueueBytes(changedWire(string(t)), string(t), false)
	})
	ss.mu.Lock()
	if ss.ctx.Err() != nil {
		ss.mu.Unlock()
		off()
		return nil
	}
	ss.off = off
	ss.mu.Unlock()
	return nil
}

func pid() int { return os.Getpid() }

var changedWireCache sync.Map // topic string → []byte

// changedWire returns the pre-marshaled JSON-RPC notification frame for topic.
// Callers must treat the returned slice as read-only.
func changedWire(topic string) []byte {
	if v, ok := changedWireCache.Load(topic); ok {
		return v.([]byte)
	}
	b, _ := json.Marshal(Changed{Topic: topic})
	wire, _ := json.Marshal(message{JSONRPC: "2.0", Method: "changed", Params: b})
	wire = append(wire, '\n')
	v, _ := changedWireCache.LoadOrStore(topic, wire)
	return v.([]byte)
}
