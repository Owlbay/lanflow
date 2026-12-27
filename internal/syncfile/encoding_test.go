package syncfile

import (
	"reflect"
	"testing"
)

// Another key, or a key of another type, is another encoding; what the file does
// not have is none.
func TestEncodingID(t *testing.T) {
	type sub struct{ URL string }
	type doc struct {
		Mode string
		Subs []sub
	}
	type withKey struct {
		Mode string
		Subs []struct {
			URL  string
			Name string
		}
	}
	type otherType struct {
		Mode int
		Subs []sub
	}
	type notWritten struct {
		Mode string
		Subs []sub
		Seen bool `sync:"-"`
	}
	id := func(v any) string { return encodingID(reflect.TypeOf(v)) }
	if id(doc{}) == id(withKey{}) || id(doc{}) == id(otherType{}) || id(doc{}) != id(notWritten{}) {
		t.Errorf("doc %s, with a key %s, of another type %s, with one not written %s", id(doc{}), id(withKey{}), id(otherType{}), id(notWritten{}))
	}
	if EncodingID() != id(Doc{}) || EncodingID() == id(doc{}) {
		t.Errorf("of the file: %s", EncodingID())
	}
}
