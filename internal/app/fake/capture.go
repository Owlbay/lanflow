package fake

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/capture/redact"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// The 抓包 page against sample data: a trusted root, a selection and a
// handful of requests (JSON, form, image, a passthrough, a pinned host).

type fakeCapture struct {
	mu        sync.Mutex
	init      bool
	set       model.CaptureSettings
	enabled   bool
	until     time.Time
	ca        model.CAState
	expires   time.Time // of the root; zero: in 80 days
	leftovers []string
	flows     []model.CaptureFlowDetail
}

var fcaps sync.Map // *Fake → *fakeCapture

func (f *Fake) capInit() *fakeCapture {
	v, _ := fcaps.LoadOrStore(f, &fakeCapture{})
	c := v.(*fakeCapture)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.init {
		return c
	}
	c.init = true
	c.ca = model.CATrusted
	c.set = model.CaptureSettings{Domains: []string{"api.github.com", "+.example.com"}, AutoOffMin: -1, Acknowledged: true,
		Apps: []model.CaptureApp{{Name: "Slack", Kind: "path", Match: "/Applications/Slack.app/*"}}}
	now := time.Now()
	png := sampleIcon("/Applications/Preview.app")
	mk := func(id int64, method, host, path string, status int, ct string, req, resp []byte, proc string, flags ...string) model.CaptureFlowDetail {
		reqCT := "application/json"
		if bytes.Contains(req, []byte("grant_type=")) {
			reqCT = "application/x-www-form-urlencoded"
		}
		f := model.CaptureFlow{ID: id, Start: now.Add(time.Duration(id-20) * time.Second), DurationMs: 40 + id*7, Process: proc,
			ProcessPath: "/Applications/" + proc + ".app", Attribution: "certain", Selector: "api.github.com", Proto: "h2",
			Method: method, Scheme: "https", Host: host, Port: 443, Path: path, Status: status, ContentType: ct,
			ReqSize: int64(len(req)), RespSize: int64(len(resp)), Flags: append([]string{model.FlowDecrypted}, flags...), Done: true}
		return model.CaptureFlowDetail{Flow: f,
			ReqHeader: []model.KV{{Key: "user-agent", Value: proc + "/1.0"}, {Key: "authorization", Value: "Bearer ghp_abcdefghijklmnopqrstuvwxyz0123456789"},
				{Key: "content-type", Value: reqCT}, {Key: "cookie", Value: "session=0123456789abcdef"}},
			RespHeader: []model.KV{{Key: "content-type", Value: ct}, {Key: "set-cookie", Value: "sid=s3cr3t; HttpOnly"}},
			ReqBody:    req, RespBody: resp, ReqBodySize: int64(len(req)), RespBodySize: int64(len(resp)),
			TLS:    model.CaptureTLS{SNI: host, Version: "TLS 1.3", Cipher: "TLS_AES_128_GCM_SHA256", ALPN: "h2"},
			Timing: model.CaptureTiming{UpstreamDialMs: 3, UpstreamTLSMs: 25, ClientTLSMs: 31, TTFBMs: 38, EndMs: 40 + id*7},
		}
	}
	c.flows = []model.CaptureFlowDetail{
		mk(1, "GET", "api.github.com", "/user?access_token=abcdef0123456789", 200, "application/json", nil,
			[]byte(`{"login":"octocat","id":1,"email":"octo@example.com","plan":{"name":"pro","private_repos":9999}}`), "Code"),
		mk(2, "POST", "api.github.com", "/graphql", 200, "application/json", []byte(`{"query":"query { viewer { login } }","variables":{}}`),
			[]byte(`{"data":{"viewer":{"login":"octocat"}}}`), "Code"),
		mk(3, "POST", "login.example.com", "/oauth/token", 200, "application/json",
			[]byte("grant_type=password&username=octo&password=hunter2hunter2&client_secret=abcdef123456"), []byte(`{"access_token":"eyJhbGciOiJIUzI1NiJ9.e30.x","expires_in":3600}`), "Slack"),
		mk(4, "GET", "img.example.com", "/avatar.png", 200, "image/png", nil, png, "Slack"),
		mk(5, "GET", "api.github.com", "/repos/a/b/issues", 404, "application/json", nil, []byte(`{"message":"Not Found"}`), "Code"),
	}
	pass := model.CaptureFlowDetail{Flow: model.CaptureFlow{ID: 6, Start: now, Host: "pinned.example.com", Port: 443, Proto: "tls", Process: "Slack",
		Flags: []string{model.FlowPassthrough, model.FlowPinned}, Error: "证书固定：此主机暂时跳过解密", Done: true, Selector: "+.example.com"}}
	c.flows = append(c.flows, pass)
	return c
}

