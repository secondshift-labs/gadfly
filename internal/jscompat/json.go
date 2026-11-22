// Package jscompat holds the rules that make Go print what Node prints. The queue and the batch code were
// scripts for Node, and other tools read their output, so the Go code that replaces them prints the same
// bytes. Stock Go differs from Node in a few places, and each rule here follows Node in one of them.
package jscompat

import (
	"bytes"
	"math"
	"strconv"
	"strings"
)

// Object is a JSON object whose members are written in the order that they are listed. Go's own maps have no
// order, and a struct would tie the order to its fields.
type Object []Member

// Member is one member of an Object.
type Member struct {
	Key   string
	Value any
}

// undefined is the type of Undefined.
type undefined struct{}

// Undefined is JavaScript's undefined. A member with this value is left out of its object, and in a list it
// is written as null, as JSON.stringify does.
var Undefined = undefined{}

// Marshal writes a value as JSON.stringify(value, null, 2) writes it, with no newline at the end. A value is
// nil, a bool, a string, an int, an int64, a float64, an Object, or a list: []any, []string or []Object. Any
// other type makes it panic, because the caller builds the value and a wrong type is a mistake in the code.
func Marshal(v any) []byte {
	var b bytes.Buffer
	write(&b, v, "", "  ")
	return b.Bytes()
}

// Compact writes a value as JSON.stringify(value) writes it: on one line, with no spaces.
func Compact(v any) []byte {
	var b bytes.Buffer
	write(&b, v, "", "")
	return b.Bytes()
}

func write(b *bytes.Buffer, v any, indent, step string) {
	switch v := v.(type) {
	case nil, undefined:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case string:
		writeString(b, v)
	case int:
		b.WriteString(strconv.Itoa(v))
	case int64:
		b.WriteString(strconv.FormatInt(v, 10))
	case float64:
		b.WriteString(jsonNumber(v))
	case Object:
		writeObject(b, v, indent, step)
	case []any:
		writeList(b, len(v), func(i int) any { return v[i] }, indent, step)
	case []string:
		writeList(b, len(v), func(i int) any { return v[i] }, indent, step)
	case []Object:
		writeList(b, len(v), func(i int) any { return v[i] }, indent, step)
	default:
		panic("jscompat: a value of a type that Marshal does not write")
	}
}

// writeObject writes the members that have a value. An object with none is {} on one line.
func writeObject(b *bytes.Buffer, o Object, indent, step string) {
	inner := indent + step
	n := 0
	for _, m := range o {
		if _, skip := m.Value.(undefined); skip {
			continue
		}
		if n == 0 {
			b.WriteByte('{')
		} else {
			b.WriteByte(',')
		}
		n++
		newline(b, inner, step)
		writeString(b, m.Key)
		b.WriteByte(':')
		if step != "" {
			b.WriteByte(' ')
		}
		write(b, m.Value, inner, step)
	}
	if n == 0 {
		b.WriteString("{}")
		return
	}
	newline(b, indent, step)
	b.WriteByte('}')
}

// writeList writes a list. An empty list is [] on one line.
func writeList(b *bytes.Buffer, n int, at func(i int) any, indent, step string) {
	if n == 0 {
		b.WriteString("[]")
		return
	}
	inner := indent + step
	b.WriteByte('[')
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		newline(b, inner, step)
		write(b, at(i), inner, step)
	}
	newline(b, indent, step)
	b.WriteByte(']')
}

func newline(b *bytes.Buffer, indent, step string) {
	if step != "" {
		b.WriteByte('\n')
		b.WriteString(indent)
	}
}

const hex = "0123456789abcdef"

// writeString escapes what JavaScript escapes and nothing else: the quote, the backslash, and the characters
// below the space. Go's own encoder also escapes <, > and &, and the two line separators U+2028 and U+2029,
// which JSON.stringify writes as they are.
func writeString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				b.WriteString(`\u00`)
				b.WriteByte(hex[r>>4])
				b.WriteByte(hex[r&0xf])
				continue
			}
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}

// jsonNumber is Number for JSON: a number that is not finite is null there.
func jsonNumber(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "null"
	}
	return Number(f)
}

// Number prints a number as JavaScript's String(n) prints it. A whole number has no point. A number from
// 1e21 up is written with an exponent and a sign, as in 1e+21, and so is one below 1e-6, as in 1e-7. Between
// them the digits are written out. Go's own shortest form switches to an exponent at other sizes, and
// writes it with two digits.
func Number(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	// The shortest digits that give the number back, as d.ddde±xx.
	mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e")
	digits := strings.Replace(mantissa, ".", "", 1)
	e, _ := strconv.Atoi(exponent)
	// n is where the point falls, counted from the left of the digits, as the language's rule names it.
	k, n := len(digits), e+1
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	}
	exp := strconv.Itoa(n - 1)
	if n-1 > 0 {
		exp = "+" + exp
	}
	if k == 1 {
		return sign + digits + "e" + exp
	}
	return sign + digits[:1] + "." + digits[1:] + "e" + exp
}
