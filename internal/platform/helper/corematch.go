package helper

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"time"

	"lanflow/internal/platform/helper/protocol"
)

// checkCore looks for bin among the copies of the cores the helper runs. It
// returns ErrCoreMismatch only when all of them could be read and differ: a
// helper that does not say where they are, or a copy this user cannot read,
// passes, and the helper decides at the start. So does one that is slow. That
// there is none to ask is ErrNotRunning.
func checkCore(ctx context.Context, c *protocol.Client, bin string) error {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	resp, err := c.Call(ctx, protocol.Request{Op: protocol.OpPing})
	switch {
	case isTransport(err) && ctx.Err() == nil && !isTimeoutErr(err):
		return fmt.Errorf("%w: %w", ErrNotRunning, err)
	case err != nil || !resp.OK:
		return nil
	}
	if copied, told := copyOf(resp, bin); copied == "" && told {
		return ErrCoreMismatch
	}
	return nil
}

// registeredCore returns the helper's copy of bin, "" for none or when that
// cannot be told.
func registeredCore(ctx context.Context, c *protocol.Client, bin string) string {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	resp, err := c.Call(ctx, protocol.Request{Op: protocol.OpPing})
	if err != nil || !resp.OK {
		return ""
	}
	copied, _ := copyOf(resp, bin)
	return copied
}

// copyOf returns the copy of bin of the helper that answered resp, "" for
// none, and whether that could be told.
func copyOf(resp protocol.Response, bin string) (copied string, told bool) {
	cores := resp.Cores
	if len(cores) == 0 && resp.CorePath != "" {
		cores = []string{resp.CorePath}
	}
	if _, err := os.Stat(bin); err != nil {
		return "", false
	}
	told = len(cores) > 0
	for _, p := range cores {
		same, err := sameContent(bin, p)
		switch {
		case len(resp.Cores) > 0 && errors.Is(err, fs.ErrNotExist):
			// It names a copy that is gone: registering bin puts it back.
		case err != nil:
			told = false
		case same:
			return p, true
		}
	}
	return "", told
}

func sameContent(a, b string) (bool, error) {
	sa, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	sb, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	if !sa.Mode().IsRegular() || !sb.Mode().IsRegular() {
		return false, fmt.Errorf("not a regular file: %s, %s", a, b)
	}
	if sa.Size() != sb.Size() {
		return false, nil
	}
	ha, err := knownSums.of(a, sa)
	if err != nil {
		return false, err
	}
	hb, err := knownSums.of(b, sb)
	return ha == hb, err
}

// sumCache keeps the digests of files that have not changed since: a core is
// tens of megabytes, and every start asks. Nothing is trusted because of it;
// the helper hashes what it runs itself.
type sumCache struct {
	mu   sync.Mutex
	sums map[string]fileSum
}

type fileSum struct {
	size int64
	mod  time.Time
	sum  string
}

var knownSums = sumCache{sums: map[string]fileSum{}}

func (c *sumCache) of(path string, fi os.FileInfo) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if k, ok := c.sums[path]; ok && k.size == fi.Size() && k.mod.Equal(fi.ModTime()) {
		return k.sum, nil
	}
	sum, err := fileSHA256(path)
	if err != nil {
		return "", err
	}
	c.sums[path] = fileSum{fi.Size(), fi.ModTime(), sum}
	return sum, nil
}
