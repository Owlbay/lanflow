package env

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"lanflow/internal/geo"
	"lanflow/internal/platform/emoji"
)

const (
	regionalA = '🇦' // a flag is two of these letters
	regionalZ = '🇿'
	// What every one of them starts with, to tell at once that there is none.
	regionalLead = "\xf0\x9f\x87"

	shownMost = 2000 // texts kept; logs bring ever new ones
)

var (
	shownMu sync.Mutex
	shown   = map[string]string{}
)

// Shown is s, a name or a text with names in it, as it is drawn: without the
// flags the system has no picture of and draws a crossed box for. Such a flag
// gives way to its two letters where the text around it does not name the
// country, so that names stay apart. Text, Num and Highlight ask it
// themselves; what is drawn or measured otherwise, as a tooltip, has to.
func Shown(s string) string {
	if !strings.Contains(s, regionalLead) {
		return s
	}
	shownMu.Lock()
	defer shownMu.Unlock()
	if out, ok := shown[s]; ok {
		return out
	}
	if len(shown) >= shownMost {
		clear(shown)
	}
	out := withoutFlags(s, emoji.Draws)
	shown[s] = out
	return out
}

func withoutFlags(s string, draws func(flag string) bool) string {
	// The flags of s, and the text before each and after the last.
	var flags []string
	texts := []string{""}
	runes := []rune(s)
	regional := func(i int) bool { return i < len(runes) && runes[i] >= regionalA && runes[i] <= regionalZ }
	from, missing := 0, false
	for i := 0; i < len(runes); i++ {
		if !regional(i) || !regional(i+1) {
			continue
		}
		f := string(runes[i : i+2])
		missing = missing || !draws(f)
		texts[len(texts)-1] = string(runes[from:i])
		flags, texts = append(flags, f), append(texts, "")
		i++
		from = i + 1
	}
	if !missing {
		return s
	}
	texts[len(texts)-1] = string(runes[from:])

	out := texts[0]
	for i, f := range flags {
		before, after := texts[i], texts[i+1]
		switch code := letters(f); {
		case draws(f):
			out += f
		case names(after, code) || names(before, code):
			if last, _ := utf8.DecodeLastRuneInString(out); out == "" || last == ' ' || unicode.IsPunct(last) {
				after = strings.TrimLeft(after, " ")
			}
			if after == "" {
				out = strings.TrimRight(out, " ")
			}
		default:
			out += code
		}
		out += after
	}
	return out
}

// letters is the country code a flag is made of.
func letters(flag string) string {
	var b strings.Builder
	for _, r := range flag {
		b.WriteRune('A' + r - regionalA)
	}
	return b.String()
}

// names reports whether text names the country with code.
func names(text, code string) bool {
	p, ok := geo.FromName(text)
	return ok && p.Country == code
}
