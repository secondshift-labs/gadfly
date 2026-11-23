package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

// The sources of a value, in the order that they are tried.
const (
	FromVariable = "variable"
	FromFile     = "file"
	FromBuiltIn  = "built-in"
)

// builtInFrom is how an error names a value that no source set.
const builtInFrom = "the built-in value"

// Value is a key's value and where it came from: variable, file, "flavor <name>" or built-in. V is nil for a key
// that has no value.
type Value struct {
	V      any
	Source string
	// Unknown holds, for a value of a flavor, what the flavor's own value held that this release does not
	// know, in words with a comma between them. Those words were taken out, or stand in V as the key's
	// strictest value. A command that stops or does less because of V names them, so that the person
	// learns which word to mend. It is text, so that two values can still be compared.
	Unknown string
}

// Invalid reports a value that fails its key's check. From says where the value came from, in words.
type Invalid struct {
	Key    string
	From   string
	Reason string
	// script, when it is not empty, is a script's own message for the value, which is printed as it is.
	script string
}

func (e *Invalid) Error() string {
	if e.script != "" {
		return e.script
	}
	return fmt.Sprintf("the setting %s from %s is not valid: %s", e.Key, e.From, e.Reason)
}

// Settings is the settings of one run: the variables, the file as it was read, and the table.
type Settings struct {
	env Env
	// Path is the settings file, whether or not it exists.
	Path string
	// Exists says whether the file is there.
	Exists bool
	// Unknown lists each member of the file that the table lacks. Such a member is ignored, so that an older
	// binary can read a file that a newer one wrote.
	Unknown []string
	// FlavorDefaults gives a key's value from the chosen flavor's chain, with the flavor's name. Load sets
	// it from Env.Flavor when a flavor is chosen. It is nil with the default flavor alone.
	FlavorDefaults func(key string) (raw any, flavor string, ok bool)
	// flavorErr is why the chosen flavor's defaults cannot be read. It is the answer for each key that a
	// flavor could have set and that no variable and no file sets.
	flavorErr error

	file  map[string]any
	world world
}

// Load reads the settings file. A file that does not exist gives settings with no file values. A file that
// cannot be read, or that is not one JSON object, is an error.
func Load(env Env) (*Settings, error) {
	path := FilePath(env)
	raw, err := readRaw(path)
	if err != nil {
		return nil, err
	}
	known, unknown := flatten(raw)
	_, statErr := os.Stat(path)
	s := &Settings{env: env, Path: path, Exists: statErr == nil, Unknown: unknown, file: known, world: newWorld(env)}
	s.bindFlavor()
	return s, nil
}

// bindFlavor asks the flavor code for the defaults of the chosen flavor. A flavor that cannot be read is no
// error of the load: a key that a variable or the file sets keeps its value, and `gadfly settings set
// flavor` can still mend the choice. The fault is the answer for every other key, because nobody can say
// what the flavor would have set.
func (s *Settings) bindFlavor() {
	if s.env.Flavor == nil {
		return
	}
	key, _ := Find("flavor")
	value, _, err := s.lookup(key)
	if err != nil {
		s.flavorErr = err
		return
	}
	if chosen, _ := value.V.(string); chosen != "" {
		s.FlavorDefaults, s.flavorErr = s.env.Flavor(s.env, chosen)
	}
}

// taken returns a flavor's value with what this release does not know taken out of it, and each thing that
// was taken out, in words:
//
//   - a harness or a tier of the models that this release lacks is left out;
//   - an item of a list that is none of the key's named values is left out;
//   - a word of a text key that is none of its named values becomes the key's strictest value.
//
// What is left is the flavor's value, also when nothing is left: a flavor that names only a harness which
// this release lacks asks for none of the ones that it has, and not for all of them. So the value of the
// first flavor that gives a key still wins, as it does on the release that knows every word.
//
// A flavor is shared, and one that was written for a newer gadfly still reads, as a key that this gadfly does
// not know is passed over in its file. Refusing the whole key would stop every review on a machine with the
// older gadfly, and the update that brings the newer one. A word with a typing mistake looks the same from
// here, which is why `gadfly flavor check` and `gadfly doctor` say each word.
func taken(key Key, v any) (out any, passed []string) {
	switch {
	case key.Kind == Models:
		models := v.(map[string]map[string]string)
		kept := map[string]map[string]string{}
		for _, harness := range slices.Sorted(maps.Keys(models)) {
			if !slices.Contains(LensHarnesses, harness) {
				passed = append(passed, "the harness "+harness)
				continue
			}
			for _, tier := range slices.Sorted(maps.Keys(models[harness])) {
				if !slices.Contains(LensTiers, tier) {
					passed = append(passed, "the tier "+harness+"."+tier)
					continue
				}
				if kept[harness] == nil {
					kept[harness] = map[string]string{}
				}
				kept[harness][tier] = models[harness][tier]
			}
		}
		return kept, passed
	case len(key.Choices) == 0:
		return v, nil
	case key.Kind == Text:
		if word := v.(string); !slices.Contains(key.Choices, word) {
			return key.strictest, []string{strconv.Quote(word)}
		}
	case key.Kind == List:
		kept := []string{}
		for _, item := range v.([]string) {
			if slices.Contains(key.Choices, item) {
				kept = append(kept, item)
			} else {
				passed = append(passed, strconv.Quote(item))
			}
		}
		return kept, passed
	}
	return v, nil
}

