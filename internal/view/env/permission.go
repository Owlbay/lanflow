package env

import (
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// The window's part of the system's permissions (specs/permission-on-use
// §1): a click that needs one asks for it, says first what is installed or
// typed, and is done once it is given. How they stand shows with
// PermissionNote (permission_ui.go); the service does the asking
// (internal/app/perms.go).

// OpenPermissions is the Settings arg that opens 设置 › 授权.
const OpenPermissions = "permissions"

// permissions are what the window asks the system for; UI thread only, but
// for later, which has its own lock.
type permissions struct {
	asking map[permissionKey]int     // under way, until what follows the answer is done
	failed map[permissionKey]bool    // asking went wrong the last time, in this window
	later  app.Unfinished            // what waits for one given in the system settings
	runs   map[string]*permissionRun // by PermissionWork.Name

	// keychain are our questions about the keychain, of which one may be up
	// (askKeychainQuestion).
	keychain []*keychainQuestion

	works   int      // KeyWorks without a name so far
	refused Refusals // what the notification of NoteRefused is about

	coreFrom string                 // SwitchCore's, of the last click
	core     atomic.Pointer[string] // the version that click came to
}

// permissionKey is a permission, or an operation of it.
type permissionKey struct {
	id app.Permission
	op app.PermissionOp
}

func keyOfOp(op app.PermissionOp) permissionKey { return permissionKey{op.Permission(), op} }

// PermissionWork is what the user clicked for, which may lack a permission.
type PermissionWork struct {
	// Name is the feature, with what it is about when there are several. Of
	// one name there is one at a time: a click while Do runs comes to
	// nothing, and one while the user is asked takes the place of the click
	// before. Of the two only one has a Done, and the other is not Busy.
	Name string
	// Do is the work, off the UI thread: a call of the API that returns an
	// app.AuthError, having changed nothing, when it lacks a permission. It
	// runs again once that is given.
	Do func() error
	// Prompt has the system prompt for an operation Do lacks, where that is
	// about one of several: API.SwitchCore of the core clicked. nil is
	// API.RunPermissionOp.
	Prompt func() error
	// Done has the outcome. An app.AuthError is a refusal, which the page
	// says in its place (PermissionNote); should the user give the
	// permission in the system settings, Do and Done run after all. Done
	// does not run when the user called it off: nothing happened then. Nor does
	// it have an app.NewKeyError: the user is asked about a new key first, and
	// a no tells nobody, so what shows that work is under way goes by Busy.
	Done func(err error)
	// Busy is told when work or a prompt is under way, and when no longer;
	// nil for none.
	Busy func(on bool)
	// Action is the confirmation's button where it does more than give the
	// permission: 安装并开启. "" names what is done to the permission.
	Action string
	// StartsCore: with Do the core starts. Once one has been given the keychain
	// and the core does not run after all, the user has called its start off,
	// and with that those of the others who waited for the same yes.
	StartsCore bool
	// AskKeychain, instead of our question about the keychain, has it asked
	// about elsewhere, for the same to be done there: this is called off.
	AskKeychain func()
	// PageOpen reports whether what was clicked is still there, and Conflict
	// whether something changed since that the work would undo; nil: it is,
	// and nothing did. Neither is done after it, nor after ten minutes.
	PageOpen, Conflict func() bool
}

func (w PermissionWork) busy(on bool) {
	if w.Busy != nil {
		w.Busy(on)
	}
}

func (w PermissionWork) tell(err error) {
	if w.Done != nil && !errors.Is(err, app.ErrAuthCanceled) {
		w.Done(err)
	}
}

// permissionRun is a PermissionWork from its click until it is done, refused or
// called off. That the user closed our own question nobody tells: such a run
// is there until the next click for the same.
type permissionRun struct {
	w      PermissionWork  // the latest click's
	at     time.Time       // of that click
	had    []permissionKey // asked for since
	doing  bool            // w.Do runs
	asking bool            // the system prompts for the last of had

	question permissionKey // what our question is about, and
	yes      func()        // what a yes does
	agreed   permissionKey // the yes came while Do ran for another click

	next func(err error) // what waited for the same yes, once this is done
}

// WithPermission does w, for what the user clicked just now, and asks for the
// permissions it turns out to lack. On the UI thread, as all that w is told.
func (e *Env) WithPermission(w PermissionWork) {
	p := &e.permissions
	for _, id := range perm.All {
		p.later.Drop(id, w.Name)
	}
	switch r := p.runs[w.Name]; {
	case r != nil && r.doing:
	case r != nil && r.asking: // the answer is for this one
		r.w.busy(false)
		r.w, r.at = w, time.Now()
		w.busy(true)
	default: // also when our question may be up: nobody tells of a no
		e.doPermitted(e.newPermissionRun(w, time.Now()))
	}
}

// LeaveForPermission is the button under a refusal of what only the system
// settings give: there, and w once id is given. The line it is under has said
// why, so nothing is asked first.
func (e *Env) LeaveForPermission(w PermissionWork, id app.Permission) {
	if r := e.permissions.runs[w.Name]; r == nil || !r.doing {
		r = e.newPermissionRun(w, time.Now())
		e.keepPermissionRun(r, permissionKey{id: id})
		e.endPermissionRun(r)
	}
	e.OpenPermissionSettings(id)
}

func (e *Env) newPermissionRun(w PermissionWork, at time.Time) *permissionRun {
	p := &e.permissions
	if p.runs == nil {
		p.runs = map[string]*permissionRun{}
	}
	r := &permissionRun{w: w, at: at}
	p.runs[w.Name] = r
	return r
}

// endPermissionRun comes before w is told: its Done may be another click.
func (e *Env) endPermissionRun(r *permissionRun) { delete(e.permissions.runs, r.w.Name) }

// doPermitted does what r was clicked for, once those in r.had were given.
func (e *Env) doPermitted(r *permissionRun) {
	w := r.w
	r.doing = true
	w.busy(true)
	e.Then(w.Do, func(err error) {
		r.doing = false
		w.busy(false)
		if next := r.next; next != nil {
			r.next = nil
			defer next(err)
		}
		need, ok := app.AuthNeeded(err)
		if ok {
			key := permissionKey{need.Permission, need.Op}
			if ok = !slices.Contains(r.had, key); ok { // else given, and it lacks it all the same
				r.had = append(r.had, key)
				e.permit(r, key, need)
			}
		}
		if ok {
			return
		}
		e.endPermissionRun(r)
		if lost, is := app.NewKeyNeeded(err); is {
			e.askNewKey(w, lost)
			return
		}
		w.tell(err)
	})
}

// permit gets r key, which it lacks as need says, and does it then.
func (e *Env) permit(r *permissionRun, key permissionKey, need *app.AuthError) {
	q := e.permissionQuestion(key)
	switch {
	case key.id == perm.Keychain && r.w.AskKeychain != nil:
		e.endPermissionRun(r)
		r.w.AskKeychain()
	case q.leaves && need.State.UserCanGive():
		e.askForRun(r, key, q, func() {
			// The wait starts as the user leaves, however long what came
			// before took (a download).
			r.at = time.Now()
			e.keepPermissionRun(r, key)
			e.endPermissionRun(r)
			e.OpenPermissionSettings(key.id)
		})
	case !need.CanAsk():
		if need.State.UserCanGive() {
			e.keepPermissionRun(r, key)
		}
		e.endPermissionRun(r)
		r.w.tell(need)
	case q.title != "":
		if r.w.Action != "" && key.id != perm.Keychain { // which Action is not about
			q.ok = r.w.Action
		}
		e.askForRun(r, key, q, func() { e.promptForRun(r, key) })
	default:
		e.promptForRun(r, key)
	}
}

// askForRun asks q, our own question about key, and does yes upon a yes. The
// question of an earlier click may still be up: it is this one's then.
func (e *Env) askForRun(r *permissionRun, key permissionKey, q permissionQuestion, yes func()) {
	if r.agreed == key {
		yes()
		return
	}
	r.question, r.yes = key, yes
	name := r.w.Name
	if key == (permissionKey{id: perm.Keychain}) {
		e.askKeychainQuestion(q, name, nil)
		return
	}
	e.askPermissionQuestion(name, key, q, func() {
		switch r := e.permissions.runs[name]; {
		case r == nil:
		case r.doing:
			r.agreed = key
		case r.question == key && r.yes != nil:
			yes := r.yes
			r.yes = nil
			yes()
		}
	})
}

// keychainQuestion is our question about the keychain, with what waits for its
// yes: a run by its name, or what is to be called.
type keychainQuestion struct {
	runs  []string
	calls []func()
}

// askKeychainQuestion asks q, which is the same whatever needs the keychain:
// one is up at a time, and its yes is for all. name is of the run it is asked
// for, "" for none, which has call.
//
// Nobody tells that the user closed it. One that is up still takes the new
// asker along, and the shell drops the new question; one that was closed never
// gets a yes, and what waited for that is not in the new one.
func (e *Env) askKeychainQuestion(q permissionQuestion, name string, call func()) {
	p := &e.permissions
	now := &keychainQuestion{}
	p.keychain = append(p.keychain, now)
	for _, k := range p.keychain {
		switch {
		case name == "":
			k.calls = append(k.calls, call)
		case !slices.Contains(k.runs, name):
			k.runs = append(k.runs, name)
		}
	}
	yes := func() {
		p.keychain = nil
		key := permissionKey{id: perm.Keychain}
		var runs []*permissionRun
		for _, name := range now.runs {
			switch r := p.runs[name]; {
			case r == nil:
			case r.doing:
				r.agreed = key
			case r.question == key && r.yes != nil:
				r.yes = nil
				runs = append(runs, r)
			}
		}
		e.promptForRuns(runs, key)
		for _, call := range now.calls {
			call()
		}
	}
	if e.ConfirmOnce == nil {
		e.Confirm(q.title, q.body, q.ok, false, yes)
		return
	}
	e.ConfirmOnce("permission\x00"+string(perm.Keychain), q.title, q.body, q.ok, yes)
}

// askPermissionQuestion asks q for what is called name, once however often it
// is asked.
func (e *Env) askPermissionQuestion(name string, key permissionKey, q permissionQuestion, onOK func()) {
	if q.danger || e.ConfirmOnce == nil { // the latter knows no danger
		e.Confirm(q.title, q.body, q.ok, q.danger, onOK)
		return
	}
	e.ConfirmOnce("permission\x00"+name+"\x00"+string(key.id)+"\x00"+string(key.op), q.title, q.body, q.ok, onOK)
}

// promptForRun has the system prompt for key, and goes on with r. When it is
// given already that only waits for what the service does upon it.
func (e *Env) promptForRun(r *permissionRun, key permissionKey) {
	e.promptForRuns([]*permissionRun{r}, key)
}

// promptForRuns is promptForRun for all that waited for one answer, one after
// the other. For an operation there is one.
func (e *Env) promptForRuns(runs []*permissionRun, key permissionKey) {
	if len(runs) == 0 {
		return
	}
	for _, r := range runs {
		r.asking = true
		r.w.busy(true)
	}
	var prompt func() error
	if key.op != "" {
		prompt = runs[0].w.Prompt
	}
	e.awaitPermission(key, prompt, func(err error) { e.answerRuns(runs, key, err) })
}

// answerRuns goes on with runs, for err of the system's prompt for key.
func (e *Env) answerRuns(runs []*permissionRun, key permissionKey, err error) {
	if len(runs) == 0 {
		return
	}
	r, next := runs[0], func() { e.answerRuns(runs[1:], key, err) }
	w := r.w // a later click's, it may be
	goOn := func(err error) {
		if err != nil || !w.StartsCore || e.API.Status().Core == model.CoreRunning {
			next()
			return
		}
		rest := []*permissionRun{nil} // next goes on after the first
		for _, r := range runs[1:] {
			if !r.w.StartsCore {
				rest = append(rest, r)
				continue
			}
			r.asking = false
			r.w.busy(false)
			e.endPermissionRun(r)
		}
		runs = rest
		next()
	}
	r.asking = false
	w.busy(false)
	if err == nil && (w.PageOpen == nil || w.PageOpen()) && (w.Conflict == nil || !w.Conflict()) {
		r.next = goOn
		e.doPermitted(r)
		return
	}
	if refused, no := app.AuthNeeded(err); no && refused.State.UserCanGive() {
		e.keepPermissionRun(r, key)
	}
	e.endPermissionRun(r)
	if err != nil {
		w.tell(err)
	}
	next()
}

// keepPermissionRun has r done should the user give key in the system
// settings, which have nothing for the keychain.
func (e *Env) keepPermissionRun(r *permissionRun, key permissionKey) {
	if key.op != "" || key.id == perm.Keychain {
		return
	}
	w, at, had := r.w, r.at, r.had
	e.permissions.later.Keep(app.ByUser(), key.id, app.Work{Name: w.Name, PageOpen: w.PageOpen, Conflict: w.Conflict,
		Do: func(app.Source) error {
			r := e.newPermissionRun(w, at)
			r.had = had
			e.promptForRun(r, key)
			return nil
		}}, at)
}

// awaitPermission has the system prompt for key, with prompt where that is not
// nil, and done is told on the UI thread how that ended.
func (e *Env) awaitPermission(key permissionKey, prompt func() error, done func(err error)) {
	p := &e.permissions
	if p.asking == nil {
		p.asking = map[permissionKey]int{}
	}
	p.asking[key]++
	delete(p.failed, key)
	e.redraw()
	e.Then(func() error {
		switch {
		case prompt != nil:
			return prompt()
		case key.op != "":
			return e.API.RunPermissionOp(key.op)
		}
		return e.API.RequestPermissions([]app.Permission{key.id})
	}, func(err error) {
		if p.asking[key]--; p.asking[key] == 0 {
			delete(p.asking, key)
		}
		if _, refused := app.AuthNeeded(err); err != nil && !refused && !errors.Is(err, app.ErrAuthCanceled) {
			if p.failed == nil {
				p.failed = map[permissionKey]bool{}
			}
			p.failed[key] = true
		}
		done(err)
	})
}

// PermissionAsker is what AskPermission and RunPermissionOp are called from,
// when there is more to it than a button.
type PermissionAsker struct {
	// Agreed is told as the user says yes to our question before the system
	// prompts, for what gave the focus to it; nil for nobody.
	Agreed func()
	// ShowsProblem reports, once it has failed, whether what the user looks at
	// shows PermissionStatus.Problem by itself: the reason is not notified as
	// well then. nil: it does not.
	ShowsProblem func() bool
}

// AskPermission has the system prompt for id, for a button of its own (重试,
// 继续) rather than one of a feature, which is WithPermission. A refusal shows
// where the permission does; what else went wrong, with the prompt or with
// what the service does upon it, is notified.
func (e *Env) AskPermission(id app.Permission, from ...PermissionAsker) {
	e.askPermission(permissionKey{id: id}, from)
}

// RunPermissionOp is AskPermission for an operation the system prompts for
// each time: 卸载…, 移除…, 切换….
func (e *Env) RunPermissionOp(op app.PermissionOp, from ...PermissionAsker) {
	e.askPermission(keyOfOp(op), from)
}

func (e *Env) askPermission(key permissionKey, from []PermissionAsker) {
	var by PermissionAsker
	if len(from) > 0 {
		by = from[0]
	}
	ask := func() {
		if e.permissions.asking[key] > 0 {
			return
		}
		e.awaitPermission(key, nil, func(err error) {
			_, refused := app.AuthNeeded(err)
			if err == nil || refused || errors.Is(err, app.ErrAuthCanceled) {
				return
			}
			// The line may still say what an older one failed for.
			if st, _ := e.permission(key.id); st.Problem == err.Error() && by.ShowsProblem != nil && by.ShowsProblem() {
				return
			}
			e.Failed(e.permissionFailed(key), err)
		})
	}
	q := e.permissionQuestion(key)
	switch {
	case q.leaves:
		ask = func() { e.OpenPermissionSettings(key.id) }
	case q.title == "":
		ask()
		return
	}
	agreed := func() {
		if by.Agreed != nil {
			by.Agreed()
		}
		ask()
	}
	if key == (permissionKey{id: perm.Keychain}) {
		e.askKeychainQuestion(q, "", agreed)
		return
	}
	e.askPermissionQuestion("", key, q, agreed)
}

// permissionFailed is the title when what the system was to prompt for, or what
// the service does upon the answer, went wrong. Either may have, so an operation
// is not said to have been left undone.
func (e *Env) permissionFailed(key permissionKey) string {
	var op string
	switch key.op {
	case "":
		name, _ := PermissionName(key.id)
		if st, _ := e.permission(key.id); st.State.Given() {
			return i18n.Tf("「%s」已授权，但没有完全生效", name)
		}
		return i18n.Tf("「%s」授权没有完成", name)
	case perm.RemoveHelper:
		op = i18n.T("卸载权限组件")
	case perm.RegisterCore:
		op = i18n.T("切换内核")
	case perm.RemoveCertificate:
		op = i18n.T("移除抓包根证书")
	case perm.MergeKeychain:
		op = i18n.T("合并已保存的密码")
	default:
		op, _ = app.PermissionOpText(key.op) // 重新生成…, 移除旧的…
	}
	return i18n.Tf("「%s」没有完成", op)
}

// CancelPermission stops waiting for the user's answer about id.
func (e *Env) CancelPermission(id app.Permission) {
	e.offUI(func() { _ = e.API.CancelPermission(id) }) // it knows id, and has nothing else to say
}

// OpenPermissionSettings opens the page of id in the system settings.
func (e *Env) OpenPermissionSettings(id app.Permission) {
	e.Try(i18n.T("没能打开系统设置"), func() error { return e.API.OpenPermissionSettings(id) }, nil)
}

// RecheckPermissions has the system asked anew how the permissions stand: as
// something that shows them comes up (a page, the tray's panel), and as the
// window comes to the front. Safe from any goroutine.
func (e *Env) RecheckPermissions() {
	e.CameToFront()
	e.offUI(e.API.RecheckPermissions)
}

// CameToFront notes that the user may have changed something in the system
// meanwhile; a page that shows such a thing looks again once Fronts differs.
func (e *Env) CameToFront() { e.fronts.Add(1) }

// Fronts counts CameToFront.
func (e *Env) Fronts() uint32 { return e.fronts.Load() }

// ResumePermitted does what waited for a permission the user has given
// meanwhile, while the window is in front (InFront): it may make the system
// prompt for the next one. The shell calls it as the window comes to the
// front and as the permissions change, on the UI thread.
func (e *Env) ResumePermitted() {
	if e.InFront != nil && !e.InFront() {
		return
	}
	for _, st := range e.API.Permissions() {
		if !st.State.Given() {
			continue
		}
		for _, w := range e.permissions.later.Take(st.ID, time.Now()) {
			_ = w.Resume() // it goes on by itself, and tells its Done
		}
	}
}

func (e *Env) offUI(fn func()) {
	if e.Go != nil {
		e.Go(fn)
		return
	}
	fn()
}

// Permissions are those in use (API.Permissions). A helper that does not fit
// is there, though the service cannot use it: it is 待授权 while TUN is missed
// for it, and given as far as anybody is concerned who does not want TUN.
func (e *Env) Permissions() []app.PermissionStatus {
	all := slices.Clone(e.API.Permissions())
	if !e.API.Status().HelperReinstall {
		return all
	}
	i := slices.IndexFunc(all, func(st app.PermissionStatus) bool { return st.ID == perm.Helper })
	if i < 0 {
		i = 0
		for i < len(all) && slices.Index(perm.All, all[i].ID) < slices.Index(perm.All, perm.Helper) {
			i++
		}
		all = slices.Insert(all, i, app.PermissionStatus{ID: perm.Helper, State: perm.NotAsked})
	}
	switch st := &all[i]; {
	case e.TUNMissing():
		st.Pending = true
		if st.State.Given() { // before the update
			st.State = perm.NotAsked
		}
	case st.State == perm.NotAsked && !st.Pending && !st.Waiting:
		st.State = perm.Allowed
	}
	return all
}

// permission is how id stands; ok is false for one that is not in use.
func (e *Env) permission(id app.Permission) (st app.PermissionStatus, ok bool) {
	for _, st := range e.Permissions() {
		if st.ID == id {
			return st, true
		}
	}
	return app.PermissionStatus{ID: id}, false
}

// permissionQuestion is what is said before the system prompts (§1.1): for
// what is installed, or takes a password. Without a title nothing is: the
// prompt says enough. leaves: there is no prompt, only the system settings.
type permissionQuestion struct {
	title, body, ok string
	danger, leaves  bool
}

func (e *Env) permissionQuestion(key permissionKey) permissionQuestion {
	goOn := i18n.T("继续|授权")
	switch key.op {
	case perm.RemoveHelper:
		return permissionQuestion{title: i18n.T("卸载权限组件"), body: i18n.T("TUN 模式将关闭，下次开启时要重新安装。"), ok: i18n.T("卸载"), danger: true}
	case perm.RegisterCore:
		return permissionQuestion{title: i18n.T("切换内核？"), body: e.corePassword(), ok: i18n.T("切换")}
	case perm.RemoveCertificate:
		return permissionQuestion{title: i18n.T("移除抓包根证书"), body: i18n.T("从系统信任中移除这张根证书。系统会要求确认。"), ok: i18n.T("移除"), danger: true}
	case perm.MergeKeychain:
		body := i18n.T("把已保存的密码合并到一处，系统可能连续询问几次。")
		if e.Mac {
			body = i18n.T("把已保存的密码合并到一处，macOS 可能连续询问几次。")
		}
		return permissionQuestion{title: i18n.T("合并已保存的密码"), body: body, ok: goOn}
	}
	switch key.id {
	case perm.Keychain:
		if e.Linux {
			return permissionQuestion{title: i18n.T("需要解锁密钥环"), body: i18n.T("订阅链接和节点密码的密钥存在里面。"), ok: goOn}
		}
		return permissionQuestion{title: i18n.T("需要访问钥匙串"), body: i18n.T("订阅链接和节点密码的密钥存在钥匙串里。Lanflow 更新后，macOS 要重新确认。选「始终允许」，到下次更新前不再询问。"), ok: goOn}
	case perm.Helper:
		if e.API.Status().HelperReinstall {
			return permissionQuestion{title: i18n.T("重新安装权限组件"), body: i18n.T("Lanflow 或内核更换版本后，要重装组件才能用 TUN 模式。需要管理员密码。"), ok: i18n.T("重新安装")}
		}
		return permissionQuestion{title: i18n.T("安装权限组件"), body: i18n.T("它随系统运行，为 TUN 模式创建虚拟网卡。需要管理员密码，Lanflow 更新后可能要再输一次。"), ok: i18n.T("安装")}
	case perm.Certificate:
		if e.Mobile {
			return permissionQuestion{title: i18n.T("信任抓包根证书"), body: i18n.T("安装描述文件后，还要在「证书信任设置」里打开。"), ok: e.OpenSettingsLabel(), leaves: true}
		}
		body := i18n.T("系统会要求登录密码。")
		if e.Windows {
			body = i18n.T("系统会要求确认。")
		}
		return permissionQuestion{title: i18n.T("安装抓包根证书"), body: body, ok: i18n.T("安装")}
	case perm.InstallApps:
		return permissionQuestion{title: i18n.T("允许安装应用"), body: i18n.T("Android 要你先允许 Lanflow 安装应用。打开后返回这里，会继续安装。"), ok: e.OpenSettingsLabel(), leaves: true}
	}
	return permissionQuestion{}
}

// OpenSettingsLabel is the button that leaves for the system settings, as the
// device calls them.
func (e *Env) OpenSettingsLabel() string {
	if e.Mobile {
		return i18n.T("打开系统设置|手机")
	}
	return i18n.T("打开系统设置")
}
