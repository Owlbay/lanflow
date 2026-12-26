package app

import (
	"context"
	"runtime"

	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// What the system prompts for each time, though the permission is given:
// removing the helper, having it accept another core, taking the trust in the
// root certificate back, merging the keychain's entries. A permission that
// stands says nothing about them, so they do not go through Authorize; the
// prompts are the same ones, one at a time (permask.go).

// PermissionOp names such an operation.
type PermissionOp = perm.Op

// permOp is an operation as the service does it (deps.permOps). What it is
// about, such as the core to register, the service knows: a window or an
// agent only names the kind.
type permOp struct {
	// needed reports whether there is something to do. It does not prompt,
	// and returns soon.
	needed func(ctx context.Context) bool
	// run makes the system prompt and does it, ending as perm.Item.Request
	// does: ErrAuthCanceled when the user closes the prompt, the error of ctx
	// when it was taken back. Nothing is changed before the user agrees, nor,
	// if that can still be helped, when they do so after ctx has ended; but
	// once it is done it returns nil, whatever has become of ctx. The wait for
	// the user counts toward no time limit.
	run func(ctx context.Context) error
	// after is what the service does once run is done, nil for nothing:
	// whoever asked, and also when they are gone. It is not for the callers of
	// Prompt to do, for the user may do op from the list of what is left.
	after permAfter
	// notOfPerm: that after failed is no trouble with the permission, and is
	// said elsewhere: it does not become its PermissionStatus.Problem.
	notOfPerm bool
}

// Prompt does op, which src wants. The user gets the system's prompt when its
// turn comes, and Prompt returns after the answer: nil when it is done with
// what follows (permOp.after), or there was nothing to do; ErrAuthCanceled
// when the user closed the prompt, called it off (CancelPermission) or closed
// the window. Then nothing was changed, unless the user had agreed already.
// Anything but the user gets an AuthError at once, and op is left for the
// user to do (待授权).
//
// Like Authorize it takes as long as the user does.
func (s *Service) Prompt(src Source, op PermissionOp) error {
	a := &s.perms
	id := op.Permission()
	if _, ok := s.d.permOps[op]; !ok {
		return &AuthError{Permission: id, State: perm.Unsupported, Op: op}
	}
	if src.click != nil {
		l := a.look(id, src.click)
		defer a.lookEnds(l)
	}
	if !s.opNeeded(op) {
		a.mu.Lock()
		f := a.follows[askKey{id, op}] // of the one who has just done it
		a.mu.Unlock()
		return s.waitFollow(src.click, f)
	}
	if src.click == nil {
		s.skipped(string(op))
		return &AuthError{Permission: id, State: s.lookAtPermission(id), Op: op}
	}
	return s.askUser(src.click, askKey{id, op}, "").err
}

// needOp is an AuthError while there is something to do for op: for the API
// methods, as needPermission.
func (s *Service) needOp(op PermissionOp) error {
	if s.d.permOps[op].needed == nil || !s.opNeeded(op) {
		return nil
	}
	id := op.Permission()
	return &AuthError{Permission: id, State: s.lookAtPermission(id), Op: op}
}

// opNeeded asks whether there is something to do for op. When there is not,
// it is not left for the user any more either.
func (s *Service) opNeeded(op PermissionOp) bool {
	if o, ok := s.d.permOps[op]; ok {
		ctx, cancel := s.svcCtx(permQueryTimeout)
		defer cancel()
		if o.needed(ctx) {
			return true
		}
	}
	s.settleSkipped(string(op))
	return false
}

// RunPermissionOp implements API.RunPermissionOp.
func (s *Service) RunPermissionOp(op PermissionOp) error {
	return s.RunPermissionOpFrom(context.Background(), op)
}

// RunPermissionOpFrom is RunPermissionOp for the window that is there until
// window ends.
func (s *Service) RunPermissionOpFrom(window context.Context, op PermissionOp) error {
	if v := s.waitingCore(); op == perm.RegisterCore && v != "" {
		return s.SwitchCoreFrom(window, v) // also if that needs nobody by now
	}
	return s.Prompt(byWindow(window), op)
}

// PermissionOpText is why op is left to be done, and what doing it means.
func PermissionOpText(op PermissionOp) (title, detail string) {
	switch op {
	case perm.RemoveHelper:
		return i18n.T("权限组件没有卸载"), i18n.T("卸载需要管理员密码。")
	case perm.RegisterCore:
		return i18n.T("新内核还没有启用"), i18n.T("切换需要管理员密码。")
	case perm.RemoveCertificate:
		return i18n.T("系统里还留着对抓包根证书的信任"), i18n.T("移除时系统会要求确认。")
	case perm.RegenerateCertificate:
		return i18n.T("重新生成抓包根证书"), i18n.T("系统会要求确认。")
	case perm.CleanCertificates:
		return i18n.T("移除旧的抓包根证书"), i18n.T("系统会要求确认。")
	case perm.MergeKeychain:
		detail = i18n.T("合并时，系统可能连续询问几次。")
		if runtime.GOOS == "darwin" {
			detail = i18n.T("合并时，macOS 可能连续询问几次。")
		}
		return i18n.T("已保存的密码还没有合并到一处"), detail
	}
	return i18n.T("缺少系统授权"), ""
}
