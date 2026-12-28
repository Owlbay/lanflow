package app

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/profile"
)

// The ordered override list (model.Override, docs/design.md §6.9). Every
// change goes through opMu like a subscription switch: the composed config
// of a subscription the entry takes part in is validated with the core
// (mihomo -t) before the store changes, and the running core reloads when
// the current subscription is affected.

var errOverrideMissing = i18n.Error("覆写不存在，可能已被删除。")

// hasID reports whether ids holds id.
func hasID(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// OverrideList returns the override list in order.
func (s *Service) OverrideList() []model.Override {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.Override(nil), s.state.overrides.List...)
}

// overrideTakesPart reports whether o takes part in sub's config.
func overrideTakesPart(o model.Override, sub model.Subscription) bool {
	return o.Global || hasID(sub.Overrides, o.ID)
}

// affectsCurrent reports whether a change of o changes the current
// subscription's config.
func (s *Service) affectsCurrent(o model.Override) bool {
	cur, ok := s.d.store.Current()
	return ok && overrideTakesPart(o, cur)
}

// validateOverrideLocked checks o: the composed config of the subscription
// args names (else the current one when o takes part in it, else the
// first one it takes part in) passes the core's validation; when no
// subscription uses o, only its syntax is checked (YAML, or a script that
// compiles and defines main). When the validated target is the current
// subscription, the prepared artifact is returned so the caller can hand it
// straight to reloadPrepared instead of composing and running mihomo -t a
// second time. opMu must be held.
func (s *Service) validateOverrideLocked(o model.Override, args composeArgs) (*prepared, error) {
	syntax := func() (*prepared, error) {
		if strings.TrimSpace(o.Text) == "" {
			return nil, nil
		}
		if o.IsScript() {
			if err := profile.CheckOverrideScript(o.Text); err != nil {
				return nil, fmt.Errorf(i18n.T("覆写未保存，%v"), err)
			}
			return nil, nil
		}
		if _, err := profile.ApplyOverride([]byte("{}\n"), o.Text); err != nil {
			return nil, fmt.Errorf(i18n.T("覆写未保存，%v"), err)
		}
		return nil, nil
	}
	if !o.Enabled {
		return syntax()
	}
	cur, hasCur := s.d.store.Current()
	target := args.subID
	if target == "" {
		if hasCur && overrideTakesPart(o, cur) {
			target = cur.ID
		} else {
			for _, sub := range s.d.store.List() {
				if overrideTakesPart(o, sub) {
					target = sub.ID
					break
				}
			}
		}
	}
	if target == "" {
		return syntax()
	}
	args.subID = target
	args.ov = &o
	p, err := s.prepare(args)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("覆写未保存，%v"), err)
	}
	if hasCur && target == cur.ID {
		return &p, nil
	}
	p.discard()
	return nil, nil
}

// applyOverrideChangeLocked refreshes the caches after the store changed
// and reloads the core when the current subscription's config changed,
// reusing prep when non-nil to avoid a duplicate Compose + mihomo -t.
// opMu must be held.
func (s *Service) applyOverrideChangeLocked(o model.Override, prep *prepared) error {
	affects := s.affectsCurrent(o)
	s.refreshStore(TopicSettings)
	if affects {
		if prep != nil {
			return s.reloadPrepared(*prep)
		}
		return s.reloadLocked()
	}
	if prep != nil {
		prep.discard()
	}
	return nil
}

// overridesUndo returns what takes a change of the overrides from here on back
// when err, what the reload for it returned, asks for that (takenBack). It
// returns err. opMu must be held.
func (s *Service) overridesUndo() func(err error) error {
	list, subs := s.d.store.Overrides(), s.d.store.List()
	return func(err error) error {
		if !takenBack(err) {
			return err
		}
		uerr := s.storeOverrides(list)
		for _, sub := range subs { // a deleted one is not selected any more
			if now, ok := s.d.store.Get(sub.ID); ok && uerr == nil && !equalStrings(now.Overrides, sub.Overrides) {
				_, uerr = s.mergeSub(sub.ID, func(cur *model.Subscription) { cur.Overrides = sub.Overrides })
			}
		}
		if uerr != nil {
			s.alog.Warnf("take the change of the overrides back: %v", uerr)
		}
		s.refreshStore(TopicSettings, TopicSubs)
		return err
	}
}

