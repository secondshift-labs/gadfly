package settings

import (
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Kind is the type of a key's value.
type Kind int

// The kinds, with the Go type that holds a value of each.
const (
	Text   Kind = iota // string
	List               // []string
	Whole              // int
	Number             // float64, which can be a fraction
	Bool               // bool
	Models             // map[string]map[string]string: harness, then tier, then model
)

func (k Kind) String() string {
	return [...]string{"text", "list of text", "whole number", "number", "true or false", "object"}[k]
}

// Var is an environment variable that gives a key its value.
type Var struct {
	Name string
	// EmptyIsValue says that the variable, when it is set and empty, gives a value. For every other variable,
	// set and empty counts as not set. Each keeps the meaning that the script gives it.
	EmptyIsValue bool
	// parse reads the variable's text. Nil means the reading of the key's kind.
	parse func(name, raw string) (any, error)
}

// Key is one row of the settings table.
type Key struct {
	// Path is the key's name: names joined by dots.
	Path string
	Kind Kind
	// Help says in one sentence what the key is for.
	Help string
	// Choices lists every value that the key takes, for a key that takes only named ones. A list key takes
	// any of them, and a text key takes one.
	Choices []string
	// Vars lists the variables that give the value, in the order that they are tried.
	Vars []Var
	// Default is the built-in value. Nil means that the key has none.
	Default any
	// NoFlavor says that a flavor's defaults cannot set the key.
	NoFlavor bool
	// Folder says that the value names a folder, or that each item of a list does.
	Folder bool
	// Moved names the key that orca-bots reads in its own settings file, for a key of the Orca bot that moved
	// there. No gadfly command reads such a key, and `gadfly settings set` refuses it. `gadfly settings` still
	// shows it with its source, so that a flavor's default for it reaches orca-bots.
	Moved string
	// strictest is, for a text key with named values, the value that stands for a word of a flavor which
	// this release does not know. A flavor that asks for a word of a later release, or for a word with a
	// typing mistake, then gets the value that asks the most, and never a weaker one than it meant.
	strictest string
	// normalize changes a value into the form that is kept, before the check.
	normalize func(v any) any
	// check returns what is wrong with a value, or nil.
	check func(w world, v any) error
}

// world is what a check can ask about the machine.
type world struct {
	home  string
	isDir func(path string) bool
}

// The values that a list or a text key takes, where the table names them.
var (
	Harnesses = []string{"claude", "codex", "pi"}
	// LensHarnesses and LensTiers are the two names of a model's path, lensModels.<harness>.<tier>.
	LensHarnesses = []string{"claude", "pi"}
	LensTiers     = []string{"default", "second-opinion"}
	syncOn        = []string{"precheck", "sweep", "review"}
	onOff         = []string{"on", "off"}
	attestations  = []string{"when-present", "required"}
)

var (
	// orgLogin is the login pattern of the queue script.
	orgLogin   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)
	release    = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)
	cronField  = regexp.MustCompile(`^[0-9A-Za-z*,/-]+$`)
	spaceComma = regexp.MustCompile(`[\s,]+`)
	// qualifier is one qualifier of GitHub's search, as name:value. The value is one word, or a text in
	// double quotes. It has no dash before it, no space outside quotes and no parenthesis, so it cannot be
	// more than one qualifier and cannot hold an OR.
	//
	// It holds no backslash anywhere. GitHub's search reads \" as a quote that does not end the text, so a
	// value that ended in a backslash would leave its quote open, and the next item's quote would close it:
	// what stood between the two items' quotes would then be read as qualifiers of its own, an org: among
	// them. It holds no separator and no control character of Unicode either, inside quotes or out, apart
	// from the plain space inside quotes.
	//
	// It holds no comma. GitHub reads label:a,b as either label, and leaving that out is the same as leaving
	// out each one, so two items say it. The editor of the settings takes a list as items with commas
	// between them, and an item with a comma could be set from the command line and never saved there.
	qualifier = regexp.MustCompile(`^[a-z][a-z-]*:("[^",\\\pC\p{Zl}\p{Zp}]+"|[^\s",()\\\pC\pZ]+)$`)
)

