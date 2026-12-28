package app

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"lanflow/internal/applog"
	"lanflow/internal/i18n"
)

// The messages (消息, specs/notifications/spec.md §6): what Raise and Settle
// (notices.go) tell, kept for who was not looking. 待处理 stays until it is
// resolved, 最近 for a week. They are written to messages.json, by the service
// process or, on a phone, the app.

// TopicMessages: Messages() changed.
const TopicMessages Topic = "messages"

const (
	messagesFile   = "messages.json"
	recentFor      = 7 * 24 * time.Hour // how long 最近 keeps one
	maxRecent      = 100                // and how many
	maxMessageText = 4 << 10            // bytes of one text of a message
)

// Message is a notice that was kept, without what must not be written down
// (messageText).
type Message struct {
	Notice
	ID   uint64 // the same for as long as it is there, however often it happens again
	Seq  uint64 // of when it happened last: later ones have a larger one
	Read bool
}

// Messages is what the user can look up, the newest first.
type Messages struct {
	Pending []Message // 待处理: with its Actions
	Recent  []Message // 最近: what happened, without buttons
	// Through is the Seq of the newest one, for ReadMessages and
	// ClearMessages: they leave alone what came after it.
	Through uint64
}

// UnreadRecent reports whether 最近 has one the user has not seen: the dot at
// the bell when nothing is pending.
func (m Messages) UnreadRecent() bool {
	return slices.ContainsFunc(m.Recent, func(m Message) bool { return !m.Read })
}

// keptMessage is a Message as the store has it.
type keptMessage struct {
	Message
	// Over: a recent one whose end came. It stays, as something that happened.
	Over bool `json:",omitempty"`
	// Ignored: 忽略. It is not shown until it says something else, or begins
	// anew after its end.
	Ignored bool `json:",omitempty"`
	// Hidden: cleared, too old, or a pending one says it. Such a message is
	// there only because it is remembered.
	Hidden bool `json:",omitempty"`
	// Kept: the window told it (Keep).
	Kept bool `json:",omitempty"`
	// Times is when a message without an end happened, for ×N: it is one row,
	// however long ago the last time was. Count and Since are those of the
	// service, which counts within noticeMerge alone.
	Times []happened `json:",omitempty"`
}

// happened counts what happened within noticeMerge from At, or, in the last
// noticeMerge, one time each: Clear is told of times that long ago at most.
type happened struct {
	At    time.Time
	Count int
	// Seq is the message's as of the last of them. Without one, as in a file
	// of an earlier version, they are older than all that have one.
	Seq uint64 `json:",omitempty"`
}

func (m *keptMessage) shown() bool { return !m.Ignored && !m.Hidden }

// stands reports whether the end of m is still to come.
func (m *keptMessage) stands() bool { return !m.Over && m.Until() != UntilNever }

// remembered reports whether m stays when it is no longer shown: the next run
// has to know since when it stands, and Keep which version was cleared.
func (m *keptMessage) remembered() bool {
	return m.stands() || m.Kept && m.Until() != UntilNever
}

// forget drops the times that are too long ago to count at now.
func (m *keptMessage) forget(now time.Time) {
	for len(m.Times) > 1 && now.Sub(m.Times[0].At) >= recentFor {
		m.Times = m.Times[1:]
	}
}

// happens adds a time at at, and counts those before the last noticeMerge
// together.
func (m *keptMessage) happens(at time.Time) {
	times := append(m.Times, happened{at, 1, m.Seq})
	m.Times = nil
	for _, t := range times {
		if last := len(m.Times) - 1; last >= 0 && t.At.Sub(m.Times[last].At) < noticeMerge && at.Sub(t.At) >= noticeMerge {
			m.Times[last].Count += t.Count
			m.Times[last].Seq = t.Seq
		} else {
			m.Times = append(m.Times, t)
		}
	}
}

// before takes the times up to through away from m, which happened again since,
// and returns them.
func (m *keptMessage) before(through uint64) []happened {
	n := 0
	for n < len(m.Times)-1 && m.Times[n].Seq <= through {
		n++
	}
	gone := m.Times[:n:n]
	m.Times = m.Times[n:]
	return gone
}

// message is m as it is shown.
func (m *keptMessage) message() Message {
	out := m.Message
	if len(m.Times) > 0 {
		out.Since, out.Count = m.Times[0].At, 0
		for _, t := range m.Times {
			out.Count += t.Count
		}
	}
	return out
}

