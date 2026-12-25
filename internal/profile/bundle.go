package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// Bundle item kinds (spec data-bundle-sync §设计 1).
const (
	BundleLocal     = "local"
	BundleAggregate = "aggregate"
	BundleTemplate  = "template"
	BundleContent   = "content"
)

// BundleItem is one data item of the data bundle: Plain is the plaintext
// JSON (or, for BundleContent, the raw content bytes). Vault-sealed fields
// are always opened, so the same item is identical on every device.
type BundleItem struct {
	Kind  string
	ID    string
	Name  string
	Plain []byte
}

type bundleLocal struct {
	Sub            model.Subscription `json:"sub"`
	Content        []byte             `json:"content"` // base64 in JSON
	LegacyOverride string             `json:"legacyOverride"`
	// LegacyOverrideType is the override's model.Override.Type: "" (YAML,
	// also what items written before script overrides carry) or
	// model.OverrideJS.
	LegacyOverrideType string `json:"legacyOverrideType,omitempty"`
}

type bundleAggregate struct {
	Sub  model.Subscription  `json:"sub"`
	Spec model.AggregateSpec `json:"spec"`
}

// bundleSub strips the runtime fields of a subscription; what stays is
// what the user configured.
func bundleSub(sub model.Subscription) model.Subscription {
	sub.Current, sub.Updating, sub.NeedsURL, sub.LinkLocked = false, false, false, false
	sub.FilePath = ""
	sub.Upload, sub.Download, sub.Total = 0, 0, 0
	sub.Expire, sub.UpdatedAt = time.Time{}, time.Time{}
	sub.LastError, sub.SourceProblems = "", false
	sub.ETag, sub.LastModified, sub.ContentHash = "", "", ""
	return sub
}

// BundleItems exports the local file subscriptions, the aggregate
// subscriptions, the aggregate templates and, when includeContent, the
// downloaded content of link subscriptions as data items.
func (s *Store) bundleItems(includeContent bool) ([]BundleItem, error) {
	st := s.s
	var out []BundleItem
	for _, sub := range st.list() {
		if !validID(sub.ID) {
			continue
		}
		switch {
		case sub.Source == model.SourceAggregate:
			spec, ok, err := st.bundleSpec(sub.ID)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			plain, err := json.Marshal(bundleAggregate{Sub: bundleSub(sub), Spec: spec})
			if err != nil {
				return nil, err
			}
			out = append(out, BundleItem{BundleAggregate, sub.ID, sub.Name, plain})
		case sub.Source == "file":
			content, err := st.readContent(sub.ID)
			if err != nil {
				return nil, err
			}
			lo := bundleLocal{Sub: bundleSub(sub), Content: content, LegacyOverride: st.legacyOverride(sub.ID)}
			if o, ok := st.getOverride(sub.ID); ok && lo.LegacyOverride != "" {
				lo.LegacyOverrideType = o.Type
			}
			plain, err := json.Marshal(lo)
			if err != nil {
				return nil, err
			}
			out = append(out, BundleItem{BundleLocal, sub.ID, sub.Name, plain})
		case includeContent:
			content, err := st.readContent(sub.ID)
			if err != nil {
				return nil, err
			}
			if len(content) > 0 {
				out = append(out, BundleItem{BundleContent, sub.ID, sub.Name, content})
			}
		}
	}
	tpls, err := st.aggregateTemplates()
	if err != nil {
		return nil, err
	}
	for _, t := range tpls {
		plain, err := json.Marshal(t)
		if err != nil {
			return nil, err
		}
		out = append(out, BundleItem{BundleTemplate, t.ID, t.Name, plain})
	}
	return out, nil
}

// readContent is the content of id, nil when it was never downloaded.
func (s *store) readContent(id string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := os.ReadFile(s.contentPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf(i18n.T("无法读取订阅内容：%w"), err)
	}
	return data, nil
}

// bundleSpec reads the spec of aggregate id with its sealed sources opened;
// ok is false when there is no spec file.
func (s *store) bundleSpec(id string) (model.AggregateSpec, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := os.ReadFile(s.aggregatePath(id))
	if errors.Is(err, os.ErrNotExist) {
		return model.AggregateSpec{}, false, nil
	}
	if err != nil {
		return model.AggregateSpec{}, false, err
	}
	var spec model.AggregateSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return model.AggregateSpec{}, false, fmt.Errorf(i18n.T("聚合订阅 %s 的配置已损坏：%w"), id, err)
	}
	if err := openAggregateSpec(s.vault, id, &spec); err != nil {
		return model.AggregateSpec{}, false, fmt.Errorf(i18n.T("聚合订阅 %s 的配置解密失败：%w"), id, err)
	}
	return UpgradeAggregateSpec(spec), true, nil
}