// qualifierForm says what a search qualifier looks like, for the message of one that is refused.
const qualifierForm = "one search qualifier such as author:app/renovate or label:\"autorelease: pending\", with no dash before it and no comma in it"

// Qualifier reports, as an error, that a text is not one search qualifier in the form that the setting
// queue.exclude takes. A caller that takes a qualifier from somewhere else, such as a flag, checks it here.
func Qualifier(text string) error {
	return matches(qualifier, qualifierForm)(world{}, text)
}

// Keys is the table of settings, and the one definition of them. The Settings table of docs/install.md holds
// the same keys, and a test compares the two.
var Keys = []Key{
	{Path: "flavor", Kind: Text, NoFlavor: true, Folder: true, check: flavorCheck,
		Vars: []Var{{Name: "GADFLY_FLAVOR", EmptyIsValue: true}, {Name: "GADFLY_OVERLAY", EmptyIsValue: true}}},
	{Path: "cloneRoots", Kind: List,
		Vars: []Var{{Name: "GADFLY_CLONE_ROOT", EmptyIsValue: true, parse: splitOn(":")}, {Name: "REVIEW_BATCH_CLONE_ROOT", parse: splitOn(":")}}},
	{Path: "orgs", Kind: List, check: each(matches(orgLogin, "letters, digits and dashes only")),
		Vars: []Var{{Name: "GITHUB_ORGS", parse: orgsVariable}}},
	{Path: "lensModels", Kind: Models, check: modelsCheck},

	{Path: "queue.exclude", Kind: List, Default: []string{"author:app/dependabot"}, check: each(matches(qualifier, qualifierForm))},

	{Path: "batch.max", Kind: Whole, Default: 4, check: atLeast(1)},
	{Path: "batch.reviewCommand", Kind: Text, Default: "/gadfly:gadfly-review-pr", check: notEmpty,
		Vars: []Var{{Name: "REVIEW_BATCH_REVIEW_CMD"}}},
	{Path: "batch.loupeCommands", Kind: List, Default: []string{"/gadfly:gadfly-review-pr", "/gadfly-review-pr"},
		Vars: []Var{{Name: "REVIEW_BATCH_LOUPE_CMDS", EmptyIsValue: true, parse: commaList}}},
	{Path: "batch.ticketProjects", Kind: List, normalize: upper,
		Vars: []Var{{Name: "REVIEW_BATCH_TICKET_PROJECTS", parse: spaceCommaList}}},
	seconds("batch.confirmSeconds", 600, "REVIEW_BATCH_CONFIRM_S"),
	seconds("batch.orcaSeconds", 60, "REVIEW_BATCH_ORCA_TIMEOUT_S"),
	seconds("batch.closeGraceSeconds", 60, "REVIEW_BATCH_CLOSE_GRACE_S"),
	seconds("batch.closeDeadlineSeconds", 1800, "REVIEW_BATCH_CLOSE_DEADLINE_S"),
	seconds("batch.startGraceSeconds", 180, ""),
	seconds("batch.deadlineSeconds", 3600, ""),
	seconds("batch.cleanupIdleSeconds", 3600, ""),
	seconds("batch.limitHoldSeconds", 18000, ""),

	{Path: "sweep.checkSeconds", Kind: Whole, Default: 45, check: atLeast(1)},
	{Path: "sweep.checkParallel", Kind: Whole, Default: 6, check: between(1, 16)},
	{Path: "sweep.checkChangedOnly", Kind: Bool, Default: false},
	{Path: "sweep.checkLightQuery", Kind: Bool, Default: false},

	{Path: "bot.name", Kind: Text, Default: "Gadfly Reviewer", check: notEmpty, Moved: "gadfly-review.name"},
	{Path: "bot.project", Kind: Text, Default: "code-reviews", check: notEmpty, Moved: "gadfly-review.project"},
	// The Orca bot's settings. orca-bots reads them, under gadfly-review., and takes a flavor's defaults for
	// them from `gadfly settings --format json`. No gadfly command reads them. gadfly reads neither folder,
	// so a flavor's folder that this machine lacks does not stop that command.
	{Path: "bot.projectFolder", Kind: Text, Default: "~/orca/projects", Folder: true, Moved: "gadfly-review.projectFolder"},
	{Path: "bot.sweepName", Kind: Text, Default: "gadfly review sweep", check: notEmpty, Moved: "gadfly-review.sweepName"},
	{Path: "bot.dailyName", Kind: Text, Default: "gadfly daily update", check: notEmpty, Moved: "gadfly-review.dailyName"},
	{Path: "bot.sweepSchedule", Kind: Text, Default: "0 9-17 * * 1-5", check: cron, Moved: "gadfly-review.sweepSchedule"},
	{Path: "bot.dailySchedule", Kind: Text, Default: "30 8 * * 1-5", check: cron, Moved: "gadfly-review.dailySchedule"},
	// Orca takes a precheck's time limit from 1 to 600 seconds, and refuses any other.
	{Path: "bot.precheckSeconds", Kind: Whole, Default: 60, check: between(1, 600), Moved: "gadfly-review.precheckSeconds"},
	{Path: "bot.precheckPath", Kind: List, Folder: true, Moved: "gadfly-review.precheckPath"},
	{Path: "bot.statusRuns", Kind: Whole, Default: 50, check: atLeast(1), Moved: "gadfly-review.statusRuns"},

	{Path: "update.version", Kind: Text, NoFlavor: true, check: matches(release, "X.Y.Z, with or without a leading v")},
	{Path: "update.auto", Kind: Bool, Default: true},
	{Path: "update.notice", Kind: Bool, Default: true},
	{Path: "update.noticeHours", Kind: Whole, Default: 24, check: atLeast(1)},
	{Path: "update.noticeSeconds", Kind: Whole, Default: 2, check: atLeast(1)},
	{Path: "update.lockWaitSeconds", Kind: Whole, Default: 60, check: atLeast(0)},
	{Path: "update.checkSeconds", Kind: Whole, Default: 45, check: atLeast(1)},
	{Path: "update.harnesses", Kind: List, Choices: Harnesses, check: each(oneOf(Harnesses...))},
	{Path: "update.attestation", Kind: Text, Default: "when-present", Choices: attestations, strictest: "required", check: oneOf(attestations...)},

	{Path: "flavors.keepDays", Kind: Whole, Default: 7, check: atLeast(1)},

	{Path: "extensions.syncOn", Kind: List, Default: []string{"precheck"}, Choices: syncOn, check: each(oneOf(syncOn...))},
	{Path: "extensions.reviewMaxAgeHours", Kind: Whole, Default: 24, check: atLeast(1)},
	{Path: "extensions.syncWarnDays", Kind: Whole, Default: 7, check: atLeast(1)},
	{Path: "extensions.describeSeconds", Kind: Whole, Default: 5, check: atLeast(1)},
	{Path: "extensions.checksSeconds", Kind: Whole, Default: 30, check: atLeast(1)},
	{Path: "extensions.flavorSeconds", Kind: Whole, Default: 120, check: atLeast(1)},

	{Path: "hooks.prNudge", Kind: Bool, Default: false},

	// Last, so that the listing's first lines stay as the guide of gadfly-cli shows them.
	{Path: "riskRulesDir", Kind: Text, Default: "docs/policy", check: repoFolder},
	// A word that this release does not know keeps the verdict on: a review that reports less risk is weaker.
	{Path: "risk.verdict", Kind: Text, Default: "on", Choices: onOff, strictest: "on", check: oneOf(onOff...)},
}