func (f *Fake) CaptureStatus() model.CaptureStatus {
	c := f.capInit()
	c.mu.Lock()
	defer c.mu.Unlock()
	expires := c.expires
	if expires.IsZero() {
		expires = time.Now().Add(80 * 24 * time.Hour)
	}
	return model.CaptureStatus{Enabled: c.enabled, Domains: len(c.set.Domains), Apps: len(c.set.Apps), Until: c.until, CA: c.ca,
		LeftoverRoots: slices.Clone(c.leftovers),
		CAExpires:     expires, CAName: "Lanflow Local CA (fake 2026-11-10)", AgentUp: c.enabled,
		Flows: len(c.flows), FindProcess: true, Settings: c.set}
}

func (f *Fake) CaptureFlows() []model.CaptureFlow {
	c := f.capInit()
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]model.CaptureFlow, len(c.flows))
	for i, d := range c.flows {
		out[i] = d.Flow
	}
	return out
}

func (f *Fake) CaptureFlowsSince(seq, epoch int64) model.CaptureFlowDelta {
	flows := f.CaptureFlows()
	var minID int64
	if len(flows) > 0 {
		minID = flows[0].ID
	}
	return model.CaptureFlowDelta{Full: true, Changed: flows, Seq: int64(len(flows)), MinID: minID, Epoch: 1}
}

func (f *Fake) CaptureFlow(id int64) (model.CaptureFlowDetail, error) {
	c := f.capInit()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range c.flows {
		if d.Flow.ID == id {
			return d, nil
		}
	}
	return model.CaptureFlowDetail{}, errors.New("这条记录已不在抓包缓冲区中。")
}

func (f *Fake) SetCapture(on bool) error {
	c := f.capInit()
	c.mu.Lock()
	c.enabled = on
	c.until = time.Time{}
	if on {
		c.until = time.Now().Add(30 * time.Minute)
	}
	c.mu.Unlock()
	f.emit(app.TopicCapture, app.TopicStatus)
	return nil
}

func (f *Fake) ExtendCapture() error {
	c := f.capInit()
	c.mu.Lock()
	c.until = c.until.Add(30 * time.Minute)
	c.mu.Unlock()
	f.emit(app.TopicCapture)
	return nil
}

func (f *Fake) SaveCaptureSettings(s model.CaptureSettings) error {
	c := f.capInit()
	c.mu.Lock()
	c.set = s
	c.mu.Unlock()
	f.emit(app.TopicCapture)
	return nil
}

func (f *Fake) AddCaptureDomain(host string, enable bool) error {
	c := f.capInit()
	c.mu.Lock()
	c.set.Domains = append(c.set.Domains, host)
	c.mu.Unlock()
	if enable {
		return f.SetCapture(true)
	}
	f.emit(app.TopicCapture)
	return nil
}

func (f *Fake) AddCaptureApp(path, name string, enable bool) error {
	c := f.capInit()
	c.mu.Lock()
	c.set.Apps = append(c.set.Apps, app.CaptureAppFor(path, name))
	c.mu.Unlock()
	if enable {
		return f.SetCapture(true)
	}
	f.emit(app.TopicCapture)
	return nil
}

func (f *Fake) ClearCaptureFlows(through int64) error {
	c := f.capInit()
	c.mu.Lock()
	c.flows = slices.DeleteFunc(slices.Clone(c.flows), func(d model.CaptureFlowDetail) bool {
		return through == 0 || d.Flow.ID <= through
	})
	c.mu.Unlock()
	f.emit(app.TopicCapture)
	return nil
}

// SearchCaptureBodies scans the demo capture records' headers, decoded bodies,
// and WebSocket text frames.
func (f *Fake) SearchCaptureBodies(query string) ([]int64, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	c := f.capInit()
	c.mu.Lock()
	flows := slices.Clone(c.flows)
	c.mu.Unlock()
	var ids []int64
	for _, d := range flows {
		matched := false
		for _, kv := range d.ReqHeader {
			if strings.Contains(strings.ToLower(kv.Key), q) || strings.Contains(strings.ToLower(kv.Value), q) {
				matched = true
				break
			}
		}
		if !matched {
			for _, kv := range d.RespHeader {
				if strings.Contains(strings.ToLower(kv.Key), q) || strings.Contains(strings.ToLower(kv.Value), q) {
					matched = true
					break
				}
			}
		}
		if !matched && len(d.ReqBody) > 0 && strings.Contains(strings.ToLower(string(d.ReqBody)), q) {
			matched = true
		}
		if !matched && len(d.RespBody) > 0 && redact.Kind(d.Flow.ContentType, d.RespBody) != "image" &&
			redact.Kind(d.Flow.ContentType, d.RespBody) != "binary" &&
			strings.Contains(strings.ToLower(string(d.RespBody)), q) {
			matched = true
		}
		if !matched {
			for _, wf := range d.WSFrames {
				if wf.Text != "" && strings.Contains(strings.ToLower(wf.Text), q) {
					matched = true
					break
				}
			}
		}
		if matched {
			ids = append(ids, d.Flow.ID)
		}
	}
	return ids, nil
}

