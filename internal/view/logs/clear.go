package logs

// 清空 with a way back (specs/ui-redesign §6). The service can only empty a
// whole log, so until the notification goes the page merely shows what came
// after 清空; then it empties the log and holds on to those lines, which it
// goes on showing. Lines are told apart by the numbers the service gives
// them (API.LogsSince), never by their time: the clock may be set back.

import (
	"fmt"
	"slices"
	"sync"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// logCap is how many lines the service holds of a log; with the lines the
// page holds itself it shows no more.
const logCap = 1000

// clearing is what 清空 has done to one source.
type clearing struct {
	// mu guards what follows: a commit writes it off the UI thread, and
	// holds it while it empties the log, so that no frame sees half of it.
	mu sync.Mutex
	// wait is the 清空 that 撤销 can still take back, nil when there is none.
	wait *wipe
	// held are the lines that came in between 清空 and the emptying of the
	// log, which took them with it.
	held []model.LogEntry
	// heldAt are the numbers of held.
	heldAt []uint64
	// mark is the number the service was at when the page emptied the log:
	// once a read from there says Reset, held is of no use any more (the
	// log was cleared elsewhere, or has dropped newer lines than these).
	mark uint64
}

// wipe is one 清空: the lines up to number at are gone with it.
type wipe struct{ at uint64 }

// serviceLog is the log of a source as the service has it.
func (p *Page) serviceLog(source int) []model.LogEntry {
	if source == 1 {
		return p.e.API.AppLogs()
	}
	return p.e.API.Logs()
}

// since is the log of a source after number n (API.LogsSince).
func (p *Page) since(source int, n uint64, limit int) model.LogPage {
	if source == 1 {
		return p.e.API.AppLogsSince(n, limit)
	}
	return p.e.API.LogsSince(n, limit)
}

// heldAfter returns where in held the lines after number n start, once those
// of no use any more are dropped. Call it with s.mu held.
func (p *Page) heldAfter(source int, n uint64) int {
	s := &p.clears[source]
	if len(s.held) > 0 && p.since(source, s.mark, 1).Reset {
		s.held, s.heldAt = nil, nil
	}
	i, _ := slices.BinarySearch(s.heldAt, n+1)
	return i
}

// entries returns the lines of the source shown that are not cleared.
func (p *Page) entries() []model.LogEntry { return p.entriesOf(p.source) }

func (p *Page) entriesOf(source int) []model.LogEntry {
	s := &p.clears[source]
	s.mu.Lock()
	defer s.mu.Unlock()
	var held, ring []model.LogEntry
	if s.wait != nil {
		// The 清空 before may have emptied the log only after this one was
		// asked for: it then holds lines that are newer than this one.
		from := p.heldAfter(source, s.wait.at)
		held, ring = s.held[from:], p.since(source, s.wait.at, 0).Entries
	} else {
		from := p.heldAfter(source, 0)
		held, ring = s.held[from:], p.serviceLog(source)
	}
	if len(held) == 0 {
		return ring
	}
	out := slices.Concat(held, ring)
	return out[max(0, len(out)-logCap):]
}

// Clear empties the core's log, with 撤销, for the global search; the page
// need not show.
func (p *Page) Clear() { p.clearSource(0) }

// clear empties the log shown, with 撤销.
func (p *Page) clear() { p.clearSource(p.source) }

func (p *Page) clearSource(source int) {
	e := p.e
	e.FlushUndo()
	if source == p.source {
		// Paused, the copy is taken anew and nothing is unread, also when the
		// log is empty by now: cleared elsewhere, the copy still has its lines.
		p.frozen = nil
		p.pausedUnread = 0
		p.pausedTicks.Store(0)
	}
	if len(p.entriesOf(source)) == 0 {
		return
	}
	s := &p.clears[source]
	w := &wipe{at: p.since(source, 0, 0).Cursor}
	s.mu.Lock()
	s.wait = w
	s.mu.Unlock()
	p.cleared++
	e.Undoable(env.Undo{
		Key:    fmt.Sprintf("logs:%d:%d", source, p.cleared),
		Title:  i18n.T("日志已清空"),
		Commit: func() error { p.empty(source, w); return nil },
		Revert: func() {
			s.mu.Lock()
			if s.wait == w {
				s.wait = nil
			}
			s.mu.Unlock()
			if p.source == source {
				p.frozen = nil // paused, the old lines are read again
			}
		},
	})
}

// empty empties a log for good, keeping the lines that came after w.
func (p *Page) empty(source int, w *wipe) {
	s := &p.clears[source]
	s.mu.Lock()
	defer s.mu.Unlock()
	// Not the read entries makes: a window keeps the result of a read until
	// the service reports a change (remote.Options.Cache), which it does a
	// moment late, and the lines of that moment would be lost. logCap is all
	// the service holds.
	rest := p.since(source, w.at, logCap)
	// Another 清空, carried out since w was asked for, holds the lines of the
	// time between.
	from := p.heldAfter(source, w.at)
	held, at := slices.Concat(s.held[from:], rest.Entries), slices.Clone(s.heldAt[from:])
	for i := range rest.Entries {
		at = append(at, rest.Cursor-uint64(len(rest.Entries)-1-i))
	}
	over := max(0, len(held)-logCap)
	if source == 1 {
		p.e.API.ClearAppLogs()
	} else {
		p.e.API.ClearLogs()
	}
	// From before the emptying, this read starts over: what it gives came
	// in since, and the number before it is where the log was emptied.
	now := p.since(source, rest.Cursor, 0)
	s.held, s.heldAt, s.mark = held[over:], at[over:], now.Cursor-uint64(len(now.Entries))
	if s.wait == w { // not a newer 清空, which waits on
		s.wait = nil
	}
}