// ApplyBundleItem writes a data item into the store, replacing the item of
// the same ID. A non-empty newID stores it as a copy under that ID, with
// "（副本）" added to the name, leaving the item of the original ID alone.
func (s *Store) applyBundleItem(it BundleItem, newID string) error {
	st := s.s
	id := it.ID
	if newID != "" {
		id = newID
	}
	switch it.Kind {
	case BundleLocal, BundleAggregate, BundleContent:
		if !validID(id) {
			return fmt.Errorf(i18n.T("订阅 ID 无效：%q"), id)
		}
	case BundleTemplate:
		if id == "" {
			return fmt.Errorf(i18n.T("订阅 ID 无效：%q"), id)
		}
	default:
		return fmt.Errorf(i18n.T("数据项种类无效：%q"), it.Kind)
	}
	bad := func(err error) error {
		return fmt.Errorf(i18n.T("数据项 %s/%s 的内容无效：%w"), it.Kind, it.ID, err)
	}

	switch it.Kind {
	case BundleLocal:
		var p bundleLocal
		if err := json.Unmarshal(it.Plain, &p); err != nil {
			return bad(err)
		}
		sub := st.bundleTarget(p.Sub, id, newID != "")
		sub.Source = "file"
		if newID != "" {
			// The original's own override entry is not the copy's.
			sub.Overrides = without(sub.Overrides, it.ID)
		}
		// Content first: the entry that points at it appears afterwards.
		if err := st.setContent(id, p.Content); err != nil {
			return err
		}
		if _, err := st.put(sub); err != nil {
			return err
		}
		return st.setLegacyOverride(id, p.LegacyOverrideType, p.LegacyOverride)
	case BundleAggregate:
		var p bundleAggregate
		if err := json.Unmarshal(it.Plain, &p); err != nil {
			return bad(err)
		}
		sub := st.bundleTarget(p.Sub, id, newID != "")
		sub.Source = model.SourceAggregate
		_, existed := st.get(id)
		// The language never changes, so an item without one, of a
		// subscription that has one here, went through a version that does
		// not know it: the groups keep their names.
		if cur, ok := st.aggregateSpec(id); ok && p.Spec.Lang == "" {
			p.Spec.Lang = cur.Lang
		}
		if _, err := st.put(sub); err != nil {
			return err
		}
		if err := st.setAggregateSpec(id, p.Spec); err != nil {
			if !existed {
				_ = st.delete(id)
			}
			return err
		}
		return nil
	case BundleTemplate:
		var t model.AggregateTemplate
		if err := json.Unmarshal(it.Plain, &t); err != nil {
			return bad(err)
		}
		t.ID = id
		if newID != "" {
			t.Name = copyName(t.Name)
		}
		list, err := st.aggregateTemplates()
		if err != nil {
			return err
		}
		for i := range list {
			if list[i].ID == id {
				list[i] = t
				return st.setAggregateTemplates(list)
			}
		}
		return st.setAggregateTemplates(append(list, t))
	default: // BundleContent
		if _, ok := st.get(id); !ok {
			return fmt.Errorf(i18n.T("订阅不存在（%s），可能已被删除"), id)
		}
		return st.setContent(id, it.Plain)
	}
}

// bundleTarget builds the index entry for an applied item: the item's
// configured fields, and the runtime fields of the entry already there.
func (s *store) bundleTarget(sub model.Subscription, id string, asCopy bool) model.Subscription {
	sub.ID = id
	sub.FilePath = ""
	if asCopy {
		sub.Name = copyName(sub.Name)
	}
	if cur, ok := s.get(id); ok {
		sub.Upload, sub.Download, sub.Total = cur.Upload, cur.Download, cur.Total
		sub.Expire, sub.UpdatedAt = cur.Expire, cur.UpdatedAt
		sub.LastError, sub.SourceProblems = cur.LastError, cur.SourceProblems
	}
	return sub
}

func copyName(name string) string { return fmt.Sprintf(i18n.T("%s（副本）"), name) }

// setSubscriptionUpdatedAt moves subscription id's UpdatedAt forward to t
// (specs/sync-use-saved-content §3): content written from the data bundle
// was saved at t on another device. A time that is not later than the one
// stored (or zero) changes nothing.
func (s *Store) setSubscriptionUpdatedAt(id string, t time.Time) error {
	st := s.s
	if !validID(id) {
		return fmt.Errorf(i18n.T("订阅 ID 无效：%q"), id)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	i := st.find(id)
	if i < 0 {
		return fmt.Errorf(i18n.T("订阅不存在（%s），可能已被删除"), id)
	}
	e := &st.index.Subscriptions[i]
	if t.IsZero() || !t.After(e.UpdatedAt) {
		return nil
	}
	old := e.UpdatedAt
	e.UpdatedAt = t
	if err := st.saveIndex(); err != nil {
		e.UpdatedAt = old
		return err
	}
	return nil
}

// DeleteBundleItem removes a data item: a subscription with its content and
// override, a template, or only the downloaded content. An item that is not
// there is not an error.
func (s *Store) deleteBundleItem(kind, id string) error {
	st := s.s
	switch kind {
	case BundleLocal, BundleAggregate:
		if _, ok := st.get(id); !ok {
			return nil
		}
		return st.delete(id)
	case BundleTemplate:
		list, err := st.aggregateTemplates()
		if err != nil {
			return err
		}
		out := list[:0:0]
		for _, t := range list {
			if t.ID != id {
				out = append(out, t)
			}
		}
		if len(out) == len(list) {
			return nil
		}
		return st.setAggregateTemplates(out)
	case BundleContent:
		if !validID(id) {
			return fmt.Errorf(i18n.T("订阅 ID 无效：%q"), id)
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		if err := os.Remove(st.contentPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return fmt.Errorf(i18n.T("数据项种类无效：%q"), kind)
}
