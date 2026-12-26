package env

import (
	"time"
	"unicode/utf8"

	"lanflow/internal/app"
)

// Level is how much a transient notification asks of the user, the same on
// the desktop and on phones (specs/notifications §3). It decides how long
// the notification shows and how it looks; where it shows is the shell's
// business (shell_toast.go).
//
// What lasts (the core stopped, a subscription about to expire, a read-only
// setting) is no notification: the page shows it as a Banner for as long
// as it holds. What needs a decision is a dialog (Confirm).
type Level uint8

const (
	// Done answers what the user just did, when nothing on screen shows
	// it already: "已复制", "规则已保存". Brief, no explanation.
	Done Level = iota
	// News is something the service tells that the user did not ask for:
	// a setting was adjusted for them, a new version is there.
	News
	// Attention is a failure: an update failed, the core exited. It stays
	// longer and offers what to do next (查看日志, 重试). app.NoticeFailed,
	// not app.NoticeAttention, which is Todo (LevelOf).
	Attention
	// Deleted says what the user deleted and offers 撤销: Undoable shows it.
	Deleted
	// Todo is something that works no longer as it should until the user does
	// something: a login, a confirmation of a backup's server.
	Todo
	// Doing goes on until a note of the same Key ends it, or its Over.
	Doing
	// Ask is a question that is over by itself after a while: an agent's.
	// Left says how long it has.
	Ask
)

// LevelOf is the Level of a notice.
func LevelOf(l app.NoticeLevel) Level {
	switch l {
	case app.NoticeFailed:
		return Attention
	case app.NoticeAttention:
		return Todo
	case app.NoticeDecide:
		return Ask
	case app.NoticeProgress:
		return Doing
	case app.NoticeRecord:
		return Done
	}
	return News
}

// Timeout is how long a notification of the level shows, 0 for as long as
// what it tells goes on. The time stops while the pointer rests on the
// notifications or the keyboard focus is in them, and, but for Deleted, while
// the window is not in front; the user can close one at any time.
func (l Level) Timeout() time.Duration {
	switch l {
	case News:
		return 6 * time.Second
	case Attention, Todo:
		return 10 * time.Second
	case Deleted:
		return 8 * time.Second
	case Doing, Ask:
		return 0
	}
	return 2500 * time.Millisecond
}

// Note is a transient notification.
type Note struct {
	Level Level
	// Title says what happened, in one sentence.
	Title string
	// Detail says what holds now, or why, in a smaller text under it. A Done
	// with one is a card, not a line, and stays as long as a News.
	Detail string
	// Raw is the original text of a failure, behind 「查看详情」, which the
	// notification offers when it has it, or when its texts are cut.
	Raw string
	// Action labels a button that runs OnAction and closes the note.
	Action   string
	OnAction func()
	// Second is another button, before Action. Without room for it, as on a
	// phone held sideways, or for 「查看详情」 beside both, it is left out: what
	// it does has to be somewhere else as well.
	Second   string
	OnSecond func()
	// Count is how many times it happened, for ×3; 0 has the shell count the
	// notes of the same Key, Level and Title that come while one shows.
	Count int
	// Unasked says that it does not answer the user but comes by itself, as
	// what the service tells. On a phone it waits while a dialog is open,
	// and a News is left out while text is being typed.
	Unasked bool
	// Left tells how much is left of all the time an Ask has. It is drawn
	// around the icon.
	Left func() (left, all time.Duration)
	// Runs, when set, is whether that time does, and Says, while it is not
	// empty, takes the Detail's place: why it does not.
	Runs func() bool
	Says func() string
	// OnClose runs on the UI thread once the note is gone, by its action, its
	// time, or the user; not when a note of the same Key takes its place.
	OnClose func()
	// Over, when set, tells that there is nothing left for the note to
	// offer, which closes it.
	Over func() bool
	// Key merges notes: a note whose key is showing takes its place, where it
	// is, and counts how many times it came. Empty means Level and Title
	// together, so the same message never stacks up.
	Key string
}

// MergeKey is the key that merges n with the notes like it.
func (n Note) MergeKey() string {
	if n.Key != "" {
		return n.Key
	}
	return string(rune('0'+n.Level)) + ":" + n.Title
}

// What is longer to read than this shows longer, a second for every ten more
// characters, up to noteLongest.
const (
	noteRead    = 40
	noteLongest = 15 * time.Second
)

// Timeout is how long n shows: its level's time, and more for a long Detail.
func (n Note) Timeout() time.Duration {
	d := n.Level.Timeout()
	if n.Level == Done && n.Detail != "" {
		d = News.Timeout()
	}
	if more := utf8.RuneCountInString(n.Detail) - noteRead; d > 0 && more > 0 {
		d = max(d, min(noteLongest, d+time.Duration((more+9)/10)*time.Second))
	}
	return d
}

// Note shows n through Notify, or, in an Env without one (tests that build
// a page alone), through Toast.
func (e *Env) Note(n Note) {
	switch {
	case e.Notify != nil:
		e.Notify(n)
	case e.Toast != nil:
		e.Toast(n.Title, n.Level == Attention)
	}
}
