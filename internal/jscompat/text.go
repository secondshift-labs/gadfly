package jscompat

import (
	"strings"
	"unicode/utf8"
)

// IsSpace reports whether JavaScript counts a character as whitespace: the characters that
// String.prototype.trim removes and that \s matches in a pattern. Go's own set differs twice. It lacks the
// byte-order mark U+FEFF, and it holds U+0085, which JavaScript does not count.
func IsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return 0x2000 <= r && r <= 0x200a
}

// SpaceClass is \s as JavaScript reads it, for use inside a pattern of Go's regexp package, where \s matches
// the ASCII whitespace only.
const SpaceClass = `[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

// TrimSpace removes JavaScript's whitespace from both ends of a text, as String.prototype.trim does.
func TrimSpace(s string) string {
	return strings.TrimFunc(s, IsSpace)
}

// Len16 is the length of a text in UTF-16 units, which is what JavaScript's .length counts. A character
// outside the first plane, such as an emoji, counts as two.
func Len16(s string) int {
	n := 0
	for _, r := range s {
		n += units(r)
	}
	return n
}

func units(r rune) int {
	if r > 0xffff {
		return 2
	}
	return 1
}

// Cut16 returns the start of a text, at most max UTF-16 units long, as JavaScript's slice(0, max) does. It
// differs from JavaScript in one case, on purpose: a cut that would fall inside a character that takes two
// units falls before that character, because a Go text holds whole characters and half of one cannot be
// printed.
func Cut16(s string, max int) string {
	n := 0
	for i, r := range s {
		n += units(r)
		if n > max {
			return s[:i]
		}
	}
	return s
}

// asciiOrder holds the printable ASCII characters in the order that Node's localeCompare gives them, which is
// the order of the Unicode collation's root: the space, the punctuation, the digits, and the letters with the
// small one of each before the capital. testdata/recorded.json holds the same text, recorded from Node.
const asciiOrder = " _-,;:!?.'\"()[]{}@*/\\&#%`^+<=>|~$0123456789aAbBcCdDeEfFgGhHiIjJkKlLmMnNoOpPqQrRsStTuUvVwWxXyYzZ"

// weights holds, for each ASCII character, where it stands in the order, counted from 1, with a letter at
// its small form's place. Zero means that the character is skipped: the control characters other than the
// five that are whitespace.
var weights = func() (w [utf8.RuneSelf]int) {
	// The five whitespace controls come before the space, in this order.
	for i, c := range "\t\n\v\f\r" {
		w[c] = i + 1
	}
	base := 6
	for i, c := range asciiOrder {
		w[c] = base + i
	}
	for c := 'A'; c <= 'Z'; c++ {
		w[c] = w[c+'a'-'A']
	}
	return w
}()

// nonASCII is the weight above which a character outside ASCII stands, by its code point.
const nonASCII = 1 << 10

// weight returns a character's place in the order, or 0 for one that is skipped.
func weight(r rune) int {
	if r < utf8.RuneSelf {
		return weights[r]
	}
	return nonASCII + int(r)
}

// Compare orders two texts as Node's a.localeCompare(b) orders them, for ASCII text. It returns -1, 0 or 1.
// The texts are compared first with capitals and small letters taken as equal. Only when that finds no
// difference does the case count, and then a small letter comes before its capital. So "a-b" comes before
// "ab", and "ab" before "aB", and "aB" before "Ab".
//
// A character outside ASCII stands after every ASCII character, by its code point. Node orders those by the
// locale, which this does not follow.
func Compare(a, b string) int {
	x, y := []rune(a), []rune(b)
	// The first pass: the weights, with the skipped characters left out.
	i, j := 0, 0
	for {
		for i < len(x) && weight(x[i]) == 0 {
			i++
		}
		for j < len(y) && weight(y[j]) == 0 {
			j++
		}
		switch {
		case i == len(x) && j == len(y):
			return compareCase(x, y)
		case i == len(x):
			return -1
		case j == len(y):
			return 1
		}
		if wx, wy := weight(x[i]), weight(y[j]); wx != wy {
			if wx < wy {
				return -1
			}
			return 1
		}
		i++
		j++
	}
}

// compareCase is the second pass, over two texts that the first pass found equal: the first place where one
// has a capital and the other a small letter decides.
func compareCase(x, y []rune) int {
	i, j := 0, 0
	for {
		for i < len(x) && weight(x[i]) == 0 {
			i++
		}
		for j < len(y) && weight(y[j]) == 0 {
			j++
		}
		if i == len(x) || j == len(y) {
			return 0
		}
		if cx, cy := capital(x[i]), capital(y[j]); cx != cy {
			if cy {
				return -1
			}
			return 1
		}
		i++
		j++
	}
}

func capital(r rune) bool { return 'A' <= r && r <= 'Z' }
