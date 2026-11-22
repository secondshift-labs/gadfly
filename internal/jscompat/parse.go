package jscompat

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strconv"
)

// Parse reads JSON as JSON.parse does, into the values that Marshal writes: nil, a bool, a string, a float64,
// an Object, or a list ([]any). A program that reads a file and writes it back, as the batch code does with a
// plan, then writes what Node wrote: JSON.stringify(JSON.parse(text), null, 2).
//
// An object keeps its keys in JavaScript's order. That is the order of the text, with two exceptions: a key
// that is there twice keeps its first place and takes its last value, and a key that is a whole number, written
// as JavaScript writes one, goes before every other key, in the order of the numbers.
//
// One thing differs from Node. A text with half of a surrogate pair, written as an escape, is read with the
// replacement character in its place. No output of gadfly holds one.
func Parse(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	// JSON.parse refuses text after the value.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("unexpected text after the JSON value")
		}
		return nil, err
	}
	return v, nil
}

func parseValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("unexpected end of JSON input")
		}
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '[':
			list := []any{}
			for dec.More() {
				item, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				list = append(list, item)
			}
			_, err := dec.Token()
			return list, err
		case '{':
			o := Object{}
			at := map[string]int{}
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, _ := keyTok.(string)
				value, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				if i, seen := at[key]; seen {
					o[i].Value = value
					continue
				}
				at[key] = len(o)
				o = append(o, Member{Key: key, Value: value})
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return indexKeysFirst(o), nil
		}
		return nil, errors.New("unexpected " + t.String())
	case json.Number:
		// Every number of JavaScript is a float64, and a whole number past 2^53 is rounded as it is there.
		f, err := strconv.ParseFloat(t.String(), 64)
		if err != nil && !isRange(err) {
			return nil, err
		}
		return f, nil
	default:
		// nil, a bool or a string.
		return tok, nil
	}
}

func isRange(err error) bool {
	var numErr *strconv.NumError
	return errors.As(err, &numErr) && errors.Is(numErr.Err, strconv.ErrRange)
}

// indexKeysFirst puts the keys that JavaScript treats as array indexes before the others, in the order of
// their numbers, and leaves the others in the order that they came in.
func indexKeysFirst(o Object) Object {
	isIndex := func(key string) (uint64, bool) {
		if key == "" || (len(key) > 1 && key[0] == '0') {
			return 0, false
		}
		n, err := strconv.ParseUint(key, 10, 64)
		// The largest array index is 2^32 - 2.
		return n, err == nil && n <= 4294967294 && strconv.FormatUint(n, 10) == key
	}
	var indexes, rest Object
	for _, m := range o {
		if _, ok := isIndex(m.Key); ok {
			indexes = append(indexes, m)
		} else {
			rest = append(rest, m)
		}
	}
	if len(indexes) == 0 {
		return o
	}
	sort.SliceStable(indexes, func(i, j int) bool {
		a, _ := isIndex(indexes[i].Key)
		b, _ := isIndex(indexes[j].Key)
		return a < b
	})
	return append(indexes, rest...)
}
