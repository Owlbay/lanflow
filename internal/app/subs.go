package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
)

const (
	fetchTimeout           = 60 * time.Second
	autoUpdateTick         = 10 * time.Minute
	batchUpdateConcurrency = 4
	fileSubscriptionK      = "file"
	urlSubscriptionK       = "url"
	// defaultSubTimeout is a subscription's download timeout when it sets
	// none (Subscription.TimeoutSec == 0).
	defaultSubTimeout = 30 * time.Second
	maxSubTimeout     = 600 * time.Second
)

// autoUpdateStartDelay is how long autoUpdateLoop waits after startup before
// checking for overdue subscriptions, letting bootstrap start the core and
// the network settle without blocking startup. Variable for tests.
var autoUpdateStartDelay = 15 * time.Second

// subTimeout is the download timeout of a subscription.
func subTimeout(sub model.Subscription) time.Duration {
	if sub.TimeoutSec <= 0 {
		return defaultSubTimeout
	}
	return time.Duration(sub.TimeoutSec) * time.Second
}

// blockedLoopbackPorts collects Lanflow's own localhost listener ports so SSRF
// cannot target Lanflow's Mixed/HTTP/Socks/PAC/Probe/Capture/Controller ports.
func (s *Service) blockedLoopbackPorts() []int {
	seen := map[int]bool{}
	var ports []int
	add := func(p int) {
		if p > 0 && p <= 65535 && !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}

	s.mu.RLock()
	add(s.state.settings.MixedPort)
	add(s.state.st.MixedPort)
	add(s.state.settings.Advanced.HTTPPort)
	add(s.state.settings.Advanced.SocksPort)
	if s.state.settings.Advanced.PACPort > 0 {
		add(s.state.settings.Advanced.PACPort)
	} else if s.state.settings.Advanced.PACMode {
		add(model.PACDefaultPort)
	}
	add(s.state.probePort)
	s.mu.RUnlock()

	s.pac.mu.Lock()
	if s.pac.ln != nil {
		if ta, ok := s.pac.ln.Addr().(*net.TCPAddr); ok {
			add(ta.Port)
		}
	}
	add(s.pac.port)
	s.pac.mu.Unlock()

	s.capst.mu.Lock()
	if s.capst.run != nil {
		add(s.capst.run.agentPort)
		add(s.capst.run.upPort)
	}
	s.capst.mu.Unlock()

	if s.ctrlAddr != "" {
		if _, portStr, err := net.SplitHostPort(s.ctrlAddr); err == nil {
			if p, err := strconv.Atoi(portStr); err == nil {
				add(p)
			}
		}
	}
	return ports
}

func (s *Service) fetchSafeOptions() netx.SafeOptions {
	return netx.SafeOptions{
		AllowExplicitLocal:   true,
		BlockedLoopbackPorts: s.blockedLoopbackPorts(),
	}
}

func isDefaultDirectHook(fn func(time.Duration) *http.Client) bool {
	return fn == nil || reflect.ValueOf(fn).Pointer() == reflect.ValueOf(netx.Direct).Pointer()
}

func isDefaultViaHook(fn func(int, time.Duration) *http.Client) bool {
	return fn == nil || reflect.ValueOf(fn).Pointer() == reflect.ValueOf(netx.ViaPort).Pointer()
}

func (s *Service) safeDirectClient(timeout time.Duration, opts netx.SafeOptions) *http.Client {
	if isDefaultDirectHook(s.d.httpDirect) {
		return netx.SafeDirect(timeout, opts)
	}
	c := s.d.httpDirect(timeout)
	if c == nil || (c.Transport == nil && c.CheckRedirect == nil) {
		return netx.SafeDirect(timeout, opts)
	}
	return c
}

func (s *Service) safeViaClient(port int, timeout time.Duration, opts netx.SafeOptions) *http.Client {
	if isDefaultViaHook(s.d.httpVia) {
		return netx.SafeViaPort(port, timeout, opts)
	}
	c := s.d.httpVia(port, timeout)
	if c == nil || (c.Transport == nil && c.CheckRedirect == nil) {
		return netx.SafeDirect(timeout, opts)
	}
	return c
}

// fetchClient returns the HTTP client for a subscription download: through
// the running core when asked and possible, else direct. timeout 0 means
// the general fetchTimeout.
func (s *Service) fetchClient(viaProxy bool, timeout time.Duration) *http.Client {
	s.mu.Lock()
	running := s.state.st.Core == model.CoreRunning
	port := s.state.settings.MixedPort
	s.mu.Unlock()
	if timeout <= 0 {
		timeout = fetchTimeout
	}
	opts := s.fetchSafeOptions()
	if viaProxy && running {
		return s.safeViaClient(port, timeout, opts)
	}
	return s.safeDirectClient(timeout, opts)
}

// timeoutAdvice adds to a download that timed out what to do about it. Without
// the core there is no proxy to download through, whatever viaProxy says
// (fetchClient). Any other error comes back as it is.
func (s *Service) timeoutAdvice(err error, viaProxy bool) error {
	switch {
	case !errors.Is(err, profile.ErrTimeout):
		return err
	case !s.running():
		return fmt.Errorf(i18n.T("%w。代理还没有启动，不能通过代理下载。请换个网络重试，或在能打开链接的设备上下载配置文件，再从文件导入"), err)
	case viaProxy:
		return fmt.Errorf(i18n.T("%w。请换一个节点后重试"), err)
	}
	return fmt.Errorf(i18n.T("%w。请检查网络，若订阅需要代理才能访问，请打开「通过代理下载」后重试"), err)
}

// stillUsing adds to err, the failed download of a subscription that has content,
// what holds now and what is left to do. err says itself that a download failed;
// only one that timed out does not say to try again.
func (s *Service) stillUsing(err error, viaProxy bool) error {
	timeout, proxy := errors.Is(err, profile.ErrTimeout), !viaProxy && s.running()
	switch {
	case timeout && proxy:
		return fmt.Errorf(i18n.T("%w。仍在使用上次的配置。可稍后重试，或在编辑中开启“通过代理更新”。"), err)
	case timeout:
		return fmt.Errorf(i18n.T("%w。仍在使用上次的配置。可稍后重试。"), err)
	case proxy:
		return fmt.Errorf(i18n.T("%w。仍在使用上次的配置。可在编辑中开启“通过代理更新”。"), err)
	}
	return fmt.Errorf(i18n.T("%w。仍在使用上次的配置。"), err)
}

