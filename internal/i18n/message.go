package i18n

import (
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Some texts are written by another process: the privileged helper (which
// runs as root, does not know the user's language and is replaced only when
// its own code changes) and the capture agent (whose records outlive a
// change of language). Both keep writing the Chinese source text, already
// formatted; Message finds the key a text was formatted from and says it in
// the language shown.

// registerWire adds the entries of texts that arrive formatted
// (<code>_wire_*.go) to lang. They are ordinary entries of the catalog too.
func registerWire(lang string, fn func() map[string]string) {
	register(lang, fn)
	c := catalogOf(lang)
	c.wireLoaders = append(c.wireLoaders, fn)
}

func registerWireEN(fn func() map[string]string) { registerWire(EN, fn) }

// template is a wire key taken apart: re matches a text formatted from it,
// one group per verb; format is the translation.
type template struct {
	re     *regexp.Regexp
	format string
	lit    int // length of the fixed text: the most specific template wins
}

// verbRe matches the verbs the catalog uses, with an explicit index.
var verbRe = regexp.MustCompile(`%(?:\[(\d+)\])?[-+# 0]*[\d.]*[a-zA-Z]|%%`)

// wireTable returns the entries of the wire keys, with the fallback's for
// those the language lacks.
func (c *catalog) wireTable() map[string]string {
	out := map[string]string{}
	if c.fallback != nil {
		out = c.fallback.wireTable()
	}
	for _, fn := range c.wireLoaders {
		maps.Copy(out, fn())
	}
	return out
}

// templates returns the wire keys with verbs, the most specific first.
func (c *catalog) templates() []template {
	c.wireOnce.Do(func() {
		var out []template
		for k, v := range c.wireTable() {
			if !verbRe.MatchString(k) {
				continue
			}
			re, lit := pattern(k, `(?s:(.*?))`)
			out = append(out, template{re: regexp.MustCompile(`^` + re + `$`), format: v, lit: lit})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].lit != out[j].lit {
				return out[i].lit > out[j].lit
			}
			return out[i].format < out[j].format
		})
		c.wireTemplates = out
	})
	return c.wireTemplates
}

// pattern turns a format into a regular expression with arg for each verb,
// and counts the bytes of its fixed text.
func pattern(format, arg string) (re string, lit int) {
	var b strings.Builder
	at := 0
	fixed := func(s string) {
		b.WriteString(regexp.QuoteMeta(s))
		lit += len(s)
	}
	for _, m := range verbRe.FindAllStringIndex(format, -1) {
		fixed(format[at:m[0]])
		if format[m[0]:m[1]] == "%%" {
			fixed("%")
		} else {
			b.WriteString(arg)
		}
		at = m[1]
	}
	fixed(format[at:])
	return b.String(), lit
}

// fill puts args, which are text already, where the verbs of format are.
func fill(format string, args []string) string {
	next := 0
	return verbRe.ReplaceAllStringFunc(format, func(verb string) string {
		if verb == "%%" {
			return "%"
		}
		if m := verbRe.FindStringSubmatch(verb); m[1] != "" {
			next, _ = strconv.Atoi(m[1])
			next--
		}
		next++
		if next < 1 || next > len(args) {
			return verb
		}
		return args[next-1]
	})
}

// Message translates a text another process wrote in Chinese, formatted
// from one of the wire keys; what fills the key's verbs is translated the
// same way, so an error that wraps another reads as one. A text without a
// match is returned as is.
func Message(text string) string { return active().message(text) }

// message is Message in the language c, which stays the same for the parts
// of text when another one is chosen meanwhile.
func (c *catalog) message(text string) string {
	if c.code == ZH || !hasHan(text) {
		return text
	}
	if s, ok := c.find(text); ok {
		return s
	}
	if s, ok := c.messages.get(text); ok {
		return s
	}
	out := c.matchWire(text)
	c.messages.put(text, out)
	return out
}

const maxMessages = 512

// messageCache remembers what Message made of a text: a list of records
// shows and searches the same few errors on every frame.
type messageCache struct {
	mu   sync.Mutex
	m    map[string]string
	prev map[string]string
}

