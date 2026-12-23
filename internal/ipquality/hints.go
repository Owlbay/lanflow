package ipquality

import (
	"slices"
	"strings"
	"unicode"

	"lanflow/internal/model"
)

// Words of the weak clues, lower case. Names are cut into words, so that
// "liverpool" is no pool. A trailing * matches the beginning of a word.
var (
	staticWords    = []string{"static*"}
	dynamicWords   = []string{"dynamic*", "dyn", "dynip", "dhcp*", "pool", "pools", "ippool", "ppp", "pppoe*", "dialup", "dialin"}
	educationWords = []string{"universit*", "universid*", "college", "school", "education*", "academic", "academy", "cernet*", "教育网", "大学", "学院"}
	satelliteWords = []string{"satellite*", "starlink*", "spacex", "viasat*", "hughesnet", "oneweb", "eutelsat", "inmarsat", "intelsat", "卫星", "星链"}
)

// hints finds the weak clues (Hint*) in the reverse DNS names and the
// organisation names of an address. They never change a conclusion.
func hints(ev Evidence) []string {
	names := []string{ev.Info.ISP}
	var ptr []string
	if r := ev.Registry; r != nil {
		names = append(names, r.Name, r.Org)
		ptr = r.PTR
	}
	found := map[string]bool{}
	for _, n := range names {
		w := words(n)
		found[model.HintEducation] = found[model.HintEducation] || match(w, educationWords)
		found[model.HintSatellite] = found[model.HintSatellite] || match(w, satelliteWords)
	}
	for _, host := range ptr {
		labels := strings.Split(strings.ToLower(strings.Trim(host, ".")), ".")
		// The domain says whose name it is, the labels before it what the
		// address is used for.
		own := strings.Join(labels[:max(len(labels)-2, 0)], ".")
		found[model.HintEducation] = found[model.HintEducation] || educationDomain(labels)
		found[model.HintSatellite] = found[model.HintSatellite] || match(words(host), satelliteWords)
		found[model.HintStatic] = found[model.HintStatic] || match(words(own), staticWords)
		found[model.HintDynamic] = found[model.HintDynamic] || match(words(own), dynamicWords)
	}
	var out []string
	for _, h := range []string{model.HintEducation, model.HintSatellite, model.HintStatic, model.HintDynamic} {
		if found[h] {
			out = append(out, h)
		}
	}
	return out
}

// educationDomain recognises x.edu, x.edu.cn and x.ac.jp.
func educationDomain(labels []string) bool {
	n := len(labels)
	if n >= 2 && labels[n-1] == "edu" {
		return true
	}
	return n >= 3 && len(labels[n-1]) == 2 && (labels[n-2] == "edu" || labels[n-2] == "ac")
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
}

func match(words, patterns []string) bool {
	return slices.ContainsFunc(words, func(w string) bool {
		return slices.ContainsFunc(patterns, func(p string) bool {
			if p[0] >= 0x80 { // Chinese has no spaces between words
				return strings.Contains(w, p)
			}
			if prefix, ok := strings.CutSuffix(p, "*"); ok {
				return strings.HasPrefix(w, prefix)
			}
			return w == p
		})
	})
}
