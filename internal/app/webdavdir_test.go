package app

import (
	"context"
	"errors"
	"testing"
)

// TestWebDAVDirDotSegments: a remote directory with "." or ".." segments
// would reach outside the configured path on the server: saving it is
// refused, and a request for such a path is never sent.
func TestWebDAVDirDotSegments(t *testing.T) {
	t.Parallel()
	h, dav := webdavHarness(t)
	for _, dir := range []string{"..", "../other", "a/../../b", "./x", "a/."} {
		set := h.s.Settings()
		set.WebDAV.Dir = dir
		if err := h.s.SaveSettings(set); !errors.Is(err, errWebDAVDotSegment) {
			t.Errorf("saving Dir %q: %v", dir, err)
		}
	}
	set := h.s.Settings()
	set.WebDAV.Dir = "a/b"
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatalf("a nested directory: %v", err)
	}
	if err := h.s.TestWebDAV(); err != nil {
		t.Fatalf("test connection with a nested directory: %v", err)
	}
	c, _, err := h.s.webdavClient(false)
	if err != nil {
		t.Fatal(err)
	}
	before := len(dav.names())
	if _, err := c.list(context.Background(), "../escape"); !errors.Is(err, errWebDAVDotSegment) {
		t.Fatalf("a request for ../escape: %v", err)
	}
	if err := c.put(context.Background(), "a/../../x.yaml", []byte("x"), "text/plain"); !errors.Is(err, errWebDAVDotSegment) {
		t.Fatalf("a put through ..: %v", err)
	}
	if len(dav.names()) != before {
		t.Fatal("a file was written through a .. path")
	}
}