// help says in one sentence what each key is for. `gadfly settings edit` shows it.
var help = map[string]string{
	"flavor":                       "The flavor that reviews use on top of the default one: a folder, or extension:<name>.",
	"cloneRoots":                   "The folders that hold local clones of the repositories under review.",
	"orgs":                         "The organizations whose pull requests the queue searches.",
	"lensModels":                   "The model that a lens tier runs on, for each harness.",
	"riskRulesDir":                 "The folder, from a reviewed repository's root, that holds its risk rules.",
	"risk.verdict":                 "Whether a review gives the change a risk verdict.",
	"queue.exclude":                "Search qualifiers for pull requests that the queue leaves out, each with no dash before it.",
	"batch.max":                    "How many reviews a batch runs at once.",
	"batch.reviewCommand":          "The command that each review agent is started with.",
	"batch.loupeCommands":          "The review commands that write loupe runs.",
	"batch.ticketProjects":         "Ticket prefixes, such as ABC, that count as real tickets when pull requests are grouped.",
	"batch.confirmSeconds":         "How long a launch waits for each agent to take up its prompt.",
	"batch.orcaSeconds":            "How long one call to Orca may take.",
	"batch.closeGraceSeconds":      "How long a finished review's tab stays open before it is closed.",
	"batch.closeDeadlineSeconds":   "How long the closer waits for an agent's turn to end before it gives up.",
	"batch.startGraceSeconds":      "How long an agent may take to start work before its launch counts as failed.",
	"batch.deadlineSeconds":        "How long a wave of reviews may run before the batch stops waiting for it.",
	"batch.cleanupIdleSeconds":     "How long a subagent's leftover tree must sit untouched before the sweep removes it.",
	"batch.limitHoldSeconds":       "How long the sweep holds off after a usage limit that names no reset time.",
	"sweep.checkSeconds":           "When the hourly precheck gives up and lets the sweep run.",
	"sweep.checkParallel":          "How many pull requests the precheck looks up at once.",
	"sweep.checkChangedOnly":       "Whether the precheck first asks GitHub if anything changed since the last sweep.",
	"sweep.checkLightQuery":        "Whether the precheck reads the queue with a smaller query.",
	"bot.name":                     "For orca-bots, which reads it from a flavor: the name of the Orca bot that runs the sweep.",
	"bot.project":                  "For orca-bots, which reads it from a flavor: the Orca project that the reviews' worktrees nest under.",
	"bot.projectFolder":            "For orca-bots, which reads it from a flavor: the folder in which that Orca project is created.",
	"bot.sweepName":                "For orca-bots, which reads it from a flavor: the name of the automation that runs the sweep.",
	"bot.dailyName":                "For orca-bots, which reads it from a flavor: the name of the automation that runs the daily update.",
	"bot.sweepSchedule":            "For orca-bots, which reads it from a flavor: when the sweep runs, as five cron fields.",
	"bot.dailySchedule":            "For orca-bots, which reads it from a flavor: when the daily update runs, as five cron fields.",
	"bot.precheckSeconds":          "For orca-bots, which reads it from a flavor: the time that Orca gives a precheck before it stops it.",
	"bot.precheckPath":             "For orca-bots, which reads it from a flavor: the folders where a precheck looks for programs, after its own PATH.",
	"bot.statusRuns":               "For orca-bots, which reads it from a flavor: how many past runs the bot's status counts.",
	"update.version":               "A release to hold this machine at.",
	"update.auto":                  "Whether a command installs a newer release in the background.",
	"update.notice":                "Whether a command says that a newer release exists.",
	"update.noticeHours":           "How often a command looks for a newer release.",
	"update.noticeSeconds":         "How long that look may take.",
	"update.lockWaitSeconds":       "How long an update waits for a running sweep to finish.",
	"update.checkSeconds":          "When the daily precheck gives up and lets the update run.",
	"update.harnesses":             "The harnesses whose gadfly plugin an update installs.",
	"update.attestation":           "Whether an update needs the release to carry an attestation.",
	"flavors.keepDays":             "How long a resolved flavor folder is kept after its last use.",
	"extensions.syncOn":            "When an extension's flavor is refreshed.",
	"extensions.reviewMaxAgeHours": "How old an extension's flavor may be before a review refreshes it.",
	"extensions.syncWarnDays":      "How old an extension's flavor may be before doctor says so.",
	"extensions.describeSeconds":   "How long an extension's describe call may take.",
	"extensions.checksSeconds":     "How long an extension's checks call may take.",
	"extensions.flavorSeconds":     "How long an extension's flavor call may take.",
	"hooks.prNudge":                "Whether Claude Code asks for a review of a branch before the first pull request from it.",
}

