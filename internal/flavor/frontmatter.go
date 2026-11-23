package flavor

import (
	"regexp"
	"strings"
)

// The top of a markdown file: the lines between a first line of three dashes and the next such line. It is
// read as scripts/check_package.py reads it, for the plain lines of `key: value`, so that the binary and the
// package check give one value for a key. The flavor code reads six keys: name, supports and parent of a
// flavor's top file, and replaces, replaces-sha256 and replaces-version of an override. It never reads
// `when` or `applies-to`, which a skill judges.

var (
	frontmatterBlock = regexp.MustCompile(`(?s)\A---\n(.*?)\n---\n`)
	frontmatterLine  = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*):\s*(.*)`)
)

// unreadable says why a file's frontmatter cannot be read though the file starts with one: it has a
// byte-order mark before its first line, a line ending that is no plain line break, or no closing line of
// three dashes. The reader takes plain line breaks alone, as the package check's does. Such a file would
// otherwise pass for one with no frontmatter, and `keep` would put a second block in front of the first.
// One line ending of the other kind is enough: a closing line that ends in a carriage return is no closing
// line, and the reader would go on to the next line of three dashes in the file's text. It returns no text
// for a file that the reader can read, and for one that starts with no line of three dashes.
func unreadable(text string) string {
	const windows = "has a Windows line ending in its frontmatter, which the frontmatter cannot be read with: save the file with plain line breaks"
	switch {
	case strings.HasPrefix(text, "\ufeff"):
		return "starts with a byte-order mark, which the frontmatter cannot be read behind: save the file without one"
	case strings.HasPrefix(text, "---\r"):
		return windows
	case !strings.HasPrefix(text, "---\n"):
		return ""
	}
	block := frontmatterBlock.FindString(text)
	switch {
	case block == "":
		// The closing line may be there with a carriage return, which the rest of the text shows.
		if strings.Contains(text, "\r") {
			return windows
		}
		return "starts a frontmatter with a line of three dashes and never ends it with one, so the frontmatter cannot be read"
	case strings.Contains(block, "\r"):
		return windows
	}
	return ""
}

// frontmatter returns the plain keys of a file's frontmatter, each with its value: bare, or without the pair
// of quotes around it. has is false for a file with no frontmatter. A key whose value is a list or a block
// is left out, because no key that the flavor code reads has one.
func frontmatter(text string) (keys map[string]string, has bool) {
	m := frontmatterBlock.FindStringSubmatch(text)
	if m == nil {
		return nil, false
	}
	keys = map[string]string{}
	for _, line := range strings.Split(m[1], "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		parts := frontmatterLine.FindStringSubmatch(line)
		if parts == nil {
			continue
		}
		key, value := parts[1], strings.TrimSpace(parts[2])
		switch {
		case value == "", strings.HasPrefix(value, ">"), strings.HasPrefix(value, "[") && strings.Contains(value, "]"):
			// The start of a block, a folded text, or a list on one line.
			continue
		case len(value) >= 2 && value[0] == value[len(value)-1] && (value[0] == '"' || value[0] == '\''):
			value = value[1 : len(value)-1]
		}
		keys[key] = value
	}
	return keys, true
}

// setFrontmatter returns the text with the value of each named key replaced, and changes nothing else in
// it. A key that comes twice is replaced in each place: the reader takes the last line of a key, so a first
// line alone would leave the old value in effect. A key that the frontmatter lacks is added as its last
// line. ok is false for a text with no frontmatter.
func setFrontmatter(text string, values map[string]string) (out string, ok bool) {
	at := frontmatterBlock.FindStringSubmatchIndex(text)
	if at == nil {
		return text, false
	}
	lines := strings.Split(text[at[2]:at[3]], "\n")
	left := map[string]string{}
	for key, value := range values {
		left[key] = value
	}
	for i, line := range lines {
		parts := frontmatterLine.FindStringSubmatch(line)
		if parts == nil {
			continue
		}
		if value, named := values[parts[1]]; named {
			lines[i] = parts[1] + ": " + value
			delete(left, parts[1])
		}
	}
	// The keys that were not there, in the order that a record is written in.
	for _, key := range []string{"replaces", "replaces-sha256", "replaces-version"} {
		if value, missing := left[key]; missing {
			lines = append(lines, key+": "+value)
			delete(left, key)
		}
	}
	for key, value := range left {
		lines = append(lines, key+": "+value)
	}
	return text[:at[2]] + strings.Join(lines, "\n") + text[at[3]:], true
}
