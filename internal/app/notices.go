package app

import (
	"slices"
	"sync"
	"time"
)

// What becomes of the notices (events.go): Raise queues one for TakeNotices
// and remembers that it stands, Settle withdraws those that ended. Both are
// for whoever sees the event; the table says the rest.

// noticeState has its own lock, so notices can be raised under any other.
type noticeState struct {
	mu    sync.Mutex
	queue []Notice // waiting for TakeNotices
	// live are the notices that stand: those with an end until Settle, those
	// without for as long as another one like it adds to the count.
	live map[noticeID]Notice
}

// noticeID tells kept notices apart (Notice.Same).
type noticeID struct {
	key     string
	event   EventID
	subject string
}

func (n Notice) id() noticeID { return noticeID{n.Key, n.Event, n.Subject} }

// Same reports whether n and m are one notice: the later one updates the
// earlier, or withdraws it (Resolved). A notice nothing ends is the same only
// with the same title: aTrust that came and aTrust that went are two.
func (n Notice) Same(m Notice) bool {
	return n.id() == m.id() && (n.Until() != UntilNever || n.Title == m.Title)
}

// Replaces reports whether n, raised after m, takes its place where notices
// are kept until they are read: it is the same one again. A withdrawal m stays
// before a notice that began anew after it, for whoever still shows the one
// withdrawn.
func (n Notice) Replaces(m Notice) bool {
	return n.Same(m) && (n.Resolved || !m.Resolved)
}

// maxNotices bounds the notices waiting for TakeNotices: with no window
// process to take them (the service runs on) a failure that repeats would
// otherwise queue without end.
const maxNotices = 100

// noticeMerge is within which time notices without an end count as one.
const noticeMerge = time.Hour

// Raise tells the user n, made with NewNotice. The same event again counts
// up instead of standing twice. It emits TopicNotice, whose listeners take
// other locks: not with one of the service's locks held that they need
// (s.mu, s.cs.mu).
func (s *Service) Raise(n Notice) { s.raise(n, nil) }

// raise is Raise; reported, unless nil, says whether what n tells is in
// errors.jsonl already, for a notice whose text does not say (logNotice).
func (s *Service) raise(n Notice, reported *bool) {
	now := s.d.now()
	st := &s.notes
	st.mu.Lock()
	n.At, n.Since, n.Count, n.Resolved = now, now, 1, false
	repeat, told := false, false
	if prev, ok := st.live[n.id()]; ok && n.Level != NoticeProgress &&
		(n.Until() != UntilNever || prev.Title == n.Title && now.Sub(prev.At) < noticeMerge) {
		n.Since, n.Count = prev.Since, prev.Count+1
		repeat = prev.Raw == n.Raw
		told = n.Until() != UntilNever && prev.Since.Before(s.started) && n.saysSame(prev)
	}
	if st.live == nil {
		st.live = map[noticeID]Notice{}
	}
	for id, m := range st.live {
		if m.Until() == UntilNever && now.Sub(m.At) >= noticeMerge {
			delete(st.live, id)
		}
	}
	st.live[n.id()] = n
	// What the user was told by the previous run, and still stands, or ignored
	// is only counted while it says the same: whoever raises it need not
	// remember that. What a start raises before resumeNotices (the leftover
	// proxy, the system DNS that cannot be restored, a crash) is told anew.
	changed, ignored := s.msgs.Add(n) // under st.mu: in the order of the queue
	told = (told || ignored) && !n.mustShow()
	if !told {
		st.queue = queueNotice(st.queue, n)
	}
	st.mu.Unlock()
	if reported != nil {
		repeat = *reported
	}
	s.logNotice(n, repeat)
	s.emitNotices(!told, changed)
}

// mustShow reports whether n shows however often it was told: a question that
// waits for the user, or the answer to what the user just did.
func (n Notice) mustShow() bool { return n.Level == NoticeDecide || n.Form == FormDialog || n.anew }

// emitNotices tells who listens that TakeNotices, and that Messages, changed.
func (s *Service) emitNotices(queue, messages bool) {
	if queue {
		s.em.emit(TopicNotice)
	}
	if messages {
		s.em.emit(TopicMessages)
	}
}

// Settle withdraws the notices that stand until one of us: it came about. It
// is cheap when there are none, so what brings an Until about calls it every
// time. Locks as for Raise.
func (s *Service) Settle(us ...Until) {
	s.emitNotices(s.settle(func(n Notice) bool { return slices.Contains(us, n.Until()) }, false))
}

// SettleAbout is Settle for the notices about subject alone.
func (s *Service) SettleAbout(u Until, subject string) {
	s.emitNotices(s.settle(func(n Notice) bool { return n.Until() == u && n.Subject == subject }, false))
}

