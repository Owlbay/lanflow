package env

import (
	"regexp"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui/editor"
)

var (
	yamlOnce sync.Once
	yamlLang *editor.Language
)

// YAMLLanguage returns a lightweight YAML editor.Language without referencing
// editor.LanguageFor, allowing the Go linker to drop mygo's 38 built-in
// language definitions (~230 KB).
func YAMLLanguage() *editor.Language {
	yamlOnce.Do(func() {
		brackets := []editor.BracketPair{
			{Open: "(", Close: ")"},
			{Open: "[", Close: "]"},
			{Open: "{", Close: "}"},
		}
		notIn := []editor.TokenKind{editor.TokenString, editor.TokenComment}
		autoClose := []editor.BracketPair{
			{Open: "(", Close: ")", NotIn: notIn},
			{Open: "[", Close: "]", NotIn: notIn},
			{Open: "{", Close: "}", NotIn: notIn},
			{Open: "\"", Close: "\"", NotIn: notIn},
			{Open: "'", Close: "'", NotIn: notIn},
		}
		yamlLang = &editor.Language{
			Name:           "YAML",
			Extensions:     []string{".yaml", ".yml"},
			LineComment:    "#",
			Brackets:       brackets,
			AutoClose:      autoClose,
			TabSize:        2,
			IncreaseIndent: regexp.MustCompile(`:\s*(#.*)?$|^\s*-\s*$`),
			Tokenizer:      editor.TokenizerFunc(tokenizeYAML),
		}
	})
	return yamlLang
}

func tokenizeYAML(line string, _ uint64, tokens []editor.Token) ([]editor.Token, uint64) {
	n := len(line)
	i := 0
	emit := func(end int, kind editor.TokenKind) {
		if end <= i {
			return
		}
		if k := len(tokens); k > 0 && tokens[k-1].Kind == kind {
			tokens[k-1].End = end
		} else {
			tokens = append(tokens, editor.Token{End: end, Kind: kind})
		}
		i = end
	}
	for i < n {
		c := line[i]
		if c == ' ' || c == '\t' {
			j := i + 1
			for j < n && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			emit(j, editor.TokenText)
			continue
		}
		if c == '#' {
			emit(n, editor.TokenComment)
			break
		}
		if c == '"' {
			j := i + 1
			for j < n {
				if line[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if line[j] == '"' {
					j++
					break
				}
				j++
			}
			emit(j, editor.TokenString)
			continue
		}
		if c == '\'' {
			j := i + 1
			for j < n {
				if line[j] == '\'' {
					j++
					if j < n && line[j] == '\'' {
						j++
						continue
					}
					break
				}
				j++
			}
			emit(j, editor.TokenString)
			continue
		}
		if c >= '0' && c <= '9' {
			j := i + 1
			for j < n && ((line[j] >= '0' && line[j] <= '9') || line[j] == '.' || line[j] == '_' || line[j] == 'x' || line[j] == 'X' || (line[j] >= 'a' && line[j] <= 'f') || (line[j] >= 'A' && line[j] <= 'F')) {
				j++
			}
			if j < n && isYAMLIdentChar(line[j]) {
				// Part of a key or word rather than a standalone number.
				for j < n && isYAMLIdentChar(line[j]) {
					j++
				}
				emit(j, yamlWordKind(line, i, j))
			} else {
				emit(j, editor.TokenNumber)
			}
			continue
		}
		if isYAMLIdentStart(c) {
			j := i + 1
			for j < n && isYAMLIdentChar(line[j]) {
				j++
			}
			emit(j, yamlWordKind(line, i, j))
			continue
		}
		if strings.IndexByte("|>-*&!?:[]{},", c) >= 0 {
			emit(i+1, editor.TokenOperator)
			continue
		}
		emit(i+1, editor.TokenText)
	}
	return tokens, 0
}

func isYAMLIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '~' || c >= 0x80
}

func isYAMLIdentChar(c byte) bool {
	return isYAMLIdentStart(c) || (c >= '0' && c <= '9') || c == '-' || c == '.' || c == '/'
}

func yamlWordKind(line string, start, end int) editor.TokenKind {
	// Key if followed by optional spaces and ':' (at EOL or followed by space/tab).
	k := end
	for k < len(line) && (line[k] == ' ' || line[k] == '\t') {
		k++
	}
	if k < len(line) && line[k] == ':' && (k+1 == len(line) || line[k+1] == ' ' || line[k+1] == '\t') {
		return editor.TokenProperty
	}
	switch line[start:end] {
	case "true", "false", "null", "yes", "no", "on", "off", "True", "False", "Null", "~":
		return editor.TokenConstant
	}
	return editor.TokenText
}