// saysSame reports whether n is no news to who read m: it is the same case.
// Without one, as in a file of an earlier version, the texts say so; the
// original text behind them may differ.
func (n Notice) saysSame(m Notice) bool {
	if messageText(n.Title) != messageText(m.Title) {
		return false
	}
	if n.Case != "" && m.Case != "" {
		return n.Case == m.Case
	}
	return messageText(n.Detail) == messageText(m.Detail)
}

// ForCase makes n about the case parts name (Notice.Case): another one is told
// although it reads the same, and the same one is not told again although the
// Detail differs. Only a hash of them is kept.
func (n Notice) ForCase(parts ...string) Notice {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	n.Case = hex.EncodeToString(sum[:8])
	return n
}

// byUser marks the operation that holds opMu as one the user asks for, until
// the returned func is called: raiseTried.
func (s *Service) byUser() func() {
	s.asked.Store(true)
	return func() { s.asked.Store(false) }
}

// raiseTried raises n, a failure that the operation it is part of does not
// return. The user who just asked for that operation has no other answer: it
// is told however often it was before, and though it was ignored.
func (s *Service) raiseTried(n Notice) {
	n.anew = s.asked.Load()
	s.Raise(n)
}

// MessageStore keeps the messages and writes them to a file. The zero value
// keeps them in memory alone.
type MessageStore struct {
	path string
	// damaged is why the file could not be read, for the log.
	damaged error
	// failed is told of a file that could not be written. Set before use.
	failed func(error)

	mu      sync.Mutex
	list    []keptMessage // by Seq
	seq     uint64
	cleared []keptMessage // by the last Clear, for Restore

	dirty   bool          // the file does not have the list yet
	writing chan struct{} // closed when the file is written; nil while nobody writes
	err     error         // of the last write
}

// OpenMessages reads the messages in dir. A file that cannot be read is as
// good as none: they start empty.
func OpenMessages(dir string) *MessageStore {
	st := &MessageStore{path: filepath.Join(dir, messagesFile)}
	data, err := os.ReadFile(st.path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			st.damaged = err
		}
		return st
	}
	var file struct{ Messages []keptMessage }
	if err := json.Unmarshal(data, &file); err != nil {
		st.damaged = err
		return st
	}
	for _, m := range file.Messages {
		switch {
		case m.Title == "", m.Record != RecordPending && m.Record != RecordRecent:
			continue
		case m.Record == RecordPending && (eventByID[m.Event] == nil || m.Event == EvAgentAsks):
			// Nothing would ever resolve it: a row this version does not
			// have, or a request that ended with the process it was made to.
			continue
		}
		st.list = append(st.list, m)
		st.seq = max(st.seq, m.Seq, m.ID)
	}
	sortMessages(st.list)
	return st
}

// KeepMessages makes the service keep its messages in DataDir and stand by
// those of the previous run that were not resolved (Notices).
func (o Options) KeepMessages() Options {
	o.Messages = OpenMessages(o.DataDir)
	o.Notices = o.Messages.Standing()
	return o
}

// Standing are the notices that were not resolved (Options.Notices), those the
// user no longer sees included: ignoring a failure does not end it.
func (st *MessageStore) Standing() []Notice {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []Notice
	for i := range st.list {
		if st.list[i].stands() {
			out = append(out, st.list[i].Notice)
		}
	}
	return out
}

// Messages is what there is to show at now.
func (st *MessageStore) Messages(now time.Time) Messages {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.prune(now)
	var out Messages
	for _, m := range slices.Backward(st.list) {
		if !m.shown() {
			continue
		}
		out.Through = max(out.Through, m.Seq)
		if m.Record == RecordPending {
			out.Pending = append(out.Pending, m.message())
		} else {
			out.Recent = append(out.Recent, m.message())
		}
	}
	return out
}

// Add takes a notice as it was raised or withdrawn: At is when. It reports
// whether Messages changed (TopicMessages), and whether the user ignored n
// already, which says the same as then.
func (st *MessageStore) Add(n Notice) (changed, ignored bool) {
	if !n.Resolved && n.Record != RecordPending && n.Record != RecordRecent {
		return false, false
	}
	n = forMessages(n)
	st.mu.Lock()
	defer st.mu.Unlock()
	if n.Resolved {
		return st.resolve(n), false
	}
	return st.put(n)
}

// resolve takes away the pending message n withdraws. One of 最近 happened and
// stays.
func (st *MessageStore) resolve(n Notice) (changed bool) {
	save := false
	st.list = slices.DeleteFunc(st.list, func(m keptMessage) bool {
		gone := m.stands() && m.Same(n) && (m.Record == RecordPending || m.Hidden)
		save = save || gone
		changed = changed || gone && m.shown()
		return gone
	})
	for i := range st.list {
		if m := &st.list[i]; m.stands() && m.Same(n) {
			m.Over, save = true, true
		}
	}
	if save {
		st.save()
	}
	return changed
}