// tryBeginUpdating atomically claims id as updating if no update for id is
// currently in flight. Returns false when another update for id is running.
func (s *Service) tryBeginUpdating(id string) bool {
	s.mu.Lock()
	if s.state.subsUpdating == nil {
		s.state.subsUpdating = map[string]bool{}
	}
	if s.state.subsUpdating[id] {
		s.mu.Unlock()
		return false
	}
	s.state.subsUpdating[id] = true
	s.mu.Unlock()
	s.em.emit(TopicSubs)
	return true
}

// endUpdating clears the updating flag for id and emits TopicSubs.
func (s *Service) endUpdating(id string) {
	s.mu.Lock()
	delete(s.state.subsUpdating, id)
	s.mu.Unlock()
	s.em.emit(TopicSubs)
}

func (s *Service) setSubsUpdateProgress(done, total int) {
	s.mu.Lock()
	s.state.st.SubsUpdatingDone = done
	s.state.st.SubsUpdatingTotal = total
	s.mu.Unlock()
	s.em.emit(TopicStatus, TopicSubs)
}

func (s *Service) advanceSubsUpdateProgress() {
	s.mu.Lock()
	if s.state.st.SubsUpdatingTotal > 0 {
		s.state.st.SubsUpdatingDone++
	}
	s.mu.Unlock()
	s.em.emit(TopicStatus, TopicSubs)
}

func contentSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *Service) hasStoredContent(id string) bool {
	data, err := s.d.store.Content(id)
	return err == nil && len(data) > 0
}

type storeUpdater interface {
	Update(id string, fn func(*model.Subscription)) (model.Subscription, error)
}

type conditionalFetcher interface {
	FetchConditional(ctx context.Context, client *http.Client, rawURL string, opts profile.FetchOptions) (profile.Fetched, error)
}

func (s *Service) fetchSub(ctx context.Context, client *http.Client, rawURL string, opts profile.FetchOptions) (profile.Fetched, error) {
	if cf, ok := s.d.prof.(conditionalFetcher); ok {
		return cf.FetchConditional(ctx, client, rawURL, opts)
	}
	if _, ok := s.d.prof.(realProfile); ok {
		return profile.FetchConditional(ctx, client, rawURL, opts)
	}
	return s.d.prof.Fetch(ctx, client, rawURL, opts.UserAgent)
}

// autoUpdateChoices are the auto-update intervals the UI offers besides
// 关闭 (docs/design.md:345, §6.2).
var autoUpdateChoices = []int{6, 12, 24}