func init() {
	for i := range Keys {
		Keys[i].Help = help[Keys[i].Path]
	}
}

// Find returns the row for a key's path.
func Find(path string) (Key, bool) {
	i := slices.IndexFunc(Keys, func(k Key) bool { return k.Path == path })
	if i < 0 {
		return Key{}, false
	}
	return Keys[i], true
}

// absolute turns a folder that is given from the working folder into its full path, for a value that is about
// to be written to the file: the file is read from every folder, and the working folder of that moment would
// give the value another meaning. A value that starts with ~, an extension's name and no value stay as they are.
func absolute(key Key, v any) any {
	if !key.Folder {
		return v
	}
	one := func(s string) string {
		if s == "" || filepath.IsAbs(s) || strings.HasPrefix(s, "~") || strings.HasPrefix(s, "extension:") {
			return s
		}
		if abs, err := filepath.Abs(s); err == nil {
			return abs
		}
		return s
	}
	switch t := v.(type) {
	case string:
		return one(t)
	case []string:
		out := make([]string, len(t))
		for i, item := range t {
			out[i] = one(item)
		}
		return out
	}
	return v
}

// seconds makes the row of a time limit that the batch script has: a number above 0, which can be a fraction.
func seconds(path string, def float64, variable string) Key {
	k := Key{Path: path, Kind: Number, Default: def, check: positive}
	if variable != "" {
		k.Vars = []Var{{Name: variable, parse: scriptSeconds}}
	}
	return k
}

