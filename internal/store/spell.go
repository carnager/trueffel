package store

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	playsRe = regexp.MustCompile(`^\((\d+)(?:\)\s*|, )`)
	wordRe  = regexp.MustCompile(`[\p{L}\p{M}]+(?:['’´` + "`" + `][\p{L}\p{M}]+)*`)
	romanRe = regexp.MustCompile(`^(?:I{2,3}|IV|VI{1,3}|IX|XI{0,3})$`)
)

// spell turns names printed in capitals into normal spelling. Short single
// names and words without a vowel are probably meant to be capitals.
func spell(n string) string {
	if n != strings.ToUpper(n) || n == strings.ToLower(n) {
		return n
	}
	words := wordRe.FindAllString(n, -1)
	if len(words) == 1 && len([]rune(words[0])) <= 4 {
		return n
	}
	dotted := regexp.MustCompile(`^(?:\p{L}\.)+$`)
	if dotted.MatchString(strings.ReplaceAll(n, " ", "")) {
		return n
	}
	return wordRe.ReplaceAllStringFunc(n, func(w string) string {
		if w != "JR" && w != "ST" && (romanRe.MatchString(w) || !strings.ContainsFunc(w, vowel)) {
			return w
		}
		r := []rune(strings.ToLower(w))
		r[0] = unicode.ToUpper(r[0])
		return string(r)
	})
}

func vowel(r rune) bool {
	return r > 127 && unicode.IsLetter(r) || strings.ContainsRune("AEIOUY", r)
}