// snapAutoUpdate maps an interval in hours (a server's
// profile-update-interval, or any stored value) to the nearest offered
// choice: ≤ 0 stays off, anything else becomes 6, 12 or 24 (ties round down).
func snapAutoUpdate(hours int) int {
	if hours <= 0 {
		return 0
	}
	best := autoUpdateChoices[0]
	for _, c := range autoUpdateChoices[1:] {
		if abs(c-hours) < abs(best-hours) {
			best = c
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// applyFetched copies the download metadata into the subscription record.
func applyFetched(sub *model.Subscription, f profile.Fetched, now time.Time) {
	sub.Upload, sub.Download, sub.Total, sub.Expire = f.Upload, f.Download, f.Total, f.Expire
	sub.UpdatedAt = now
	sub.LastError, sub.SourceProblems = "", false
	sub.ETag = f.ETag
	sub.LastModified = f.LastModified
	if len(f.Data) > 0 {
		sub.ContentHash = contentSHA256(f.Data)
	}
	if f.HomePage != "" {
		sub.HomePage = f.HomePage
	}
}

// applyNotModified updates subscription metadata on HTTP 304 Not Modified,
// preserving ETag/LastModified/usage info unless the 304 response refreshed them.
func applyNotModified(sub *model.Subscription, f profile.Fetched, now time.Time) {
	sub.UpdatedAt = now
	sub.LastError, sub.SourceProblems = "", false
	if f.ETag != "" {
		sub.ETag = f.ETag
	}
	if f.LastModified != "" {
		sub.LastModified = f.LastModified
	}
	if f.HasUserInfo || f.Upload != 0 || f.Download != 0 || f.Total != 0 || !f.Expire.IsZero() {
		sub.Upload, sub.Download, sub.Total, sub.Expire = f.Upload, f.Download, f.Total, f.Expire
	}
	if f.HomePage != "" {
		sub.HomePage = f.HomePage
	}
}

// ErrInvalidConfig marks an update whose new content failed the core's
// validation: the stored config is unchanged. Told says whether a notice
// (EvSubInvalid) has it already.
var ErrInvalidConfig = i18n.Error("配置未通过校验")

// setImportPhase publishes where a running import is (Status.ImportPhase),
// so the import dialog can show 下载 → 校验 → 完成.
func (s *Service) setImportPhase(phase string) {
	s.mu.Lock()
	s.state.st.ImportPhase = phase
	s.mu.Unlock()
	s.em.emit(TopicStatus)
}

// ImportSubscriptionURL downloads a subscription and stores it; use switches to it.
func (s *Service) ImportSubscriptionURL(rawURL, name, userAgent string, viaProxy, use bool) (sub model.Subscription, err error) {
	defer func() { s.logOp(fmt.Sprintf("import subscription %s (via proxy %v)", rawURL, viaProxy), err) }()
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return model.Subscription{}, errors.New(i18n.T("订阅链接无效。请输入以 http:// 或 https:// 开头的完整链接。"))
	}
	if err := netx.ValidateURL(u, s.fetchSafeOptions()); err != nil {
		return model.Subscription{}, fmt.Errorf(i18n.T("订阅链接被安全策略拦截：%v"), err)
	}
	if err := s.needKey(); err != nil {
		return model.Subscription{}, err
	}
	s.setImportPhase(model.ImportDownloading)
	defer s.setImportPhase("")
	ctx, cancel := s.svcCtx(defaultSubTimeout)
	defer cancel()
	f, err := s.d.prof.Fetch(ctx, s.fetchClient(viaProxy, defaultSubTimeout), rawURL, userAgent)
	if err != nil {
		if lan := s.localNetwork(err, rawURL, viaProxy && s.running()); lan != err {
			return model.Subscription{}, lan
		}
		return model.Subscription{}, s.timeoutAdvice(err, viaProxy) // already says 下载失败 / 下载超时
	}
	s.setImportPhase(model.ImportValidating)
	if err := s.d.prof.CheckYAML(f.Data); err != nil {
		return model.Subscription{}, fmt.Errorf(i18n.T("下载的内容不是 Clash/Mihomo 格式的配置：%v"), err)
	}
	if name = strings.TrimSpace(name); name == "" {
		name = f.Name
	}
	if name == "" {
		name = u.Hostname()
	}
	sub = model.Subscription{Name: name, Source: urlSubscriptionK, URL: rawURL, UserAgent: userAgent, ViaProxy: viaProxy, AutoUpdateHours: snapAutoUpdate(f.UpdateInterval)}
	applyFetched(&sub, f, s.d.now())
	sub, err = s.d.store.Put(sub)
	if err != nil {
		return model.Subscription{}, fmt.Errorf(i18n.T("保存订阅失败：%v"), err)
	}
	if err := s.d.store.SetContent(sub.ID, f.Data); err != nil {
		_ = s.d.store.Delete(sub.ID)
		return model.Subscription{}, fmt.Errorf(i18n.T("保存订阅内容失败：%v"), err)
	}
	return s.finishImport(sub, use)
}

// ImportSubscriptionFile imports a local YAML file.
func (s *Service) ImportSubscriptionFile(path string, use bool) (sub model.Subscription, err error) {
	defer func() { s.logOp("import subscription file "+filepath.Base(path), err) }()
	data, err := os.ReadFile(path)
	if err != nil {
		return model.Subscription{}, fmt.Errorf(i18n.T("读取文件失败：%v"), err)
	}
	s.setImportPhase(model.ImportValidating)
	defer s.setImportPhase("")
	if err := s.d.prof.CheckYAML(data); err != nil {
		return model.Subscription{}, fmt.Errorf(i18n.T("「%s」不是 Clash/Mihomo 格式的配置：%v"), filepath.Base(path), err)
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	sub = model.Subscription{Name: name, Source: fileSubscriptionK, FilePath: path, UpdatedAt: s.d.now(), ContentHash: contentSHA256(data)}
	sub, err = s.d.store.Put(sub)
	if err != nil {
		return model.Subscription{}, fmt.Errorf(i18n.T("保存订阅失败：%v"), err)
	}
	if err := s.d.store.SetContent(sub.ID, data); err != nil {
		_ = s.d.store.Delete(sub.ID)
		return model.Subscription{}, fmt.Errorf(i18n.T("保存订阅内容失败：%v"), err)
	}
	return s.finishImport(sub, use)
}

// finishImport refreshes the caches and switches to the new subscription
// when asked. The first subscription is always used: without one the core
// cannot start. A subscription imported without switching is still checked
// with the core (mihomo -t) and dropped when it fails, so the dialog's 校验
// step means the same either way.
//
// An import that fails leaves nothing behind: importing again would store a
// second copy. One the service did switch to is no failed import, even when
// the core then does not start (no permission for the VPN, a port in use):
// Status has the core's error.
func (s *Service) finishImport(sub model.Subscription, use bool) (model.Subscription, error) {
	s.refreshStore(TopicSubs)
	if _, hasCurrent := s.d.store.Current(); !hasCurrent {
		use = true
	}
	if use {
		if switched, err := s.useSubscription(sub.ID, forCaller); err != nil && !switched {
			_ = s.d.store.Delete(sub.ID)
			s.refreshStore(TopicSubs)
			return model.Subscription{}, err
		}
	} else if err := s.validateStored(sub.ID); err != nil {
		_ = s.d.store.Delete(sub.ID)
		s.refreshStore(TopicSubs)
		return model.Subscription{}, fmt.Errorf(i18n.T("「%s」的配置未通过校验：%v"), sub.Name, err)
	}
	got, _ := s.d.store.Get(sub.ID)
	return got, nil
}

// validateStored composes and validates a stored subscription without
// touching the runtime config; it passes when no core binary is available.
func (s *Service) validateStored(id string) error {
	s.mu.Lock()
	bin := s.state.coreBin
	s.mu.Unlock()
	if bin == "" {
		return nil
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	p, err := s.prepare(composeArgs{subID: id})
	if err != nil {
		return err
	}
	p.discard()
	return nil
}

// UseSubscription validates the composed config with the subscription and
// switches to it; the core is reloaded (or started when this is the first
// subscription). On failure the current subscription stays.
func (s *Service) UseSubscription(id string) error {
	_, err := s.useSubscription(id, forUser)
	return err
}

// subAsker is who wants a subscription used or updated: whether content that
// does not work is told, and how.
type subAsker int

const (
	forUser    subAsker = iota // the user, just now: a dialog, and an error that is told (AsTold)
	forLanflow                 // Lanflow by itself: a card
	forCaller                  // the caller says it in its own words
	forRule                    // Lanflow by itself, and the caller says it
)

// itself is whether nobody asked: prepared.itself.
func (by subAsker) itself() bool { return by == forLanflow || by == forRule }

// tellInvalid says that the content of sub does not work, and returns err as
// what the caller returns.
func (s *Service) tellInvalid(sub model.Subscription, detail string, err error, by subAsker) error {
	if by == forCaller || by == forRule || heldBack(err) { // the content is not to blame
		return err
	}
	n := NewNotice(EvSubInvalid, i18n.Tf("「%s」的新内容无法使用", sub.Name), detail).About(sub.ID)
	n.Raw = err.Error()
	if by == forUser {
		n.Form = FormDialog
	}
	s.Raise(n)
	return asToldBy(n, err)
}

// useSubscription is UseSubscription; switched is whether id is the current
// subscription now. With an error that is so when the first subscription is
// in use but the core did not start with it.
func (s *Service) useSubscription(id string, by subAsker) (switched bool, err error) {
	label := s.subLabel(id)
	already := false
	defer func() {
		s.logOp("use subscription "+label, err)
		if !switched {
			return
		}
		s.SettleAbout(UntilWiFiSettled, id)
		// That it works says nothing of new content an update refused: what
		// is stored, and was checked, is the content before that.
		if sub, ok := s.d.store.Get(id); ok && !already && err == nil && !updateFailed(sub) {
			s.SettleAbout(UntilSubValid, id)
		}
	}()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if by == forUser {
		defer s.byUser()()
	}
	sub, ok := s.d.store.Get(id)
	if !ok {
		return false, errors.New(i18n.T("订阅不存在，可能已被删除。"))
	}
	prev, hadPrev := s.d.store.Current()
	if hadPrev && prev.ID == id {
		already = true
		return true, nil
	}
	kept := ""
	if hadPrev {
		kept = i18n.Tf("仍在使用「%s」。", prev.Name)
	}
	s.mu.Lock()
	bin := s.state.coreBin
	running := s.state.st.Core == model.CoreRunning
	s.mu.Unlock()
	var p prepared
	if bin != "" {
		if p, err = s.prepare(composeArgs{subID: id, itself: by.itself(), says: by == forRule}); err != nil {
			detail := err.Error()
			msg := fmt.Sprintf(i18n.T("「%s」的配置未通过校验"), sub.Name)
			if hadPrev {
				msg += fmt.Sprintf(i18n.T("，已继续使用「%s」"), prev.Name)
			}
			return false, s.tellInvalid(sub, kept, fmt.Errorf(i18n.T("%s：%s"), msg, detail), by)
		}
	}
	if err := s.d.store.SetCurrent(id); err != nil {
		p.discard()
		return false, fmt.Errorf(i18n.T("切换订阅失败：%v"), err)
	}
	s.refreshStore(TopicSubs)
	if !running {
		p.discard() // a stopped core composes afresh when it starts
		if !hadPrev && s.mayStartItself(startFirst) {
			// first subscription: start the core; the system proxy stays off
			return true, s.startLocked()
		}
		return true, nil
	}
	if p.tmp != "" {
		// p composes exactly the now-current subscription: reload it
		// without composing and validating a second time.
		err = s.reloadPrepared(p)
	} else {
		err = s.reloadForLocked(by.itself())
	}
	if err != nil {
		// Back to the one before, or to none (the core ran on manual nodes).
		_ = s.d.store.SetCurrent(prev.ID)
		s.refreshStore(TopicSubs)
		return false, s.tellInvalid(sub, s.afterChange(err, kept), err, by)
	}
	return true, nil
}

// UpdateSubscription re-downloads one subscription. If another update for id
// is already in flight it returns nil without duplicating the work.
func (s *Service) UpdateSubscription(id string) error {
	err := s.updateSubForUser(id)
	if err == nil {
		s.settleSubs()
	}
	return err
}

// updateSubForUser is UpdateSubscription without settleSubs, for one of many.
func (s *Service) updateSubForUser(id string) (err error) {
	label := s.subLabel(id)
	defer func() { s.logOp("update subscription "+label, err) }()
	_, err = s.updateSubClaimed(id, forUser)
	return err
}

// updateSubClaimed runs an update for id if no update for id is already in
// flight. claimed is false (with err == nil) when another update owns id.
// The caller calls settleSubs after it, once for all it updates: the notice
// that names the failing ones would be raised anew for each that recovers.
func (s *Service) updateSubClaimed(id string, by subAsker) (claimed bool, err error) {
	sub, ok := s.d.store.Get(id)
	if !ok {
		return false, errors.New(i18n.T("订阅不存在，可能已被删除。"))
	}
	if !s.tryBeginUpdating(id) {
		return false, nil
	}
	defer s.endUpdating(id)
	err = s.updateOne(sub, by)
	if err == nil {
		s.SettleAbout(UntilSubValid, id)
		// it has new content: no longer waiting for the data bundle's
		// (specs/sync-use-saved-content, decision 7)
		s.endContentWait(id)
	}
	s.refreshStore(TopicSubs)
	if err == nil {
		s.mu.Lock()
		delete(s.state.autoFail, id)
		s.mu.Unlock()
	}
	return true, err
}

// errSubChanged is what an update says when the subscription's link was
// changed while its old link was being downloaded.
var errSubChanged = i18n.Error("订阅在更新期间被修改了，本次下载的内容已放弃，请重新更新。")

// mergeSub applies fn to the subscription's record as it is in the store
// now and writes it back atomically (via Store.Update when supported). A
// download may take minutes, and the record read before it must not be written
// back whole: an edit, an override selection or a change loaded from the sync
// file made meanwhile would be undone. A subscription deleted meanwhile is not
// brought back.
func (s *Service) mergeSub(id string, fn func(*model.Subscription)) (model.Subscription, error) {
	if u, ok := s.d.store.(storeUpdater); ok {
		return u.Update(id, fn)
	}
	cur, ok := s.d.store.Get(id)
	if !ok {
		return cur, errors.New(i18n.T("订阅不存在，可能已被删除。"))
	}
	fn(&cur)
	return s.d.store.Put(cur)
}

// updateOne downloads, validates and stores a subscription's new content,
// reloading the core when it is the current one. The record's LastError
// explains failures; the stored content is replaced only when the new one
// passes validation. sub is the record as it was when the update began:
// it says where to download from, and only what the download found out
// is merged into the stored record afterwards (mergeSub).
func (s *Service) updateOne(sub model.Subscription, by subAsker) error {
	id := sub.ID
	fail := func(err error) error {
		_, _ = s.mergeSub(id, func(cur *model.Subscription) {
			cur.LastError, cur.SourceProblems = err.Error(), false
		})
		return err
	}
	var data []byte
	var notModified bool
	var merge func(cur *model.Subscription) // what the download changes in the record
	switch sub.Source {
	case urlSubscriptionK:
		if sub.URL == "" && s.linkLocked(id) {
			return s.whyLocked()
		}
		if sub.URL == "" {
			return errNeedsURL // nothing to download until the user enters the link (configsync.go)
		}
		if u, err := url.Parse(strings.TrimSpace(sub.URL)); err != nil {
			return fail(errors.New(i18n.T("订阅链接无效。")))
		} else if err := netx.ValidateURL(u, s.fetchSafeOptions()); err != nil {
			return fail(fmt.Errorf(i18n.T("订阅更新失败：目标地址被安全策略拦截（%v）。仍在使用上次的配置。"), err))
		}
		opts := profile.FetchOptions{UserAgent: sub.UserAgent}
		if (sub.ETag != "" || sub.LastModified != "") && s.hasStoredContent(id) {
			opts.ETag = sub.ETag
			opts.LastModified = sub.LastModified
		}
		timeout := subTimeout(sub)
		ctx, cancel := s.svcCtx(timeout)
		f, err := s.fetchSub(ctx, s.fetchClient(sub.ViaProxy, timeout), sub.URL, opts)
		cancel()
		if err != nil {
			if lan := s.localNetwork(err, sub.URL, sub.ViaProxy && s.running()); lan != err {
				return fail(lan)
			}
			return fail(s.stillUsing(err, sub.ViaProxy))
		}
		now := s.d.now()
		if f.NotModified {
			notModified = true
			merge = func(cur *model.Subscription) {
				applyNotModified(cur, f, now)
				if cur.AutoUpdateHours == 0 && f.UpdateInterval > 0 {
					cur.AutoUpdateHours = snapAutoUpdate(f.UpdateInterval)
				}
			}
		} else {
			data = f.Data
			merge = func(cur *model.Subscription) {
				applyFetched(cur, f, now)
				if cur.AutoUpdateHours == 0 && f.UpdateInterval > 0 {
					cur.AutoUpdateHours = snapAutoUpdate(f.UpdateInterval)
				}
			}
		}
	case fileSubscriptionK:
		d, err := os.ReadFile(sub.FilePath)
		if err != nil {
			return fail(fmt.Errorf(i18n.T("重新读取文件失败：%v。仍在使用上次的配置。"), err))
		}
		if err := s.d.prof.CheckYAML(d); err != nil {
			return fail(fmt.Errorf(i18n.T("文件不是 Clash/Mihomo 格式的配置：%v。仍在使用上次的配置。"), err))
		}
		data = d
		hash := contentSHA256(d)
		now := s.d.now()
		merge = func(cur *model.Subscription) {
			cur.UpdatedAt, cur.LastError, cur.SourceProblems = now, "", false
			cur.ContentHash = hash
		}
	case model.SourceAggregate:
		if s.aggregateLocked(id) {
			return s.aggregateError()
		}
		d, pv, err := s.buildAggregate(sub)
		if err != nil {
			return fail(fmt.Errorf(i18n.T("%w。仍在使用上次的配置。"), &aggregateFailure{errors.New(noStop(err.Error())), err}))
		}
		data = d
		hash := contentSHA256(d)
		now := s.d.now()
		merge = func(cur *model.Subscription) {
			applyAggregateReport(cur, pv, now)
			cur.ContentHash = hash
		}
	default:
		return fail(errors.New(i18n.T("未知的订阅来源")))
	}

	if notModified {
		var changed bool
		if _, err := s.mergeSub(id, func(cur *model.Subscription) {
			if cur.Source != sub.Source || cur.URL != sub.URL || cur.FilePath != sub.FilePath {
				changed = true
				return
			}
			merge(cur)
		}); err != nil {
			return fmt.Errorf(i18n.T("保存订阅失败：%v"), err)
		}
		if changed {
			return errSubChanged
		}
		return nil
	}

	// opMu covers validate → store → reload, so the validated config is
	// the one reloaded (no switch or edit can slip in between) and is
	// composed and checked once.
	s.opMu.Lock()
	defer s.opMu.Unlock()
	cur, ok := s.d.store.Get(id)
	if !ok {
		return errors.New(i18n.T("订阅不存在，可能已被删除。"))
	}
	if cur.Source != sub.Source || cur.URL != sub.URL || cur.FilePath != sub.FilePath {
		// downloaded from where the subscription no longer points: its
		// content must not be stored under the new link
		return errSubChanged
	}
	hash := contentSHA256(data)
	if cur.ContentHash != "" && cur.ContentHash == hash && s.hasStoredContent(id) {
		if _, err := s.mergeSub(id, merge); err != nil {
			return fmt.Errorf(i18n.T("保存订阅失败：%v"), err)
		}
		return nil
	}
	s.mu.Lock()
	bin := s.state.coreBin
	s.mu.Unlock()
	var p prepared
	if bin != "" {
		var err error
		if p, err = s.prepare(composeArgs{subID: id, content: data, itself: by.itself()}); err != nil {
			// the stored content is unchanged
			err = fail(fmt.Errorf(i18n.T("「%s」更新后的%w：%v。仍在使用上次的配置。"), cur.Name, ErrInvalidConfig, err))
			return s.tellInvalid(cur, i18n.T("仍在使用上次的内容。"), err, by)
		}
	}
	was, werr := s.d.store.Content(id)
	if err := s.d.store.SetContent(id, data); err != nil {
		p.discard()
		return fail(fmt.Errorf(i18n.T("保存订阅内容失败：%v"), err))
	}
	if _, err := s.mergeSub(id, merge); err != nil {
		p.discard()
		return fmt.Errorf(i18n.T("保存订阅失败：%v"), err)
	}
	now, ok := s.d.store.Current()
	if !ok || now.ID != id {
		p.discard()
		return nil
	}
	var err error
	if p.tmp != "" {
		err = s.reloadPrepared(p)
	} else {
		err = s.reloadForLocked(by.itself())
	}
	// Else each change of anything would start the VPN again. What the server
	// says beside the content (the traffic, say) is kept.
	if takenBack(err) && werr == nil {
		uerr := s.d.store.SetContent(id, was)
		_, merr := s.mergeSub(id, func(now *model.Subscription) {
			now.UpdatedAt, now.ETag, now.LastModified, now.ContentHash = cur.UpdatedAt, cur.ETag, cur.LastModified, cur.ContentHash
		})
		if uerr = errors.Join(uerr, merr); uerr != nil {
			s.alog.Warnf("take the subscription's new content back: %v", uerr)
		}
	}
	if heldBack(err) {
		return err
	}
	if err != nil {
		return fail(err)
	}
	return nil
}

// UpdateAllSubscriptions updates every URL subscription in bounded parallel
// (Phase 1), then waits for Phase 1 to finish before updating every aggregate
// subscription in bounded parallel (Phase 2, because aggregates may read URL
// subscriptions' stored content). While one of them waits for the keychain it
// returns an AuthError, whatever became of the others.
func (s *Service) UpdateAllSubscriptions() error {
	list := s.d.store.List()
	var urlSubs, aggSubs []model.Subscription
	for _, sub := range list {
		switch sub.Source {
		case urlSubscriptionK:
			urlSubs = append(urlSubs, sub)
		case model.SourceAggregate:
			aggSubs = append(aggSubs, sub)
		}
	}
	total := len(urlSubs) + len(aggSubs)
	if total == 0 {
		return nil
	}
	if slices.ContainsFunc(list, s.subLocked) {
		if err := s.keyWanted(); err != nil {
			return err
		}
	}
	s.setSubsUpdateProgress(0, total)
	defer s.setSubsUpdateProgress(0, 0)
	defer s.settleSubs()

	told := true   // every failure, by a notice of its own
	var held error // of keyWanted
	runPhase := func(subs []model.Subscription) []string {
		if len(subs) == 0 {
			return nil
		}
		errs := make([]error, len(subs))
		sem := make(chan struct{}, batchUpdateConcurrency)
		var wg sync.WaitGroup
		for i, sub := range subs {
			wg.Add(1)
			sem <- struct{}{}
			go func(i int, sub model.Subscription) {
				defer wg.Done()
				defer func() { <-sem }()
				defer s.advanceSubsUpdateProgress()
				errs[i] = s.updateSubForUser(sub.ID)
			}(i, sub)
		}
		wg.Wait()
		var failed []string
		for i, err := range errs {
			if heldBack(err) {
				held = err
			} else if err != nil {
				failed = append(failed, subs[i].Name)
				told = told && Told(err)
			}
		}
		return failed
	}

	var failed []string
	failed = append(failed, runPhase(urlSubs)...)
	failed = append(failed, runPhase(aggSubs)...)
	if held != nil {
		return held // the user is asked, and all are updated again
	}
	if len(failed) > 0 {
		err := fmt.Errorf(i18n.T("以下订阅更新失败：%s。详情见订阅列表。"), strings.Join(failed, i18n.T("、")))
		if told && len(failed) == 1 {
			return AsTold(err)
		}
		return err // of several, the dialogs replace one another: this names them all
	}
	return nil
}

// autoUpdateLoop runs an initial overdue catch-up check shortly after startup,
// then checks every 10 minutes which subscriptions are due.
func (s *Service) autoUpdateLoop() {
	if autoUpdateStartDelay > 0 {
		timer := time.NewTimer(autoUpdateStartDelay)
		select {
		case <-s.rootCtx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
	if s.rootCtx.Err() != nil {
		return
	}
	s.runAutoUpdates()

	t := time.NewTicker(autoUpdateTick)
	defer t.Stop()
	for {
		select {
		case <-s.rootCtx.Done():
			return
		case <-t.C:
			s.runAutoUpdates()
		}
	}
}

// autoUpdateFailure remembers failed automatic updates of a subscription,
// whose UpdatedAt does not move on failure: without it a failing update
// would be retried (and notified) on every 10-minute tick.
type autoUpdateFailure struct {
	first       time.Time // when it began to fail
	lastAttempt time.Time
	failures    int    // consecutive failures
	lastErr     string // of the last one: the same again is not reported again
	staleTold   bool   // the user was told that it lasts (tellStaleSubs)
}

// autoRetryMin is the first wait after a failed automatic update; it
// doubles with each further failure, up to the subscription's own interval.
const autoRetryMin = time.Hour

// retryAfter is the wait after n consecutive failures of a subscription
// updating every interval.
func retryAfter(n int, interval time.Duration) time.Duration {
	d := autoRetryMin
	for i := 1; i < n && d < interval; i++ {
		d *= 2
	}
	if d > interval && interval >= autoRetryMin {
		d = interval
	}
	return d
}

// subLocked reports whether what sub is downloaded from cannot be read.
func (s *Service) subLocked(sub model.Subscription) bool {
	return sub.Source == urlSubscriptionK && sub.URL == "" && s.linkLocked(sub.ID) ||
		sub.Source == model.SourceAggregate && s.aggregateLocked(sub.ID)
}

// holdUpdate notes that the automatic update of the subscription waits for the
// keychain (keyInUse).
func (s *Service) holdUpdate(id string, now time.Time) {
	s.mu.Lock()
	delete(s.state.autoFail, id)
	if s.state.autoHeld == nil {
		s.state.autoHeld = map[string]time.Time{}
	}
	s.state.autoHeld[id] = now
	s.mu.Unlock()
	s.skipped(string(perm.Keychain))
}

// runAutoUpdates updates the subscriptions whose interval has elapsed and
// reports failures as notices, retrying with an exponential backoff (at
// least an hour) rather than on every tick. A failure is only kept, as the
// next try mostly works; one that lasts staleAfter is told.
func (s *Service) runAutoUpdates() {
	now := s.d.now()
	list := s.d.store.List()
	ordered := make([]model.Subscription, 0, len(list))
	for _, sub := range list {
		if sub.Source == urlSubscriptionK && (sub.URL != "" || s.linkLocked(sub.ID)) {
			ordered = append(ordered, sub)
		}
	}
	for _, sub := range list {
		if sub.Source == model.SourceAggregate {
			ordered = append(ordered, sub)
		}
	}
	var names, reasons []string // what this run could not update and has not told
	var cause error
	repeated := true // all of them failed the same way before
	for _, sub := range ordered {
		if sub.AutoUpdateHours <= 0 || s.contentWaiting(sub.ID) {
			continue // off, or waiting for its content from the data bundle
		}
		interval := time.Duration(sub.AutoUpdateHours) * time.Hour
		if now.Sub(sub.UpdatedAt) < interval {
			continue
		}
		s.mu.Lock()
		f, failed := s.state.autoFail[sub.ID]
		heldAt, held := s.state.autoHeld[sub.ID]
		s.mu.Unlock()
		if held && now.Sub(heldAt) < interval && s.running() && s.ranLayers().only {
			continue
		}
		if failed && now.Sub(f.lastAttempt) < retryAfter(f.failures, interval) {
			continue
		}
		if s.rootCtx.Err() != nil {
			return
		}
		if s.subLocked(sub) {
			if s.keyWanted() != nil {
				s.holdUpdate(sub.ID, now)
			}
			continue // else the page of the subscriptions says what to enter again
		}
		s.alog.Infof("subscription %q due for its %dh auto update", sub.Name, sub.AutoUpdateHours)
		claimed, err := s.updateSubClaimed(sub.ID, forLanflow)
		if !claimed && err == nil {
			continue // another update for this subscription is already in flight
		}
		if heldBack(err) {
			s.holdUpdate(sub.ID, now)
			if !held { // once
				s.alog.Infof("subscription %q: its new content waits for the keychain", sub.Name)
			}
			continue
		}
		s.mu.Lock()
		if err == nil {
			delete(s.state.autoFail, sub.ID)
			delete(s.state.autoHeld, sub.ID)
			s.mu.Unlock()
			continue
		}
		if s.state.autoFail == nil {
			s.state.autoFail = map[string]autoUpdateFailure{}
		}
		f, failing := s.state.autoFail[sub.ID]
		if !failing {
			f.first = s.failingSince(sub, now)
			f.staleTold = s.toldStaleBefore(sub.ID)
		}
		f.lastAttempt = now
		f.failures++
		repeat := f.lastErr == err.Error()
		f.lastErr = err.Error()
		s.state.autoFail[sub.ID] = f
		s.mu.Unlock()
		if repeat {
			s.alog.Warnf("subscription %q auto update failed again (%d in a row): %v", sub.Name, f.failures, err)
		}
		if !Told(err) {
			names, reasons, cause = append(names, sub.Name), append(reasons, errorText(err)), err
			repeated = repeated && repeat
		}
	}
	if len(names) > 0 {
		n := NewNotice(EvSubFailed, updateFailedTitle(names), "")
		if len(names) == 1 {
			n.Detail = Reason(cause)
		}
		n.Raw = strings.Join(reasons, "\n")
		// Which ones were due differs from run to run, and Raw with it.
		s.raise(n, &repeated)
	}
	s.settleSubs()
}

// updateFailed reports whether the last update of sub failed. Sources of an
// aggregate that failed do not count: the rest was updated.
func updateFailed(sub model.Subscription) bool { return sub.LastError != "" && !sub.SourceProblems }

// updatesItself reports whether runAutoUpdates updates sub when it is due.
func updatesItself(sub model.Subscription) bool {
	return sub.AutoUpdateHours > 0 &&
		(sub.Source == urlSubscriptionK && sub.URL != "" || sub.Source == model.SourceAggregate)
}

// failingSince is when sub, which failed to update now, began to: a run
// before this one may have seen it already (resumeNotices), but not before
// the last update that succeeded.
func (s *Service) failingSince(sub model.Subscription, now time.Time) time.Time {
	if !updateFailed(sub) {
		return now
	}
	since := now
	st := &s.notes
	st.mu.Lock()
	for _, n := range st.live {
		about := n.Event == EvSubFailed || n.Event == EvSubStale || n.Event == EvSubInvalid && n.Subject == sub.ID
		if about && n.Since.Before(s.started) && n.Since.Before(since) {
			since = n.Since
		}
	}
	st.mu.Unlock()
	if since.Before(sub.UpdatedAt) {
		return sub.UpdatedAt
	}
	return since
}

// toldStaleBefore reports whether the previous run told the user of the
// subscription id that it fails for a day, by a notice that still stands.
func (s *Service) toldStaleBefore(id string) bool {
	n, ok := s.standing(EvSubStale)
	return ok && n.Since.Before(s.started) && slices.Contains(n.Subjects, id)
}

func updateFailedTitle(names []string) string {
	if len(names) == 1 {
		return i18n.Tf("「%s」更新失败", names[0])
	}
	return i18n.Tn(len(names), "%d 个订阅更新失败", len(names))
}

// tellStaleSubs keeps the notice about the subscriptions whose automatic
// update has failed for staleAfter, for whatever reason: the user is told
// once of each, and the notice names those that still fail. With none left
// it goes, while the one of shorter failures (EvSubFailed) stays.
// subNoticeMu must be held.
func (s *Service) tellStaleSubs(now time.Time) {
	list := s.d.store.List()
	old, stood := s.standing(EvSubStale)
	var names, reasons, ids []string
	fresh := false
	s.mu.Lock()
	for _, sub := range list {
		if !updatesItself(sub) {
			continue
		}
		f, failing := s.state.autoFail[sub.ID]
		if !failing {
			if updateFailed(sub) && now.Sub(sub.UpdatedAt) >= time.Duration(sub.AutoUpdateHours)*time.Hour {
				// It failed in the previous run and is tried again soon:
				// until then nobody knows whether the notice is about it.
				s.mu.Unlock()
				return
			}
			continue
		}
		if now.Sub(f.first) >= staleAfter {
			names, reasons, ids = append(names, sub.Name), append(reasons, f.lastErr), append(ids, sub.ID)
			fresh = fresh || !f.staleTold
		}
	}
	for _, id := range ids {
		f := s.state.autoFail[id]
		f.staleTold = true
		s.state.autoFail[id] = f
	}
	s.mu.Unlock()
	if len(ids) > 0 {
		title := updateFailedTitle(names)
		if stood && !fresh && old.Title == title {
			return
		}
		n := NewNotice(EvSubStale, title, i18n.T("超过 24 小时没有更新，仍在使用上次的内容。"))
		n.Raw = strings.Join(reasons, "\n")
		n.Subjects = ids
		if fresh {
			s.settleStale() // a new notice, not one more of the old
		} else {
			n.System = false // fewer than the user was told of
		}
		reported := true // with EvSubFailed or EvSubInvalid
		s.raise(n, &reported)
		return
	}
	s.settleStale()
}

func (s *Service) settleStale() {
	s.emitNotices(s.settle(func(n Notice) bool { return n.Event == EvSubStale }, false))
}

// settleSubs brings the notices about subscriptions up to date: it forgets
// the failures of those that are no longer updated automatically, withdraws
// what is about deleted ones, and, once every one that is updated
// automatically has been, what says that some failed. One at a time: several
// updates end at once, and what one of them read must not be told after
// another has withdrawn it.
func (s *Service) settleSubs() {
	s.subNoticeMu.Lock()
	defer s.subNoticeMu.Unlock()
	s.emitNotices(s.settle(func(n Notice) bool {
		if n.Until() != UntilSubValid {
			return false
		}
		_, ok := s.d.store.Get(n.Subject)
		return !ok
	}, false))
	auto := map[string]bool{}
	fine := true
	for _, sub := range s.d.store.List() {
		if updatesItself(sub) {
			auto[sub.ID] = true
			fine = fine && !updateFailed(sub)
		}
	}
	s.mu.Lock()
	for id := range s.state.autoFail {
		if !auto[id] {
			delete(s.state.autoFail, id)
		}
	}
	fine = fine && len(s.state.autoFail) == 0
	s.mu.Unlock()
	if fine {
		s.Settle(UntilSubsUpdated)
		return
	}
	s.tellStaleSubs(s.d.now())
}

// EditSubscription updates name, URL, auto update, User-Agent, via-proxy,
// the download timeout and the override selection. A changed selection of
// the current subscription is validated with the core first and reloads it.
func (s *Service) EditSubscription(in model.Subscription) error {
	sub, ok := s.d.store.Get(in.ID)
	if !ok {
		return errors.New(i18n.T("订阅不存在，可能已被删除。"))
	}
	if in.TimeoutSec < 0 || time.Duration(in.TimeoutSec)*time.Second > maxSubTimeout {
		return fmt.Errorf(i18n.T("下载超时须为 1–%d 秒之间的数字。"), int(maxSubTimeout/time.Second))
	}
	var newURL string
	if sub.Source == urlSubscriptionK {
		u := strings.TrimSpace(in.URL)
		if u == "" {
			return errors.New(i18n.T("订阅链接不能为空。"))
		}
		p, err := url.Parse(u)
		if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
			return errors.New(i18n.T("订阅链接无效。请输入以 http:// 或 https:// 开头的完整链接。"))
		}
		if err := netx.ValidateURL(p, s.fetchSafeOptions()); err != nil {
			return fmt.Errorf(i18n.T("订阅链接被安全策略拦截：%v"), err)
		}
		if u != sub.URL {
			if err := s.needKey(fillsLink + sub.ID); err != nil {
				return err
			}
		}
		newURL = u
	}
	selection := cleanSelection(in.Overrides, s.d.store.Overrides())
	selectionChanged := !equalStrings(selection, sub.Overrides)
	applyEdit := func(cur *model.Subscription) {
		if name := strings.TrimSpace(in.Name); name != "" {
			cur.Name = name
		}
		if cur.Source == urlSubscriptionK {
			if newURL != cur.URL {
				cur.ETag = ""
				cur.LastModified = ""
				cur.ContentHash = ""
			}
			cur.URL = newURL
		}
		cur.AutoUpdateHours = snapAutoUpdate(in.AutoUpdateHours)
		cur.UserAgent = in.UserAgent
		cur.ViaProxy = in.ViaProxy
		cur.TimeoutSec = in.TimeoutSec
		cur.Overrides = selection
	}
	if !selectionChanged {
		if _, err := s.mergeSub(sub.ID, applyEdit); err != nil {
			return fmt.Errorf(i18n.T("保存订阅失败：%v"), err)
		}
		s.refreshStore(TopicSubs)
		s.settleSubs() // its automatic update may be off now
		return nil
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	bin := s.state.coreBin
	s.mu.Unlock()
	cur, hasCur := s.d.store.Current()
	affects := hasCur && cur.ID == sub.ID
	was, _ := s.d.store.Get(sub.ID)
	var p prepared
	if bin != "" {
		var err error
		if p, err = s.prepare(composeArgs{subID: sub.ID, subOverrides: &selection}); err != nil {
			return fmt.Errorf(i18n.T("覆写未保存，%v"), err)
		}
	}
	if _, err := s.mergeSub(sub.ID, applyEdit); err != nil {
		p.discard()
		return fmt.Errorf(i18n.T("保存订阅失败：%v"), err)
	}
	s.refreshStore(TopicSubs, TopicSettings)
	s.settleSubs()
	var err error
	switch {
	case affects && p.tmp != "":
		err = s.reloadPrepared(p) // p composes the stored selection
	case affects:
		err = s.reloadLocked()
	default:
		p.discard()
	}
	if takenBack(err) {
		if _, merr := s.mergeSub(sub.ID, func(now *model.Subscription) { *now = was }); merr != nil {
			s.alog.Warnf("take the change of the subscription back: %v", merr)
		}
		s.refreshStore(TopicSubs, TopicSettings)
		s.settleSubs()
	}
	return err
}

// cleanSelection keeps the IDs of list in ids, without duplicates, in the
// list's order (the order overrides apply in).
func cleanSelection(ids []string, list []model.Override) []string {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []string
	for _, o := range list {
		if want[o.ID] {
			out = append(out, o.ID)
		}
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// DeleteSubscription removes a subscription; the current one is refused.
func (s *Service) DeleteSubscription(id string) (err error) {
	label := s.subLabel(id)
	defer func() { s.logOp("delete subscription "+label, err) }()
	sub, ok := s.d.store.Get(id)
	if !ok {
		return nil
	}
	if cur, ok := s.d.store.Current(); ok && cur.ID == id {
		return fmt.Errorf(i18n.T("「%s」正在使用中，无法删除。请先切换到其他订阅。"), sub.Name)
	}
	if err := s.d.store.Delete(id); err != nil {
		return fmt.Errorf(i18n.T("删除订阅失败：%v"), err)
	}
	if s.Settings().Sync.Mode != model.SyncOff && sub.Source == urlSubscriptionK {
		s.forgetLinkSecret(id) // its keychain:sub-<id> reference leaves the file too
	}
	s.refreshStore(TopicSubs, TopicSettings)
	s.SettleAbout(UntilSubValid, id)
	s.SettleAbout(UntilWiFiSettled, id)
	s.settleSubs()
	return nil
}

// SubscriptionRaw returns the stored YAML of a subscription.
func (s *Service) SubscriptionRaw(id string) (string, error) {
	data, err := s.d.store.Content(id)
	if err != nil {
		return "", fmt.Errorf(i18n.T("读取订阅内容失败：%v"), err)
	}
	return string(data), nil
}