// Unknown returns what a raw value of a flavor's defaults.json holds that this release does not know, in
// words: a word that is none of a key's named values, and a harness or a tier of the models that it lacks.
// It returns none for a key that the table lacks, and for a value of the wrong kind, which is a fault.
func Unknown(path string, raw any) []string {
	key, known := Find(path)
	if !known {
		return nil
	}
	v, err := fromJSON(key, raw)
	if err != nil {
		return nil
	}
	_, passed := taken(key, v)
	return passed
}

// fromFlavor returns the value that the chosen flavor's chain gives a key, checked by the key's row. What
// this release does not know of it is passed over first.
func (s *Settings) fromFlavor(key Key) (v any, flavor string, ok bool, err error) {
	if key.NoFlavor {
		return nil, "", false, nil
	}
	if s.flavorErr != nil {
		return nil, "", false, s.flavorErr
	}
	if s.FlavorDefaults == nil {
		return nil, "", false, nil
	}
	raw, flavor, ok := s.FlavorDefaults(key.Path)
	if !ok {
		return nil, "", false, nil
	}
	if v, err = fromJSON(key, raw); err == nil {
		v, _ = taken(key, v)
		v, err = s.checked(key, v)
	}
	if err != nil {
		return nil, "", false, &Invalid{Key: key.Path, From: "the flavor " + flavor, Reason: err.Error()}
	}
	return v, flavor, true, nil
}

// unknownOf returns what the flavor's value for a key holds that this release does not know, in words with
// a comma between them.
func (s *Settings) unknownOf(key Key) string {
	if key.NoFlavor || s.flavorErr != nil || s.FlavorDefaults == nil {
		return ""
	}
	raw, _, ok := s.FlavorDefaults(key.Path)
	if !ok {
		return ""
	}
	return strings.Join(Unknown(key.Path, raw), ", ")
}

func newWorld(env Env) world {
	return world{home: env.Home, isDir: func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && info.IsDir()
	}}
}

// Resolve returns a key's value from the first source that has it: a variable, the file, the flavor's defaults,
// then the built-in value. A value that fails its check, from any source, is an *Invalid error that names the
// key and the source.
func (s *Settings) Resolve(path string) (Value, error) {
	key, ok := Find(path)
	if !ok {
		return Value{}, fmt.Errorf("%s is not a setting", path)
	}
	value, from, err := s.lookup(key)
	if err != nil {
		return Value{}, err
	}
	if err := s.checkOrder(key, value.V, from); err != nil {
		return Value{}, err
	}
	return value, nil
}

// lookup finds the value and checks it by its own row. from says where it came from, in words.
func (s *Settings) lookup(key Key) (value Value, from string, err error) {
	if v, name, ok, err := s.fromVariable(key); err != nil {
		return Value{}, "", err
	} else if ok {
		return Value{V: v, Source: FromVariable}, "the variable " + name, nil
	}
	if raw, ok := s.file[key.Path]; ok {
		from := "the settings file " + s.Path
		v, err := fromJSON(key, raw)
		if err == nil {
			v, err = s.checked(key, v)
		}
		if err != nil {
			return Value{}, "", &Invalid{Key: key.Path, From: from, Reason: err.Error()}
		}
		if key.Kind == Models {
			// The models are set one at a time, so the file's models go over the flavor's one by one: a
			// person who sets one tier's model keeps the flavor's model for another tier.
			under, _, has, err := s.fromFlavor(key)
			if err != nil {
				return Value{}, "", err
			}
			if has {
				v = mergeModels(under.(map[string]map[string]string), v.(map[string]map[string]string))
			}
		}
		return Value{V: v, Source: FromFile}, from, nil
	}
	v, flavor, ok, err := s.fromFlavor(key)
	if err != nil {
		return Value{}, "", err
	}
	if ok {
		return Value{V: v, Source: "flavor " + flavor, Unknown: s.unknownOf(key)}, "the flavor " + flavor, nil
	}
	return Value{V: key.Default, Source: FromBuiltIn}, builtInFrom, nil
}

