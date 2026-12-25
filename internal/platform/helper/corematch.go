package helper

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"lanflow/internal/platform/helper/protocol"
)

// checkCore compares bin with the copy of the core the helper runs. It
// returns ErrCoreMismatch only when both could be read and differ: a helper
// that does not say where its copy is, or a copy this user cannot read,
// passes, and the helper decides at the start.
func checkCore(ctx context.Context, c *protocol.Client, bin string) error {
	if copied, same := registeredCore(ctx, c, bin); copied != "" && !same {
		return ErrCoreMismatch
	}
	return nil
}

// registeredCore returns the helper's copy of the core, "" when it cannot be
// told or compared, and whether bin has the same content.
func registeredCore(ctx context.Context, c *protocol.Client, bin string) (copied string, same bool) {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	resp, err := c.Call(ctx, protocol.Request{Op: protocol.OpPing})
	if err != nil || !resp.OK || resp.CorePath == "" {
		return "", false
	}
	same, err = sameContent(bin, resp.CorePath)
	if err != nil {
		return "", false
	}
	return resp.CorePath, same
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