// scriptSeconds reads a seconds variable as the batch script does, and keeps the script's own message.
func scriptSeconds(name, raw string) (any, error) {
	n, ok := jsNumber(raw)
	if !ok || math.IsInf(n, 0) || n <= 0 {
		return nil, &scriptMessage{fmt.Sprintf("%s=%s is not a positive number of seconds", name, raw)}
	}
	return n, nil
}

var (
	jsDecimal = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)
	jsInteger = regexp.MustCompile(`^0([xX][0-9a-fA-F]+|[oO][0-7]+|[bB][01]+)$`)
)

// jsNumber reads text as JavaScript's Number does, for the forms that a seconds variable can take: a decimal
// number, or a whole number with a 0x, 0o or 0b prefix and no sign. The script reads its variables that way.
// Go's own reading differs: it takes 1_000 and a hexadecimal fraction, and refuses 0x10.
func jsNumber(raw string) (float64, bool) {
	text := strings.TrimSpace(raw)
	switch {
	case jsDecimal.MatchString(text):
		n, err := strconv.ParseFloat(text, 64)
		return n, err == nil
	case jsInteger.MatchString(text):
		n, err := strconv.ParseUint(text, 0, 64)
		return float64(n), err == nil
	case text == "Infinity" || text == "+Infinity":
		return math.Inf(1), true
	}
	return 0, false
}

// scriptMessage is an error whose text is a script's own message, which is printed as it is.
type scriptMessage struct{ msg string }

func (e *scriptMessage) Error() string { return e.msg }

func splitOn(sep string) func(string, string) (any, error) {
	return func(_, raw string) (any, error) { return nonEmpty(strings.Split(raw, sep)), nil }
}

// orgsVariable reads GITHUB_ORGS as the queue script does: logins with spaces between them. The list is the
// boundary of what the queue searches, so a value that yields no login is refused, with the script's message,
// and never read as an empty list that would win over the file.
func orgsVariable(name, raw string) (any, error) {
	// The script splits as bash does, on the space, the tab and the newline. Any other whitespace stays in
	// its login, which then fails the check of a login, as it does in the script.
	logins := nonEmpty(strings.FieldsFunc(raw, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }))
	if len(logins) == 0 {
		return nil, &scriptMessage{"$" + name + " is set but yields no org login — give a space-separated list of org logins"}
	}
	return logins, nil
}

