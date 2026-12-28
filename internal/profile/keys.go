package profile

import (
	"errors"
	"maps"
	"reflect"
	"slices"

	"gopkg.in/yaml.v3"
)

// WithKeys returns the config doc with what from says of some top-level keys,
// however either is written: a key that from lacks is removed. fields names
// them, each with the one field of it that counts, "" for all of it. doc comes
// back as it is when it says so already.
//
// An error means that doc cannot be made to say it: what the core would read
// in the result is checked, by its values.
func WithKeys(doc, from []byte, fields map[string]string) ([]byte, error) {
	var was, want map[string]any
	if err := errors.Join(yaml.Unmarshal(doc, &was), yaml.Unmarshal(from, &want)); err != nil {
		return nil, err
	}
	same := func(m map[string]any) bool {
		for key, field := range fields {
			v, ok := m[key]
			w, wok := want[key]
			if field != "" {
				in, _ := v.(map[string]any)
				win, _ := w.(map[string]any)
				v, ok = in[field]
				w, wok = win[field]
			}
			if ok != wok || !reflect.DeepEqual(v, w) {
				return false
			}
		}
		return true
	}
	if same(was) {
		return doc, nil
	}
	root, err := parseDoc(doc)
	if err != nil {
		return nil, err
	}
	src, err := parseDoc(from)
	if err != nil {
		return nil, err
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		to, of, name := root, src, key
		if field := fields[key]; field != "" {
			to, of, name = deref(mapGet(root, key)), deref(mapGet(src, key)), field
			if to == nil || to.Kind != yaml.MappingNode {
				continue // the check below tells
			}
		}
		if v := deref(mapGet(of, name)); v != nil {
			mapSet(to, name, v)
		} else {
			mapDelete(to, name)
		}
	}
	out, err := encodeDoc(root)
	if err != nil {
		return nil, err
	}
	var is map[string]any
	if err := yaml.Unmarshal(out, &is); err != nil {
		return nil, err
	}
	ok := same(is)
	for key, field := range fields { // the rest is to be as it was
		if field == "" {
			delete(was, key)
			delete(is, key)
			continue
		}
		for _, m := range []map[string]any{was, is} {
			if in, isMap := m[key].(map[string]any); isMap {
				delete(in, field)
			}
		}
	}
	if !ok || !reflect.DeepEqual(was, is) {
		return nil, errors.New("the config cannot be told apart by its keys")
	}
	return out, nil
}
