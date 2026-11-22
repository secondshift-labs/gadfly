# Node compatibility

## Overview

The queue and the batch code were scripts for Node, and other tools read what they print. The Go code that replaces them prints the same bytes. Stock Go differs from Node in eight places, and this package holds the rule for four of them. [json.go](./json.go) writes JSON as `JSON.stringify` writes it. [text.go](./text.go) holds JavaScript's whitespace, lengths and cuts in UTF-16 units, and the order that Node gives two texts.

The batch code uses the package. `internal/queue` does not: it follows Go's own rules for JSON and for text, and its recorded files still match byte for byte.

## Interface

- `Object` is a JSON object whose members are written in the order that they are listed, and `Member{Key, Value}` is one of them. [json.go:Object] [json.go:Member]
- `Marshal(value)` writes a value as `JSON.stringify(value, null, 2)` does, and `Compact(value)` as `JSON.stringify(value)` does. Neither adds a newline. A value is nil, a bool, a string, an int, an int64, a float64, an `Object`, or a list: `[]any`, `[]string` or `[]Object`. [json.go:Marshal] [json.go:Compact]
- `Parse(data)` reads JSON as `JSON.parse` does, into the values that `Marshal` writes: nil, a bool, a string, a float64, an `Object`, or a list. So a program that reads a file and writes it back writes what Node wrote for `JSON.stringify(JSON.parse(text), null, 2)`. The batch code does that with a plan file. [parse.go:Parse]
- `Undefined` is JavaScript's `undefined`: a member with this value is left out of its object, and in a list it is written as `null`. [json.go:Undefined]
- `Number(f)` prints a number as JavaScript's `String(n)` does. [json.go:Number]
- `IsSpace(r)` reports whether JavaScript counts a character as whitespace. `TrimSpace(s)` is `String.prototype.trim`. `SpaceClass` is `\s` as JavaScript reads it, for use inside a pattern of Go's `regexp`. [text.go:IsSpace] [text.go:TrimSpace] [text.go:SpaceClass]
- `Len16(s)` is a text's length in UTF-16 units, which is what `.length` counts. `Cut16(s, max)` is the start of a text, at most `max` units long. [text.go:Len16] [text.go:Cut16]
- `Compare(a, b)` orders two texts as Node's `a.localeCompare(b)` does, for ASCII text. It returns -1, 0 or 1. [text.go:Compare]

## Invariants

- **The eight rules, and where each is kept.** Four are here: whitespace, JSON, the cut, and the order of two texts. A stable sort is used wherever a script sorts, because Node's sort is stable. The other three belong to the batch code and arrive with it: time zone data built into the binary, one pattern that looks ahead and is rewritten to an equal form, and the folding of case in a pattern, which JavaScript does for ASCII letters only. [text.go:IsSpace] [json.go:Marshal] [text.go:Cut16] [text.go:Compare]
- **JSON keeps the listed order of its keys.** A Go map has no order, and JavaScript writes the keys of an object as they were added. A key that is a whole number would go first in JavaScript, whatever its place. No output of gadfly has such a key, and `Marshal` does not move one. [json.go:writeObject]
- **An object that `Parse` read has its keys in JavaScript's order.** That is the order of the text, with two exceptions. A key that is there twice keeps its first place and takes its last value. A key that is a whole number, written as JavaScript writes one and below 2^32 - 1, goes before every other key, in the order of the numbers. [parse.go:parseValue] [parse.go:indexKeysFirst] [jscompat_test.go:TestParseThenMarshalWritesWhatNodeWritesForTheSameText]
- **`Parse` refuses what `JSON.parse` refuses,** among them text after the value, a comma before a closing bracket, and a number with a leading zero. One thing differs: half of a surrogate pair, written as an escape, is read as the replacement character. [parse.go:Parse] [jscompat_test.go:TestParseRefusesWhatNodeRefuses]
- **JSON escapes what JavaScript escapes, and nothing else:** the quote, the backslash, and the characters below the space, with `\b`, `\f`, `\n`, `\r` and `\t` in their short forms. `<`, `>` and `&` are written as they are, and so are the line separators U+2028 and U+2029. Go's own encoder escapes all five. [json.go:writeString]
- **An empty list is `[]` and an empty object is `{}`,** each on one line, also with an indent. [json.go:writeList] [json.go:writeObject]
- **A number has JavaScript's form.** A whole number has no point. A number from `1e21` up, or below `1e-6`, is written with an exponent, as in `1e+21` and `1e-7`. In JSON, a number that is not finite is `null`. [json.go:Number] [json.go:jsonNumber]
- `Marshal` panics for a value of a type that it does not write. The caller builds the value, so a wrong type is a mistake in the code and not a state of the world. [json.go:write]
- **Whitespace is JavaScript's set.** It holds the byte-order mark U+FEFF and the no-break space U+00A0, and it does not hold U+0085. Go's `unicode.IsSpace` differs on the first and the last, and `\s` in Go's `regexp` matches the ASCII whitespace only. [text.go:IsSpace] [jscompat_test.go:TestWhitespaceIsJavaScripts]
- **A cut never splits a character.** `Cut16` counts as JavaScript's `slice` does, with one difference on purpose: a cut that would fall inside a character of two units, such as an emoji, falls before it. JavaScript prints half of it there, and a Go text cannot hold half. A letter and a mark that follows it are two characters, and a cut can fall between them, as in JavaScript. [text.go:Cut16] [jscompat_test.go:TestCut16NeverSplitsACharacter]
- **The order of ASCII text is the root order of the Unicode collation,** which Node's `localeCompare` uses in an English locale: the whitespace, the punctuation, the digits, then the letters. Two texts are compared first with capitals and small letters taken as equal. Only when that finds no difference does the case count, and then the small letter comes first. So `a-b` comes before `ab`, and `ab` before `aB`. The control characters other than the five that are whitespace are skipped. [text.go:Compare] [text.go:asciiOrder] [text.go:weights]
- **A character outside ASCII stands after every ASCII character, by its code point.** Node orders those by the locale, which this package does not follow. It is a listed difference of the design. [text.go:weight]
- The rules are held to what Node printed. `testdata/recorded.json` is written by `testdata/record.js`, and the tests compare each rule with it. [jscompat_test.go:TestTheOrderOfASCIIIsNodes] [jscompat_test.go:TestMarshalWritesWhatJSONStringifyWrites] [jscompat_test.go:TestNumberPrintsWhatJavaScriptPrints]

## Side Effects

- None. The package reads no file, starts no process and keeps no state.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/jscompat/`.
- `node internal/jscompat/testdata/record.js` writes the recording again. `testdata/README.md` says which Node wrote the file that is checked in. The order of ASCII text comes from the collation data that Node carries, so a newer Node can record another order.