func commaList(_, raw string) (any, error) {
	parts := strings.Split(raw, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return nonEmpty(parts), nil
}

func spaceCommaList(_, raw string) (any, error) { return nonEmpty(spaceComma.Split(raw, -1)), nil }

// nonEmpty drops the empty items, and never returns nil: a list with no item is a value.
func nonEmpty(items []string) []string {
	out := []string{}
	for _, item := range items {
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func upper(v any) any {
	items := slices.Clone(v.([]string))
	for i := range items {
		items[i] = strings.ToUpper(items[i])
	}
	return items
}

func atLeast(n int) func(world, any) error {
	return func(_ world, v any) error {
		if v.(int) < n {
			return fmt.Errorf("must be at least %d", n)
		}
		return nil
	}
}

func between(lo, hi int) func(world, any) error {
	return func(_ world, v any) error {
		if n := v.(int); n < lo || n > hi {
			return fmt.Errorf("must be from %d to %d", lo, hi)
		}
		return nil
	}
}

func positive(_ world, v any) error {
	if v.(float64) <= 0 {
		return fmt.Errorf("must be above 0")
	}
	return nil
}

func notEmpty(_ world, v any) error {
	if v.(string) == "" {
		return fmt.Errorf("must not be empty")
	}
	return nil
}

func oneOf(allowed ...string) func(world, any) error {
	return func(_ world, v any) error {
		if !slices.Contains(allowed, v.(string)) {
			return fmt.Errorf("%q is not one of %s", v, strings.Join(allowed, ", "))
		}
		return nil
	}
}

func matches(re *regexp.Regexp, form string) func(world, any) error {
	return func(_ world, v any) error {
		if !re.MatchString(v.(string)) {
			return fmt.Errorf("%q is not %s", v, form)
		}
		return nil
	}
}

// each applies a check of one text to every item of a list.
func each(check func(world, any) error) func(world, any) error {
	return func(w world, v any) error {
		for _, item := range v.([]string) {
			if err := check(w, item); err != nil {
				return err
			}
		}
		return nil
	}
}

func folder(w world, v any) error {
	if path := ExpandHome(v.(string), w.home); !w.isDir(path) {
		return fmt.Errorf("%q is not a folder", v)
	}
	return nil
}

// repoFolder takes a folder of the reviewed repository, from its root. A review reads the repository's risk
// rules from there, so the value cannot name a place outside the repository.
func repoFolder(_ world, v any) error {
	text := v.(string)
	if text == "" || strings.HasPrefix(text, "~") || strings.Contains(text, `\`) {
		return fmt.Errorf("%q is not a folder from the repository's root, such as docs/policy", v)
	}
	for _, part := range strings.Split(text, "/") {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("%q is not a folder from the repository's root, such as docs/policy", v)
		}
	}
	return nil
}

// cron accepts five fields. Orca reads the schedule, and this only catches a value of the wrong shape.
func cron(_ world, v any) error {
	parts := strings.Fields(v.(string))
	if len(parts) != 5 {
		return fmt.Errorf("%q is not five cron fields", v)
	}
	for _, p := range parts {
		if !cronField.MatchString(p) {
			return fmt.Errorf("%q is not five cron fields", v)
		}
	}
	return nil
}

// flavorCheck accepts no flavor, a folder that exists, or an extension's name.
func flavorCheck(w world, v any) error {
	s := v.(string)
	if s == "" {
		return nil
	}
	if name, ok := strings.CutPrefix(s, "extension:"); ok {
		if name == "" {
			return fmt.Errorf("%q names no extension", s)
		}
		return nil
	}
	return folder(w, v)
}

func modelsCheck(_ world, v any) error {
	for harness, tiers := range v.(map[string]map[string]string) {
		if !slices.Contains(LensHarnesses, harness) {
			return fmt.Errorf("the harness %q is not one of %s", harness, strings.Join(LensHarnesses, ", "))
		}
		for tier, model := range tiers {
			if !slices.Contains(LensTiers, tier) {
				return fmt.Errorf("the tier %q is not one of %s", tier, strings.Join(LensTiers, ", "))
			}
			if model == "" {
				return fmt.Errorf("the model for %s.%s is empty", harness, tier)
			}
		}
	}
	return nil
}