func (c *messageCache) get(text string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s, ok := c.m[text]; ok {
		return s, true
	}
	if s, ok := c.prev[text]; ok {
		if len(c.m) >= maxMessages/2 {
			c.prev = c.m
			c.m = make(map[string]string, maxMessages/2)
		}
		c.m[text] = s
		return s, true
	}
	return "", false
}

func (c *messageCache) put(text, out string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = make(map[string]string, maxMessages/2)
	} else if len(c.m) >= maxMessages/2 {
		c.prev = c.m
		c.m = make(map[string]string, maxMessages/2)
	}
	c.m[text] = out
}

// matchWire is message for a text that is no key itself.
func (c *catalog) matchWire(text string) string {
	for _, t := range c.templates() {
		m := t.re.FindStringSubmatch(text)
		// A group as long as the text would match the same template again.
		if m == nil || slices.Contains(m[1:], text) {
			continue
		}
		args := m[1:]
		for i := range args {
			args[i] = c.message(args[i])
		}
		return fill(t.format, args)
	}
	return text
}

// MessageIn translates the texts formatted from keys wherever they stand in
// text (an engine puts its own words around them). Their verbs stand for
// one word each.
func MessageIn(text string, keys []string) string {
	c := active()
	if c.code == ZH || !hasHan(text) {
		return text
	}
	for _, k := range keys {
		format, ok := c.find(k)
		if !ok {
			continue
		}
		p, _ := pattern(k, `(\S+?)`)
		re := regexp.MustCompile(p)
		text = re.ReplaceAllStringFunc(text, func(s string) string {
			return fill(format, re.FindStringSubmatch(s)[1:])
		})
	}
	return text
}

// hasHan reports whether s may hold Chinese; text without any is left alone.
func hasHan(s string) bool {
	for _, r := range s {
		if r >= 0x3001 { // Han characters and CJK punctuation; skips Latin text
			return true
		}
	}
	return false
}

// foreignError is an error of another process: its text is translated when
// it is read, and errors.Is and As still see the error itself.
type foreignError struct{ err error }

func (e foreignError) Error() string { return Message(e.err.Error()) }
func (e foreignError) Unwrap() error { return e.err }

// Foreign makes err, whose text another process wrote in Chinese, say it in
// the language shown.
func Foreign(err error) error {
	if err == nil {
		return nil
	}
	return foreignError{err}
}

// Ours is text on one line if it is a message of the catalog in the language
// shown, formatted or not: written for the user, unlike what the system or the
// core says of an error. Of what such text has in it only the first line stays,
// and the message goes on after it. "" is a text that is not; a message with next
// to no words of its own does not tell.
func Ours(text string) string {
	c := active()
	ours, end := false, "" // the message's own words after all else; the longest that fit
	for key := range english.table() {
		if last, ok := formattedFrom(c.text(key), text); ok {
			ours = true
			if len(last) > len(end) {
				end = last
			}
		}
	}
	if !ours {
		return ""
	}
	first, _, more := strings.Cut(strings.TrimSuffix(text, end), "\n")
	if !more {
		return text
	}
	return first + end
}

// fixedText is how many bytes of a format's own text tell what it wrote from
// other texts.
const fixedText = 8

// formattedFrom reports whether text may have been formatted from format, and
// what of format stands after its last verb.
func formattedFrom(format, text string) (last string, ok bool) {
	if format == text {
		return "", true
	}
	verbs := verbRe.FindAllStringIndex(format, -1)
	if len(verbs) == 0 {
		return "", false
	}
	var parts []string // the fixed text around the verbs
	at, lit := 0, 0
	for _, m := range verbs {
		parts = append(parts, format[at:m[0]])
		lit += m[0] - at
		at = m[1]
	}
	last = format[at:]
	if lit+len(last) < fixedText {
		return "", false
	}
	rest, ok := strings.CutPrefix(text, parts[0])
	if !ok {
		return "", false
	}
	for _, p := range parts[1:] {
		if _, rest, ok = strings.Cut(rest, p); !ok {
			return "", false
		}
	}
	return last, strings.HasSuffix(rest, last)
}