// put adds n in the place of the one like it; the results are those of Add.
func (st *MessageStore) put(n Notice) (changed, ignored bool) {
	st.seq++
	add := keptMessage{Message: Message{Notice: n, ID: st.seq, Seq: st.seq}}
	st.list = slices.DeleteFunc(st.list, func(m keptMessage) bool {
		if !n.Same(m.Notice) {
			return false
		}
		add.ID = m.ID
		changed = changed || m.shown()
		if m.stands() && n.Since.Equal(m.Since) && n.saysSame(m.Notice) && !n.anew { // it goes on: no news
			add.Read, add.Ignored = m.Read, m.Ignored
		}
		add.Times = m.Times
		return true
	})
	if n.Until() == UntilNever {
		add.happens(n.At)
	}
	// What failed for a day turns from a recent message into a pending one,
	// and each further failure is not another message beside that.
	for i := range st.list {
		m := &st.list[i]
		if !m.stands() || m.Until() != n.Until() || m.Key != n.Key || m.Subject != n.Subject || m.Title != n.Title {
			continue
		}
		switch {
		case n.Record == RecordPending && m.Record == RecordRecent:
			changed = changed || m.shown()
			m.Hidden = true
		case n.Record == RecordRecent && m.Record == RecordPending:
			add.Hidden = true
			ignored = m.Ignored && n.saysSame(m.Notice)
		}
	}
	st.list = append(st.list, add)
	st.prune(n.At)
	st.save()
	return changed || add.shown(), ignored || add.Ignored
}

// Keep adds n to 最近, for what the window tells by itself: the service knows
// nothing that would end it. What has an end, as a new version until it is
// installed, may be told at every start: the user who has seen or cleared it
// has done so for good. It reports whether Messages changed.
func (st *MessageStore) Keep(n Notice, now time.Time) (changed bool) {
	if n.Title == "" {
		return false
	}
	n.Record, n.Resolved = RecordRecent, false
	n.At, n.Since, n.Count = now, now, 1
	n = forMessages(n)
	st.mu.Lock()
	defer st.mu.Unlock()
	seen, hidden := false, false
	if n.Until() != UntilNever {
		for _, m := range st.list {
			if m.Title == n.Title && n.Same(m.Notice) {
				seen, hidden = m.Read, m.Read && m.Hidden
			}
		}
	}
	changed, _ = st.put(n)
	last := &st.list[len(st.list)-1]
	last.Kept, last.Over, last.Hidden, last.Read = true, true, hidden, seen
	return changed && !hidden
}

// Read marks the messages up to through as seen. Like the others that do what
// the user asks for, it reports whether Messages changed, also when that could
// not be written.
func (st *MessageStore) Read(through uint64) (changed bool, err error) {
	return st.change(func() (changed bool) {
		for i := range st.list {
			if m := &st.list[i]; m.shown() && !m.Read && m.Seq <= through {
				m.Read, changed = true, true
			}
		}
		return changed
	})
}

// Ignore stops showing a pending message, until it says something else or
// begins anew after its end.
func (st *MessageStore) Ignore(id uint64) (changed bool, err error) {
	return st.change(func() bool {
		i := slices.IndexFunc(st.list, func(m keptMessage) bool { return m.ID == id })
		if i < 0 || st.list[i].Record != RecordPending || !st.list[i].shown() {
			return false
		}
		if !st.list[i].stands() {
			st.list = slices.Delete(st.list, i, i+1)
		} else {
			st.list[i].Ignored, st.list[i].Read = true, true
		}
		return true
	})
}

// Clear empties 最近 up to through: what happened again since stays, and counts
// from there on. Restore takes the last one back.
func (st *MessageStore) Clear(through uint64) (changed bool, err error) {
	return st.change(func() bool {
		st.cleared = nil
		st.hide(func(m *keptMessage) bool {
			if m.Record != RecordRecent || !m.shown() {
				return false
			}
			if m.Seq > through {
				if gone := m.before(through); len(gone) > 0 {
					old, last := *m, gone[len(gone)-1]
					old.Times, old.At, old.Seq = gone, last.At, last.Seq
					st.cleared = append(st.cleared, old)
				}
				return false
			}
			st.cleared = append(st.cleared, *m)
			m.Read = true
			return true
		})
		return len(st.cleared) > 0
	})
}