// fetchOverride downloads a URL override: its text, and the type detected
// from the link's extension and the content (profile.DetectOverrideType).
func (s *Service) fetchOverride(rawURL string) (string, string, error) {
	if u, err := url.Parse(strings.TrimSpace(rawURL)); err != nil {
		return "", "", errors.New(i18n.T("覆写链接无效。请输入以 http:// 或 https:// 开头的完整链接。"))
	} else if err := netx.ValidateURL(u, s.fetchSafeOptions()); err != nil {
		return "", "", fmt.Errorf(i18n.T("下载覆写失败：目标地址被安全策略拦截（%v）"), err)
	}
	ctx, cancel := s.svcCtx(fetchTimeout)
	defer cancel()
	text, typ, err := profile.FetchOverride(ctx, s.fetchClient(true, 0), rawURL)
	if err != nil {
		return "", "", fmt.Errorf(i18n.T("下载覆写失败：%w"), err)
	}
	return text, typ, nil
}

// overrideType resolves the type the interface asked for: "" keeps the
// entry's own type (YAML when it has none).
func overrideType(typ, current string) (string, error) {
	switch typ {
	case "":
		if current == model.OverrideJS {
			return model.OverrideJS, nil
		}
		return model.OverrideYAML, nil
	case model.OverrideYAML, model.OverrideJS:
		return typ, nil
	}
	return "", errors.New(i18n.T("覆写类型无效。"))
}

// overrideTypeName names an override type in messages.
func overrideTypeName(typ string) string {
	if typ == model.OverrideJS {
		return i18n.T("JavaScript 脚本")
	}
	return "YAML"
}

// SaveOverrideEntry adds or updates an override entry (API).
func (s *Service) SaveOverrideEntry(in model.Override) (out model.Override, err error) {
	defer func() { s.logOp("save override entry "+in.Name, err) }()
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return in, errors.New(i18n.T("请填写覆写名称。"))
	}
	if in.Source == model.OverrideURL {
		in.URL = strings.TrimSpace(in.URL)
		u, err := url.Parse(in.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return in, errors.New(i18n.T("覆写链接无效。请输入以 http:// 或 https:// 开头的完整链接。"))
		}
		if err := netx.ValidateURL(u, s.fetchSafeOptions()); err != nil {
			return in, fmt.Errorf(i18n.T("覆写链接被安全策略拦截：%v"), err)
		}
	} else {
		in.Source, in.URL = model.OverrideLocal, ""
	}
	typ, err := overrideType(in.Type, "")
	if err != nil {
		return in, err
	}
	in.Type = typ
	// lookup finds the entry in being replaced. Only the legacy IDs may be
	// created by name: "global" and a subscription's ID (settings import).
	lookup := func() (model.Override, error) {
		if in.ID == "" {
			return model.Override{}, nil
		}
		old, ok := s.d.store.GetOverride(in.ID)
		if !ok {
			if _, isSub := s.d.store.Get(in.ID); in.ID != "global" && !isSub {
				return old, errOverrideMissing
			}
		}
		return old, nil
	}
	if in.Source == model.OverrideURL && strings.TrimSpace(in.Text) == "" {
		// Download before opMu is taken: it may take fetchTimeout, and
		// opMu holds up every start, stop, switch and settings change.
		if _, err := lookup(); err != nil {
			return in, err
		}
		text, typ, err := s.fetchOverride(in.URL)
		if err != nil {
			return in, err
		}
		in.Text, in.Type = text, typ
		in.UpdatedAt = s.d.now()
		// A link that serves a script would run code from that server on
		// every compose: a new one is saved off until the user, having seen
		// it, turns it on.
		if in.ID == "" && typ == model.OverrideJS {
			in.Enabled = false
		}
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	prev, err := lookup() // again under the lock: it may have gone meanwhile
	if err != nil {
		return in, err
	}
	if in.ID == "global" {
		in.Global = true
	}
	if in.ID == "" || in.Text != prev.Text || in.UpdatedAt.IsZero() {
		in.UpdatedAt = s.d.now()
	}
	prep, err := s.validateOverrideLocked(in, composeArgs{})
	if err != nil {
		return in, err
	}
	undo := s.overridesUndo()
	out, err = s.d.store.PutOverride(in)
	if err != nil {
		if prep != nil {
			prep.discard()
		}
		return in, fmt.Errorf(i18n.T("保存覆写失败：%v"), err)
	}
	// Both the old and the new form may touch the current config (e.g. a
	// global entry made local).
	if prev.ID != "" && s.affectsCurrent(prev) {
		s.refreshStore(TopicSettings)
		if prep != nil && s.affectsCurrent(out) {
			return out, undo(s.reloadPrepared(*prep))
		}
		if prep != nil {
			prep.discard()
		}
		return out, undo(s.reloadLocked())
	}
	return out, undo(s.applyOverrideChangeLocked(out, prep))
}

