package jscompat

import (
	"encoding/json"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"testing"
)

// recorded is what Node printed. testdata/record.js writes the file, and testdata/README.md says how.
type recorded struct {
	CharOrder string          `json:"charOrder"`
	NameOrder []string        `json:"nameOrder"`
	Pairs     [][]any         `json:"pairs"`
	Numbers   [][2]string     `json:"numbers"`
	Spaces    []rune          `json:"spaces"`
	Lengths   [][]any         `json:"lengths"`
	JSON      map[string]form `json:"json"`
	// Reparse holds a JSON text, and what Node writes after it has parsed it: indented, and on one line.
	Reparse [][3]string `json:"reparse"`
	// Unparseable holds a text, and whether JSON.parse refuses it.
	Unparseable [][]any `json:"unparseable"`
}

type form struct {
	Indented string `json:"indented"`
	Compact  string `json:"compact"`
}

func node(t *testing.T) recorded {
	t.Helper()
	b, err := os.ReadFile("testdata/recorded.json")
	if err != nil {
		t.Fatal(err)
	}
	var r recorded
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTheOrderOfASCIIIsNodes(t *testing.T) {
	r := node(t)
	if r.CharOrder != asciiOrder {
		t.Fatalf("the order in the code is\n%q\nand Node's is\n%q", asciiOrder, r.CharOrder)
	}
	// Node sorted these names. Each one stands before every one after it, or equal to it.
	strict := 0
	for i, a := range r.NameOrder {
		for _, b := range r.NameOrder[i+1:] {
			forward, back := Compare(a, b), Compare(b, a)
			if forward > 0 || back < 0 || forward != -back {
				t.Errorf("Compare(%q, %q) = %d and the other way %d, and Node has the first before the second", a, b, forward, back)
			}
			if forward < 0 {
				strict++
			}
		}
	}
	if n := len(r.NameOrder); strict < n*(n-1)/2-5 {
		t.Errorf("only %d of the pairs differ, so the list tests little", strict)
	}
	// A sort with Compare gives Node's list back.
	sorted := slices.Clone(r.NameOrder)
	slices.Reverse(sorted)
	slices.SortStableFunc(sorted, Compare)
	if !slices.Equal(sorted, r.NameOrder) {
		t.Errorf("sorted:\n%q\nNode:\n%q", sorted, r.NameOrder)
	}
	for _, p := range r.Pairs {
		a, b, want := p[0].(string), p[1].(string), int(p[2].(float64))
		if got := Compare(a, b); got != want {
			t.Errorf("Compare(%q, %q) = %d, and Node gives %d", a, b, got, want)
		}
	}
}

func TestTwoNamesThatDifferAtAHyphenAndAHash(t *testing.T) {
	// The hyphen stands before the hash, so the longer name comes first. A comparison by bytes says the same
	// here, and the opposite for a hyphen against a letter.
	if Compare("x/y-z#1", "x/y#1") != -1 || Compare("x/y#1", "x/y-z#1") != 1 {
		t.Error("a hyphen does not stand before a hash")
	}
	if Compare("a-b", "ab") != -1 || Compare("aB", "ab") != 1 || Compare("B", "a") != 1 {
		t.Error("the order of a hyphen, of case or of letters is wrong")
	}
	// A character outside ASCII stands after ASCII, by its code point. This is where the order leaves Node's.
	if Compare("é", "z") != 1 || Compare("é", "ü") != -1 || Compare("日", "é") != 1 {
		t.Error("the order outside ASCII is not by code point")
	}
}

func TestNumberPrintsWhatJavaScriptPrints(t *testing.T) {
	for _, c := range node(t).Numbers {
		f, err := strconv.ParseFloat(c[0], 64)
		if err != nil {
			t.Fatal(err)
		}
		if got := Number(f); got != c[1] {
			t.Errorf("Number(%s) = %q, and Node prints %q", c[0], got, c[1])
		}
	}
	for f, want := range map[float64]string{math.Inf(1): "Infinity", math.Inf(-1): "-Infinity"} {
		if got := Number(f); got != want {
			t.Errorf("Number(%v) = %q", f, got)
		}
	}
	if got := Number(math.NaN()); got != "NaN" {
		t.Errorf("Number(NaN) = %q", got)
	}
}

func TestWhitespaceIsJavaScripts(t *testing.T) {
	r := node(t)
	class := regexp.MustCompile("^" + SpaceClass + "$")
	var got, matched []rune
	for c := rune(0); c <= 0xffff; c++ {
		if IsSpace(c) {
			got = append(got, c)
		}
		// A lone half of a pair is no character in Go.
		if (c < 0xd800 || c > 0xdfff) && class.MatchString(string(c)) {
			matched = append(matched, c)
		}
	}
	if !slices.Equal(got, r.Spaces) {
		t.Errorf("IsSpace holds %U, and Node's set is %U", got, r.Spaces)
	}
	if !slices.Equal(matched, r.Spaces) {
		t.Errorf("SpaceClass matches %U, and Node's set is %U", matched, r.Spaces)
	}
	// The two that Go's own set gets wrong.
	if !IsSpace(0xfeff) || !IsSpace(0xa0) || IsSpace(0x85) {
		t.Error("the byte-order mark and the no-break space count, and U+0085 does not")
	}
	if got := TrimSpace("\ufeff\u00a0 text \u2028\t"); got != "text" {
		t.Errorf("TrimSpace = %q", got)
	}
	if got := TrimSpace("\u0085text\u0085"); got != "\u0085text\u0085" {
		t.Errorf("TrimSpace removed U+0085: %q", got)
	}
}

func TestLen16CountsUnits(t *testing.T) {
	for _, c := range node(t).Lengths {
		text, want := c[0].(string), int(c[1].(float64))
		if got := Len16(text); got != want {
			t.Errorf("Len16(%q) = %d, and Node's length is %d", text, got, want)
		}
	}
}

func TestCut16NeverSplitsACharacter(t *testing.T) {
	for _, c := range []struct {
		text string
		max  int
		want string
	}{
		{"plain text", 5, "plain"},
		{"plain", 5, "plain"},
		{"plain", 9, "plain"},
		{"plain", 0, ""},
		// A letter and the mark that follows it are two characters of one unit each, as in JavaScript.
		{"cafe\u0301 au lait", 5, "cafe\u0301"},
		{"cafe\u0301 au lait", 4, "cafe"},
		// An emoji takes two units. A cut after its first unit falls before it, where JavaScript prints half.
		{"ab😀cd", 2, "ab"},
		{"ab😀cd", 3, "ab"},
		{"ab😀cd", 4, "ab😀"},
		{"😀", 1, ""},
		{"日本語", 2, "日本"},
	} {
		if got := Cut16(c.text, c.max); got != c.want {
			t.Errorf("Cut16(%q, %d) = %q, want %q", c.text, c.max, got, c.want)
		}
		if got := Cut16(c.text, c.max); Len16(got) > c.max {
			t.Errorf("Cut16(%q, %d) is %d units long", c.text, c.max, Len16(got))
		}
	}
}

func TestMarshalWritesWhatJSONStringifyWrites(t *testing.T) {
	// The same values as testdata/record.js builds.
	values := map[string]any{
		"null":         nil,
		"true":         true,
		"text":         "plain",
		"escapes":      "quote \" backslash \\ slash / newline \n tab \t return \r backspace \b feed \f bell \u0007 escape \u001b unit \u001f del \u007f",
		"html":         `<a href="x">&amp;</a>`,
		"separators":   "line \u2028 paragraph \u2029 nbsp \u00a0 bom \ufeff",
		"unicode":      "café — 日本語 😀",
		"empty list":   []any{},
		"empty object": Object{},
		"list":         []any{1, "two", nil, true, []any{}, Object{}},
		"nested": Object{
			{"b", 1},
			{"a", []any{Object{{"z", nil}, {"y", []any{1, 2}}}}},
			{"c", Object{{"d", Object{}}}},
		},
		"undefined member":    Object{{"kept", 1}, {"gone", Undefined}, {"also", nil}},
		"undefined in a list": []any{1, Undefined, 3},
		"numbers":             []any{0, math.Copysign(0, -1), 1.5, 1e21, 1e-7, math.NaN(), math.Inf(1), math.Inf(-1), 9007199254740992.0, 12345600},
		"key order":           Object{{"zebra", 1}, {"apple", 2}, {"mango", 3}},
		"keys":                Object{{"a \"quoted\" key", 1}, {"tab\tkey", 2}},
	}
	r := node(t)
	if len(r.JSON) != len(values) {
		t.Errorf("Node recorded %d values, and the test builds %d", len(r.JSON), len(values))
	}
	for name, want := range r.JSON {
		value, ok := values[name]
		if !ok {
			t.Errorf("the test builds no value named %q", name)
			continue
		}
		if got := string(Marshal(value)); got != want.Indented {
			t.Errorf("%s, indented:\n%s\nNode:\n%s", name, got, want.Indented)
		}
		if got := string(Compact(value)); got != want.Compact {
			t.Errorf("%s, compact:\n%s\nNode:\n%s", name, got, want.Compact)
		}
	}
	// The other lists that Marshal takes.
	if got := string(Compact([]string{"a", "b"})); got != `["a","b"]` {
		t.Errorf("a list of texts = %s", got)
	}
	if got := string(Compact([]Object{{{"a", int64(1)}}})); got != `[{"a":1}]` {
		t.Errorf("a list of objects = %s", got)
	}
	// <, > and & are written as they are, which Go's own encoder does not do.
	if got := string(Compact("<&>")); got != `"<&>"` {
		t.Errorf("Compact = %s", got)
	}
}

func TestMarshalRefusesATypeThatItDoesNotWrite(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("a value of another type was written")
		}
	}()
	Marshal(map[string]int{"a": 1})
}