// mergeModels returns the models of under with each model of over in its place.
func mergeModels(under, over map[string]map[string]string) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, models := range []map[string]map[string]string{under, over} {
		for harness, tiers := range models {
			if out[harness] == nil {
				out[harness] = map[string]string{}
			}
			for tier, model := range tiers {
				out[harness][tier] = model
			}
		}
	}
	return out
}

// fromVariable returns the value that the key's variables give, with the name of the one that gave it. The
// first variable that is set wins. A variable that is set and empty counts as not set, unless its row says
// that empty is a value.
func (s *Settings) fromVariable(key Key) (v any, name string, ok bool, err error) {
	if s.env.Lookup == nil {
		return nil, "", false, nil
	}
	for _, variable := range key.Vars {
		raw, set := s.env.Lookup(variable.Name)
		if !set || (raw == "" && !variable.EmptyIsValue) {
			continue
		}
		var parsed any
		if variable.parse != nil {
			parsed, err = variable.parse(variable.Name, raw)
		} else {
			parsed, err = fromText(key, []string{raw})
		}
		if err == nil {
			parsed, err = s.checked(key, parsed)
		}
		if err != nil {
			invalid := &Invalid{Key: key.Path, From: "the variable " + variable.Name, Reason: err.Error()}
			if script, isScript := err.(*scriptMessage); isScript {
				invalid.script = script.msg
			}
			return nil, "", false, invalid
		}
		return parsed, variable.Name, true, nil
	}
	return nil, "", false, nil
}