func (f *Fake) CaptureLeftoverRoots() []string {
	c := f.capInit()
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.leftovers)
}

// RemoveCaptureLeftoverRoots implements app.API: RunPermissionOp does it.
func (f *Fake) RemoveCaptureLeftoverRoots() error {
	if len(f.CaptureStatus().LeftoverRoots) == 0 {
		return nil
	}
	return needRootOp(perm.CleanCertificates)
}

func needRootOp(op app.PermissionOp) error {
	return &app.AuthError{Permission: perm.Certificate, State: perm.NotAsked, Op: op}
}

// SetCaptureCA makes the root stand at st, expiring at expires (zero: in 80
// days), as if last used at used (tests and design views).
func (f *Fake) SetCaptureCA(st model.CAState, expires, used time.Time) {
	c := f.capInit()
	c.mu.Lock()
	c.ca, c.expires, c.set.LastDisabled = st, expires, used
	c.mu.Unlock()
	f.emit(app.TopicCapture)
}

// rootAsked is the user agreeing to op on the root, "" for trusting it.
func (f *Fake) rootAsked(op app.PermissionOp) {
	c := f.capInit()
	c.mu.Lock()
	switch op {
	case "", perm.RegenerateCertificate:
		c.ca, c.expires = model.CATrusted, time.Time{}
	case perm.RemoveCertificate:
		c.ca, c.enabled = model.CANone, false
	case perm.CleanCertificates:
		c.leftovers = nil
	}
	c.mu.Unlock()
	f.emit(app.TopicCapture)
}

// SetCaptureLeftoverRoots sets leftover root hashes for UI/unit tests.
func (f *Fake) SetCaptureLeftoverRoots(hashes []string) {
	c := f.capInit()
	c.mu.Lock()
	c.leftovers = slices.Clone(hashes)
	c.mu.Unlock()
	f.emit(app.TopicCapture)
}

// InstallCACert implements app.API: RequestPermissions does it.
func (f *Fake) InstallCACert() error {
	if f.CaptureStatus().CA == model.CATrusted {
		return nil
	}
	return &app.AuthError{Permission: perm.Certificate, State: perm.NotAsked}
}

// RegenerateCA implements app.API, as RemoveCACert: RunPermissionOp does it.
func (f *Fake) RegenerateCA() error { return needRootOp(perm.RegenerateCertificate) }

func (f *Fake) RemoveCACert() error { return needRootOp(perm.RemoveCertificate) }

func (f *Fake) ExportCACert(string) error    { return nil }
func (f *Fake) ExportHAR(string, bool) error { return nil }

// CheckCaptureTarget reports a fixed result for the demo data.
func (f *Fake) CheckCaptureTarget(target string) model.CaptureCheck {
	return model.CaptureCheck{Host: target, Port: 443, Scheme: "https", Reason: model.CaptureOK, Summary: "可以抓包",
		Steps: []model.CaptureCheckStep{{Stage: "运行状态", OK: true, Detail: "演示数据"}}}
}

// SetCaptureRecording pauses or resumes the demo list.
func (f *Fake) SetCaptureRecording(on bool) error {
	c := f.capInit()
	c.mu.Lock()
	c.set.NoRecord = !on
	c.mu.Unlock()
	f.emit(app.TopicCapture)
	return nil
}

// ReplayRequest answers with a fixed JSON response.
func (f *Fake) ReplayRequest(req model.ReplayRequest) (model.ReplayResult, error) {
	body := []byte(`{"ok":true,"echo":"` + req.Method + ` ` + req.URL + `"}`)
	return model.ReplayResult{Status: 200, StatusText: "OK", Proto: "HTTP/2.0", Via: "core",
		Header: []model.KV{{Key: "Content-Type", Value: "application/json"}}, Body: body, BodySize: int64(len(body)), DurationMs: 42, TTFBMs: 40}, nil
}