// Withdraw takes back n, which nothing ends by itself (UntilNever), wherever it
// still shows. What the messages keep of it happened, and stays. Locks as for
// Raise.
func (s *Service) Withdraw(n Notice) {
	st := &s.notes
	st.mu.Lock()
	if m, ok := st.live[n.id()]; ok && m.Same(n) {
		delete(st.live, n.id())
	}
	st.queue = queueNotice(st.queue, withdrawal(n, s.d.now()))
	st.mu.Unlock()
	s.emitNotices(true, false)
}

// withdrawal says at now that n is over.
func withdrawal(n Notice, now time.Time) Notice {
	r := NewNotice(n.Event, n.Title, "").About(n.Subject) // the title tells it from others like it (Same)
	r.Resolved, r.Since, r.At = true, now, now
	return r
}

// settle withdraws the notices that are over. With replaced the system shows
// something else in their place by now, which is to stay (Notice.System). What
// it returns is for emitNotices.
func (s *Service) settle(over func(Notice) bool, replaced bool) (queue, messages bool) {
	now := s.d.now()
	st := &s.notes
	st.mu.Lock()
	var done []Notice
	for id, n := range st.live {
		if n.Until() == UntilNever || !over(n) {
			continue
		}
		delete(st.live, id)
		r := NewNotice(n.Event, "", "").About(n.Subject)
		r.Resolved, r.Since, r.At, r.Count = true, n.Since, now, n.Count
		r.System = r.System && !replaced
		done = append(done, r)
		st.queue = queueNotice(st.queue, r)
		if changed, _ := s.msgs.Add(r); changed {
			messages = true
		}
	}
	st.mu.Unlock()
	for _, n := range done {
		s.alog.Infof("notice [%s] settled", n.Event)
	}
	return len(done) > 0, messages
}

// standing is the notice of ev that holds now, whatever it is about.
func (s *Service) standing(ev EventID) (n Notice, ok bool) {
	st := &s.notes
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, m := range st.live {
		if m.Event == ev && m.Until() != UntilNever {
			return m, true
		}
	}
	return Notice{}, false
}

// resumeNotices makes notices of the previous run stand again: the ones kept
// and not resolved. They are not told again, but are withdrawn when they end,
// and what counts from the first failure (24 hours without an update) goes
// on counting. To be called before run (Options.Notices): what ends one of
// them there, as the core that is taken over, has to find it.
func (s *Service) resumeNotices(ns []Notice) {
	st := &s.notes
	st.mu.Lock()
	if st.live == nil {
		st.live = map[noticeID]Notice{}
	}
	var calm time.Time
	for _, n := range ns {
		if n.Resolved || n.Until() == UntilNever {
			continue
		}
		if _, ok := st.live[n.id()]; ok {
			continue // this run saw it itself
		}
		st.live[n.id()] = n
		if n.Event == EvConnUnstable {
			calm = n.At
		}
	}
	st.mu.Unlock()
	if !calm.IsZero() {
		s.expectCalm(calm)
	}
	s.settleResumed()
}

// TakeNotices implements API.TakeNotices.
func (s *Service) TakeNotices() []Notice {
	st := &s.notes
	st.mu.Lock()
	defer st.mu.Unlock()
	n := st.queue
	st.queue = nil
	return n
}

// queueNotice adds n to the waiting notices. One that waits already is
// replaced by a later one like it. A withdrawal takes away the one it
// withdraws, unless the messages keep that as something that happened, and
// stays itself: an earlier one may have been taken; for the same reason it
// stays before one raised anew. Beyond maxNotices the oldest
// goes, but never a question the user still has to answer, nor a withdrawal.
func queueNotice(q []Notice, n Notice) []Notice {
	q = slices.DeleteFunc(q, func(m Notice) bool {
		if n.Resolved {
			return m.Same(n) && (m.Resolved || m.Record != RecordRecent)
		}
		return n.Replaces(m)
	})
	q = append(q, n)
	for i := 0; len(q) > maxNotices && i < len(q)-1; {
		if q[i].Level == NoticeDecide || q[i].Resolved {
			i++
			continue
		}
		q = slices.Delete(q, i, i+1)
	}
	return q
}

// StandingNotices are those of ns that hold, in order: without the
// withdrawals and what they withdraw. For an interface that shows what
// TakeNotices returned.
func StandingNotices(ns []Notice) []Notice {
	var out []Notice
	for _, n := range ns {
		if n.Resolved {
			out = slices.DeleteFunc(out, n.Same)
			continue
		}
		out = append(out, n)
	}
	return out
}