// DeleteOverrideEntry removes an override entry (API).
func (s *Service) DeleteOverrideEntry(id string) (err error) {
	defer func() { s.logOp("delete override "+id, err) }()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.deleteOverrideLocked(id)
}

func (s *Service) deleteOverrideLocked(id string) error {
	o, ok := s.d.store.GetOverride(id)
	if !ok {
		return nil
	}
	affects, undo := s.affectsCurrent(o), s.overridesUndo()
	if err := s.d.store.DeleteOverride(id); err != nil {
		return fmt.Errorf(i18n.T("删除覆写失败：%v"), err)
	}
	s.refreshStore(TopicSettings, TopicSubs)
	if affects {
		return undo(s.reloadLocked())
	}
	return nil
}

// MoveOverrideEntry moves an entry by delta positions (API).
func (s *Service) MoveOverrideEntry(id string, delta int) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	o, ok := s.d.store.GetOverride(id)
	if !ok {
		return errOverrideMissing
	}
	undo := s.overridesUndo()
	if err := s.d.store.MoveOverride(id, delta); err != nil {
		return fmt.Errorf(i18n.T("调整覆写顺序失败：%v"), err)
	}
	if o.Enabled {
		return undo(s.applyOverrideChangeLocked(o, nil))
	}
	s.refreshStore(TopicSettings)
	return nil
}

// UpdateOverrideEntry re-downloads a URL entry (API).
func (s *Service) UpdateOverrideEntry(id string) (err error) {
	defer func() { s.logOp("update override "+id, err) }()
	was, ok := s.d.store.GetOverride(id)
	if !ok {
		return errOverrideMissing
	}
	if was.Source != model.OverrideURL || was.URL == "" {
		return errors.New(i18n.T("这条覆写不是从链接导入的，无法更新。"))
	}
	// Download without opMu (see SaveOverrideEntry), then take the entry
	// as it is now: edits made during the download stay.
	text, typ, err := s.fetchOverride(was.URL)
	if err != nil {
		return err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	o, ok := s.d.store.GetOverride(id)
	if !ok {
		return errOverrideMissing
	}
	if o.Source != model.OverrideURL || o.URL != was.URL {
		return errors.New(i18n.T("这条覆写在下载期间被修改了，请重新更新。"))
	}
	// The server must not turn a YAML entry into a script (or back) behind
	// the user's back: a script runs on every compose.
	if was, _ := overrideType("", o.Type); was != typ {
		return fmt.Errorf(i18n.T("链接内容从 %s 变成了 %s，覆写未更新。确认要使用新内容的话，请删除这条覆写后重新导入。"), overrideTypeName(was), overrideTypeName(typ))
	}
	o.Text, o.Type = text, typ
	o.UpdatedAt = s.d.now()
	prep, err := s.validateOverrideLocked(o, composeArgs{})
	if err != nil {
		return fmt.Errorf(i18n.T("覆写未更新：%v"), err)
	}
	undo := s.overridesUndo()
	if _, err := s.d.store.PutOverride(o); err != nil {
		prep.discard()
		return fmt.Errorf(i18n.T("保存覆写失败：%v"), err)
	}
	return undo(s.applyOverrideChangeLocked(o, prep))
}

// overridesSnapshot builds the Overrides read from the store: the list,
// and the legacy views of its "global" and per-subscription entries.
func overridesSnapshot(list []model.Override, subs []model.Subscription) model.Overrides {
	ov := model.Overrides{PerSub: map[string]string{}, List: append([]model.Override(nil), list...)}
	ids := map[string]bool{}
	for _, sub := range subs {
		ids[sub.ID] = true
	}
	for _, o := range list {
		switch {
		case o.ID == "global":
			ov.Global = o.Text
		case ids[o.ID] && o.Text != "":
			ov.PerSub[o.ID] = o.Text
		}
	}
	return ov
}