// Restore brings back what the last Clear took, except what happened again
// since, which counts up. It can be done once, and not after a restart.
func (st *MessageStore) Restore(now time.Time) (changed bool, err error) {
	return st.change(func() (changed bool) {
		back := st.cleared
		st.cleared = nil
		for _, m := range back {
			switch i := slices.IndexFunc(st.list, func(k keptMessage) bool { return k.Same(m.Notice) }); {
			case i < 0:
				m.Over = m.Until() != UntilNever // its end came meanwhile
				st.list, changed = append(st.list, m), true
			case st.list[i].Seq == m.Seq:
				st.list[i].Hidden, st.list[i].Read, changed = false, m.Read, true
			case len(m.Times) > 0:
				st.list[i].Times, changed = append(slices.Clone(m.Times), st.list[i].Times...), true
			}
		}
		sortMessages(st.list)
		st.prune(now)
		return changed
	})
}

// prune hides what 最近 no longer keeps. Pending messages do not expire.
func (st *MessageStore) prune(now time.Time) {
	n := 0
	for i := range st.list {
		m := &st.list[i]
		m.forget(now)
		if m.Record == RecordRecent && m.shown() {
			n++
		}
	}
	st.hide(func(m *keptMessage) bool {
		if m.Record != RecordRecent || !m.shown() {
			return false
		}
		if n <= maxRecent && now.Sub(m.At) < recentFor {
			return false
		}
		n--
		return true
	})
}

// hide takes away the messages which says, the oldest first. Those that are
// remembered are only hidden.
func (st *MessageStore) hide(which func(*keptMessage) bool) {
	keep := st.list[:0]
	for _, m := range st.list {
		if which(&m) {
			if !m.remembered() {
				continue
			}
			m.Hidden = true
		}
		keep = append(keep, m)
	}
	clear(st.list[len(keep):])
	st.list = keep
}

func sortMessages(l []keptMessage) {
	slices.SortStableFunc(l, func(a, b keptMessage) int { return cmp.Compare(a.Seq, b.Seq) })
}

// change does what the user asked for and waits until it is in the file.
func (st *MessageStore) change(fn func() (changed bool)) (changed bool, err error) {
	st.mu.Lock()
	if !fn() {
		st.mu.Unlock()
		return false, nil
	}
	st.save()
	st.mu.Unlock()
	return true, st.Flush()
}

// save has the list written, with st.mu held. It does not wait for the disk:
// a notice may be raised while the connection is being restored.
func (st *MessageStore) save() {
	if st.path == "" {
		return
	}
	st.dirty = true
	if st.writing == nil {
		st.writing = make(chan struct{})
		go st.write()
	}
}

// write writes the list until the file has it. What changes meanwhile goes
// into the next round.
func (st *MessageStore) write() {
	for {
		st.mu.Lock()
		if !st.dirty {
			close(st.writing)
			st.writing = nil
			st.mu.Unlock()
			return
		}
		st.dirty = false
		data, err := json.Marshal(struct{ Messages []keptMessage }{st.list})
		st.mu.Unlock()
		if err == nil {
			err = writeFileAtomic(st.path, data, 0o600)
		}
		st.mu.Lock()
		st.err = err
		st.mu.Unlock()
		if err != nil && st.failed != nil {
			st.failed(err)
		}
	}
}