func TestParseThenMarshalWritesWhatNodeWritesForTheSameText(t *testing.T) {
	r := node(t)
	if len(r.Reparse) < 15 {
		t.Fatalf("the recording holds %d texts to parse", len(r.Reparse))
	}
	for _, c := range r.Reparse {
		source, indented, compact := c[0], c[1], c[2]
		v, err := Parse([]byte(source))
		if err != nil {
			t.Errorf("Parse(%q): %v", source, err)
			continue
		}
		if got := string(Marshal(v)); got != indented {
			t.Errorf("Parse(%q), indented:\n%s\nNode writes:\n%s", source, got, indented)
		}
		if got := string(Compact(v)); got != compact {
			t.Errorf("Parse(%q), on one line:\n%s\nNode writes:\n%s", source, got, compact)
		}
	}
}

func TestParseRefusesWhatNodeRefuses(t *testing.T) {
	r := node(t)
	if len(r.Unparseable) < 10 {
		t.Fatalf("the recording holds %d texts that are no JSON", len(r.Unparseable))
	}
	for _, c := range r.Unparseable {
		source, refused := c[0].(string), c[1].(bool)
		if _, err := Parse([]byte(source)); (err != nil) != refused {
			t.Errorf("Parse(%q): %v, and Node refuses it: %v", source, err, refused)
		}
	}
}

func TestAnObjectThatParseReadKeepsItsKeysInPlace(t *testing.T) {
	v, err := Parse([]byte(`{"plan_path":"/tmp/p.json","launch":[{"ref":"acme/widget#7","wave":1}],"launched":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	// The value is an Object, so a caller can change one member and write the rest back as it was.
	o, ok := v.(Object)
	if !ok || len(o) != 3 || o[0].Key != "plan_path" || o[1].Key != "launch" || o[2].Key != "launched" {
		t.Fatalf("parsed %#v", v)
	}
	o[2].Value = []any{Object{{Key: "ref", Value: "acme/widget#7"}}}
	want := `{"plan_path":"/tmp/p.json","launch":[{"ref":"acme/widget#7","wave":1}],"launched":[{"ref":"acme/widget#7"}]}`
	if got := string(Compact(o)); got != want {
		t.Errorf("written back:\n%s\nwant:\n%s", got, want)
	}
}