// checked puts a value into the form that is kept and applies the row's check.
func (s *Settings) checked(key Key, v any) (any, error) {
	if key.normalize != nil {
		v = key.normalize(v)
	}
	if key.check != nil {
		if err := key.check(s.world, v); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// checkOrder holds the pairs of the below table: the first key's value MUST be below the second's. The other
// key's value comes from lookup, and not from Resolve, so that the two keys do not check each other for ever.
func (s *Settings) checkOrder(key Key, v any, from string) error {
	for _, pair := range below {
		var other string
		switch key.Path {
		case pair[0]:
			other = pair[1]
		case pair[1]:
			other = pair[0]
		default:
			continue
		}
		otherKey, _ := Find(other)
		otherValue, otherFrom, err := s.lookup(otherKey)
		if err != nil {
			return err
		}
		low, high := v.(int), otherValue.V.(int)
		if key.Path == pair[1] {
			low, high = high, low
		}
		if low >= high {
			// The key to mend is the one that somebody set. When this key has its built-in value and the other
			// one does not, the other one is named, with where its value came from.
			blamed, blamedFrom := key.Path, from
			if from == builtInFrom && otherFrom != builtInFrom {
				blamed, blamedFrom = other, otherFrom
			}
			return &Invalid{Key: blamed, From: blamedFrom,
				Reason: fmt.Sprintf("%s (%d) must be below %s (%d)", pair[0], low, pair[1], high)}
		}
	}
	return nil
}

// fromText reads a value from words, as `gadfly settings set` and a plain variable give it.
func fromText(key Key, words []string) (any, error) {
	if key.Kind == List {
		return nonEmpty(words), nil
	}
	if len(words) != 1 {
		return nil, fmt.Errorf("takes one value, and got %d", len(words))
	}
	word := words[0]
	switch key.Kind {
	case Text:
		return word, nil
	case Whole:
		n, err := strconv.Atoi(word)
		if err != nil {
			return nil, fmt.Errorf("%q is not a whole number", word)
		}
		return n, nil
	case Number:
		n, err := strconv.ParseFloat(word, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, fmt.Errorf("%q is not a number", word)
		}
		return n, nil
	case Bool:
		switch word {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		return nil, fmt.Errorf("%q is not true or false", word)
	}
	return nil, fmt.Errorf("is set one value at a time, as %s.<harness>.<tier>", key.Path)
}

// fromJSON reads a value as the settings file or a flavor's defaults hold it.
func fromJSON(key Key, raw any) (any, error) {
	wrong := fmt.Errorf("must be a %s", key.Kind)
	switch key.Kind {
	case Text:
		if s, ok := raw.(string); ok {
			return s, nil
		}
	case Bool:
		if b, ok := raw.(bool); ok {
			return b, nil
		}
	case Whole:
		if n, ok := number(raw); ok && n == math.Trunc(n) && math.Abs(n) < 1<<53 {
			return int(n), nil
		}
	case Number:
		if n, ok := number(raw); ok {
			return n, nil
		}
	case List:
		items, ok := raw.([]any)
		if !ok {
			return nil, wrong
		}
		out := []string{}
		for _, item := range items {
			s, ok := item.(string)
			if !ok {
				return nil, wrong
			}
			out = append(out, s)
		}
		// An empty item is dropped from every source, as the scripts drop it from a variable.
		return nonEmpty(out), nil
	case Models:
		harnesses, ok := raw.(map[string]any)
		if !ok {
			return nil, wrong
		}
		out := map[string]map[string]string{}
		for harness, value := range harnesses {
			tiers, ok := value.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("the member %s must be an object of tier and model", harness)
			}
			out[harness] = map[string]string{}
			for tier, model := range tiers {
				s, ok := model.(string)
				if !ok {
					return nil, fmt.Errorf("the model for %s.%s must be text", harness, tier)
				}
				out[harness][tier] = s
			}
		}
		return out, nil
	}
	return nil, wrong
}

// number reads a JSON number, whichever way the decoder gave it.
func number(raw any) (float64, bool) {
	switch n := raw.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	case int:
		return float64(n), true
	}
	return 0, false
}

// Variable returns the name of the variable that gives a key its value, when one does. While it stays set, the
// file's value for that key has no effect.
func (s *Settings) Variable(path string) (name string, ok bool) {
	key, found := Find(path)
	if !found {
		return "", false
	}
	_, name, ok, err := s.fromVariable(key)
	if err != nil {
		var invalid *Invalid
		if errors.As(err, &invalid) {
			return strings.TrimPrefix(invalid.From, "the variable "), true
		}
		return "", false
	}
	return name, ok
}

// Text returns the value of a text key, or no text for a key that has no value.
func (s *Settings) Text(path string) (string, error) {
	v, err := s.Resolve(path)
	if err != nil {
		return "", err
	}
	text, _ := v.V.(string)
	return text, nil
}

// Int returns the value of a whole-number key.
func (s *Settings) Int(path string) (int, error) {
	v, err := s.Resolve(path)
	if err != nil {
		return 0, err
	}
	n, ok := v.V.(int)
	if !ok {
		return 0, fmt.Errorf("the setting %s is not a whole number", path)
	}
	return n, nil
}

// Bool returns the value of a key that is true or false.
func (s *Settings) Bool(path string) (bool, error) {
	v, err := s.Resolve(path)
	if err != nil {
		return false, err
	}
	b, ok := v.V.(bool)
	if !ok {
		return false, fmt.Errorf("the setting %s is not true or false", path)
	}
	return b, nil
}

// List returns the value of a list key. has is false for a key that has no value, which for some keys means
// something other than an empty list.
func (s *Settings) List(path string) (items []string, has bool, err error) {
	v, err := s.Resolve(path)
	if err != nil {
		return nil, false, err
	}
	items, _ = v.V.([]string)
	return items, items != nil, nil
}

// Own returns a key's value as its own row checks it, without the order that it is held in with another key.
// It is for showing a key that Resolve refuses because of the other key's value.
func (s *Settings) Own(path string) (Value, error) {
	key, ok := Find(path)
	if !ok {
		return Value{}, fmt.Errorf("%s is not a setting", path)
	}
	value, _, err := s.lookup(key)
	return value, err
}

// InFile reports whether the settings file gives a key of the table a value.
func (s *Settings) InFile(path string) bool {
	_, ok := s.file[path]
	return ok
}

// Format prints a value for a person: text as it is, a list or an object as JSON, and - for no value.
func Format(v any) string {
	switch t := v.(type) {
	case nil:
		return "-"
	case []string:
		if t == nil {
			return "-"
		}
	case map[string]map[string]string:
		if t == nil {
			return "-"
		}
	case string:
		if t == "" {
			return `""`
		}
		return t
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
