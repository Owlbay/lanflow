package split

import (
	"context"
	"errors"
	"fmt"

	"lanflow/internal/i18n"
	"lanflow/internal/rpc"
)

// A window ends a service that is not its own and starts one in its place
// (Connect): right for an update, or for a second copy of the released app,
// wrong for a development build, which would cut the connections of the
// Lanflow in use. Development builds therefore ask OtherCopy first and set
// ConnectOptions.KeepOthers.

// OtherCopyError: the local interface is served by another copy of Lanflow
// than this executable.
type OtherCopyError struct {
	PID int    // 0 = unknown
	Exe string // "" = unknown
	Err error  // why it could not be identified, if so
}

func (e *OtherCopyError) Unwrap() error { return e.Err }

// Error is for the user, translated.
func (e *OtherCopyError) Error() string {
	who := e.Exe
	switch {
	case who != "" && e.PID > 0:
		who = fmt.Sprintf("%s, PID %d", who, e.PID)
	case who == "" && e.PID > 0:
		who = fmt.Sprintf("PID %d", e.PID)
	case who == "" && e.Err != nil:
		who = e.Err.Error()
	}
	return i18n.Tf("另一份 Lanflow 正在运行（%s）。开发版不会结束它：请先退出它再运行开发版，或设置 LANFLOW_FAKE=1 改用模拟数据。", who)
}

// OtherCopy returns an *OtherCopyError when another copy of Lanflow serves
// the local interface, nil when nobody does or this executable does. One
// that runs but cannot be identified counts as another copy.
func OtherCopy(ctx context.Context, dataDir, version string) error {
	return findOther(ctx, rpc.DialOptions{DataDir: dataDir, Version: version})
}

// OtherCopyOfData is OtherCopy for the interface that belongs to the data
// directory, whatever $LANFLOW_SOCKET says: a real service on a socket of
// its own still takes over the core of that directory.
func OtherCopyOfData(ctx context.Context, dataDir, version string) error {
	return findOther(ctx, rpc.DialOptions{DataDir: dataDir, Version: version, IgnoreEnv: true})
}

func findOther(ctx context.Context, o rpc.DialOptions) error {
	o.Client = rpc.KindCtl
	c, err := rpc.Dial(ctx, o)
	if errors.Is(err, rpc.ErrNotRunning) {
		return nil
	}
	pid := 0
	if err == nil {
		pid = c.Welcome().PID
		_ = c.Close()
	} else if p, ok := protocolMismatch(err); ok {
		pid, err = p, nil
	}
	return otherCopy(pid, err)
}

func otherCopy(pid int, err error) error {
	if pid <= 0 {
		return &OtherCopyError{Err: err}
	}
	exe, same := rpc.SameProgram(pid)
	if same {
		return nil
	}
	return &OtherCopyError{PID: pid, Exe: exe}
}