// Flush waits until the file has every change, and says what went wrong. What
// could not be written before is tried again.
func (st *MessageStore) Flush() error {
	st.mu.Lock()
	if st.writing == nil && st.err != nil {
		st.save()
	}
	writing := st.writing
	st.mu.Unlock()
	if writing != nil {
		<-writing
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.err != nil {
		return fmt.Errorf(i18n.T("没能保存消息：%v"), st.err)
	}
	return nil
}

// ---- what may be written down ----

var (
	caseRe   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	schemeRe = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://`)
	// logEntryRe is a line of the core's log: its level and message. A message
	// that was cut off goes to the end of the line.
	logEntryRe = regexp.MustCompile(`(?:\btime=(?:"[^"]*"|\S+)\s+)?\blevel=(\w*)(?:\s+msg=("(?:[^"\\]|\\.)*(?:"|$)|\S+))?(?:\s+\w+=(?:"(?:[^"\\]|\\.)*"|\S+))*`)
	// testFailedRe is what `mihomo -t` ends with, after an error in its log.
	testFailedRe = regexp.MustCompile(`\n?configuration (?:file [^\n]*? )?test failed`)
)

// forMessages is n as it may be kept.
func forMessages(n Notice) Notice {
	n.Title, n.Detail, n.Raw = messageText(n.Title), messageText(n.Detail), messageText(n.Raw)
	// The service's own subjects are IDs and names, and tell messages apart:
	// they stay as they are. The window may name anything.
	if about := messageText(n.Subject); about != n.Subject || eventByID[n.Event] == nil {
		n.Subject, n.Key = about, messageText(n.Key)
	}
	if n.Case != "" && !caseRe.MatchString(n.Case) { // not from ForCase
		n = n.ForCase(n.Case)
	}
	return n
}

// messageText is s without the core's log, credentials and links: of a link
// only the host is left, which says where something failed.
func messageText(s string) string {
	s = applog.Redact(withoutLogLines(s))
	if strings.Contains(s, "://") {
		s = schemeRe.ReplaceAllString(s, "")
	}
	if len(s) > maxMessageText {
		cut := maxMessageText
		for !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return s
}

// withoutLogLines is s without lines of the core's log. The last error in them
// is the reason, and stays without the rest of its line, only when the text
// says so: it is what `mihomo -t` said of a configuration, stands in a sentence
// of Lanflow's own, or there is nothing else.
func withoutLogLines(s string) string {
	s, _, _ = cutRecentLog(s)
	if !strings.Contains(s, "level=") {
		return s
	}
	refused := testFailedRe.MatchString(s)
	lines := strings.Split(testFailedRe.ReplaceAllString(s, ""), "\n")
	reason, at := "", -1 // the line the reason goes into
	quoted := false      // at is a line that begins with a sentence of ours
	for i, line := range lines {
		m := logEntryRe.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		if level := line[m[2]:m[3]]; (level == "error" || level == "fatal") && m[4] >= 0 {
			reason = logText(line[m[4]:m[5]])
			if !quoted {
				at = i
			}
		}
		if !quoted && strings.TrimSpace(line[:m[0]]) != "" {
			quoted, at = true, i
		}
	}
	var keep []string
	for i, line := range lines {
		if m := logEntryRe.FindStringIndex(line); m != nil {
			said := ""
			if i == at && (refused || quoted) {
				said = reason
			}
			if line = line[:m[0]] + said + line[m[1]:]; strings.TrimSpace(line) == "" {
				continue
			}
		}
		keep = append(keep, line)
	}
	if text := strings.Join(keep, "\n"); strings.TrimSpace(text) != "" {
		return text
	}
	if reason == "" {
		return strings.TrimSpace(testFailedRe.FindString(s))
	}
	return reason
}

// logText is the message of a log entry without its quotes.
func logText(msg string) string {
	if u, err := strconv.Unquote(msg); err == nil {
		return u
	}
	return strings.Trim(msg, `"`)
}

// ---- API ----

// openMessages starts the messages of the options, in memory alone without
// any.
func (s *Service) openMessages() {
	s.msgs = s.opt.Messages
	if s.msgs == nil {
		s.msgs = &MessageStore{}
	}
	s.msgs.failed = func(err error) { s.alog.Warnf("messages: save: %v", err) }
	if s.msgs.damaged != nil {
		s.alog.Warnf("messages: %s cannot be read, starting empty: %v", messagesFile, s.msgs.damaged)
	}
}

// Messages implements API.Messages.
func (s *Service) Messages() Messages { return s.msgs.Messages(s.d.now()) }

// ReadMessages implements API.ReadMessages.
func (s *Service) ReadMessages(through uint64) error { return s.toldMessages(s.msgs.Read(through)) }

// IgnoreMessage implements API.IgnoreMessage.
func (s *Service) IgnoreMessage(id uint64) error { return s.toldMessages(s.msgs.Ignore(id)) }

// ClearMessages implements API.ClearMessages.
func (s *Service) ClearMessages(through uint64) error { return s.toldMessages(s.msgs.Clear(through)) }

// RestoreMessages implements API.RestoreMessages.
func (s *Service) RestoreMessages() error { return s.toldMessages(s.msgs.Restore(s.d.now())) }

// KeepMessage implements API.KeepMessage.
func (s *Service) KeepMessage(n Notice) error {
	return s.toldMessages(s.msgs.Keep(n, s.d.now()), s.msgs.Flush())
}

// toldMessages tells the listeners of a change, also of one that is not in the
// file: it holds until the next start. Nothing is told without one: a listener
// may be who calls ReadMessages, on every change.
func (s *Service) toldMessages(changed bool, err error) error {
	if changed {
		s.em.emit(TopicMessages)
	}
	return err
}
