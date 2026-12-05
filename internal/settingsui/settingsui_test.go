package settingsui

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/style"
)

// editor opens the editor's model on a home folder of its own, with a settings file that holds the text (none
// when the text is empty) and the variables. It has no color, so that a test reads plain text.
func editor(t *testing.T, file string, set map[string]string) *model {
	t.Helper()
	home := t.TempDir()
	env := settings.Env{Home: home, Lookup: func(name string) (string, bool) {
		v, ok := set[name]
		return v, ok
	}}
	if file != "" {
		path := settings.FilePath(env)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := newModel(env, style.Plain())
	if err != nil {
		t.Fatal(err)
	}
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 60})
	return m
}

// press sends keys to the editor. A name such as "enter" is one key, and any other text is typed rune by rune.
func press(m *model, keys ...string) {
	special := map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEscape, "up": tea.KeyUp, "down": tea.KeyDown,
		"end": tea.KeyEnd, "home": tea.KeyHome, "backspace": tea.KeyBackspace, "pgdown": tea.KeyPgDown, "space": tea.KeySpace}
	for _, key := range keys {
		if code, ok := special[key]; ok {
			msg := tea.KeyPressMsg{Code: code}
			if key == "space" {
				msg.Text = " "
			}
			m.Update(msg)
			continue
		}
		for _, r := range key {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
	}
}

// goTo opens the group of a key from the first menu and moves the selection to the key.
func goTo(t *testing.T, m *model, path string) {
	t.Helper()
	for range 4 {
		if m.screen == home && m.mode == browsing {
			break
		}
		press(m, "esc")
	}
	if m.screen != home || m.mode != browsing {
		t.Fatalf("escape did not lead back to the first menu: screen %d, mode %d", m.screen, m.mode)
	}
	g := groupOf(path)
	press(m, "home")
	for range g {
		press(m, "down")
	}
	press(m, "enter")
	for i, r := range m.menu[g].rows {
		if m.rows[r].path == path {
			for range i {
				press(m, "down")
			}
			return
		}
	}
	t.Fatalf("the editor has no row for %s", path)
}

func resolved(t *testing.T, m *model, path string) settings.Value {
	t.Helper()
	s, err := settings.Load(m.env)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Resolve(path)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func has(t *testing.T, view string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(view, want) {
			t.Errorf("the view lacks %q:\n%s", want, view)
		}
	}
}

func TestTheFirstMenuListsTheGroups(t *testing.T) {
	m := editor(t, `{"batch": {"max": 2}}`, map[string]string{"GITHUB_ORGS": "acme"})
	// One row for each key, and four for the models of the one object.
	if want := len(settings.Keys) - 1 + 4; len(m.rows) != want {
		t.Errorf("the editor has %d rows, want %d", len(m.rows), want)
	}
	// Every row is in one group, and no group is empty.
	total := 0
	for _, g := range m.menu {
		if len(g.rows) == 0 {
			t.Errorf("the group %s has no key", g.name)
		}
		total += len(g.rows)
	}
	if total != len(m.rows) {
		t.Errorf("the groups hold %d rows of %d", total, len(m.rows))
	}
	has(t, m.render(),
		"gadfly settings\n",
		"> ~/.config/gadfly/settings.json  (each change is saved at once)\n",
		"1 from the file | 1 from a variable | 48 built-in\n",
		"Settings\n↑↓ select, Enter open, / search every key, (q)uit\n",
		"▶ General      4 keys, 1 set\n",
		"  Lens models  4 keys\n",
		"  Queue        1 key\n",
		"  Batch        12 keys, 1 set\n",
		"  Flavors      1 key\n",
		"  The flavor, the folders that hold local clones, the organizations that the queue searches, and where a\n  repository keeps its risk rules.\n",
	)
	press(m, "down", "down", "down", "down")
	has(t, m.render(), "▶ Sweep ", "  When the hourly precheck gives up, and how it looks for work.\n")
}

func TestEnterOpensAGroupAndDescribesTheSelectedKey(t *testing.T) {
	m := editor(t, `{"batch": {"max": 2}}`, map[string]string{"GITHUB_ORGS": "acme"})
	goTo(t, m, "batch.max")
	has(t, m.render(),
		"Batch\n↑↓ select, Enter edit, (x) remove from the file, / search, ESC back, (q)uit\n",
		"▶ max                   2 ",
		"file\n",
		"  reviewCommand         /gadfly:gadfly-review-pr ",
		"  How many reviews a batch runs at once.\n",
		"  a whole number, default: 4\n",
	)
	// A variable that wins over the file is named under the key.
	goTo(t, m, "orgs")
	has(t, m.render(),
		`▶ orgs          ["acme"]`,
		"variable\n",
		"  a list, default: -, variable: GITHUB_ORGS\n",
		"  the variable GITHUB_ORGS is set and wins over the file\n",
	)
	// Escape goes back to the first menu, with the group still selected.
	press(m, "esc")
	if m.screen != home || m.menu[m.cursor[home]].name != "General" {
		t.Errorf("after escape: screen %d, group %s", m.screen, m.menu[m.cursor[home]].name)
	}
}

func TestEnterEditsAKeyAndWritesTheFile(t *testing.T) {
	m := editor(t, "", nil)
	goTo(t, m, "batch.max")
	press(m, "enter")
	if m.mode != typing || m.input.Value() != "4" {
		t.Fatalf("mode %d, the input starts with %q, want the present value", m.mode, m.input.Value())
	}
	// With no color there is no reverse video for a cursor, so a caret marks where the next letter goes.
	has(t, m.render(), "type the value, Enter save, ESC cancel\n", "  new value: 4▏\n")
	if strings.Contains(m.render(), "\x1b") {
		t.Errorf("with color off the view has an escape sequence:\n%q", m.render())
	}
	press(m, "backspace", "7", "enter")
	if m.mode != browsing {
		t.Fatal("the editor is still typing after a value that the settings took")
	}
	if got := resolved(t, m, "batch.max"); got != (settings.Value{V: 7, Source: "file"}) {
		t.Errorf("batch.max = %+v", got)
	}
	has(t, m.render(), "▶ max                   7 ", "  saved batch.max\n", "1 from the file | 0 from a variable | 49 built-in\n")
}

func TestAValueThatFailsItsCheckIsRefusedAndTheEditStaysOpen(t *testing.T) {
	m := editor(t, "", nil)
	goTo(t, m, "batch.max")
	press(m, "enter", "backspace", "0", "enter")
	if m.mode != typing {
		t.Fatal("the edit closed on a value that fails its check")
	}
	has(t, m.render(), "  the value for batch.max is not valid: must be at least 1\n")
	if _, err := os.Stat(settings.FilePath(m.env)); err == nil {
		t.Error("a refused value created the file")
	}
	// Escape leaves the edit, and the value stays as it was.
	press(m, "esc")
	if m.mode != browsing || m.note != "" || m.screen != keys {
		t.Errorf("after esc: mode %d, note %q, screen %d", m.mode, m.note, m.screen)
	}
	if got := resolved(t, m, "batch.max"); got.V != 4 {
		t.Errorf("batch.max = %+v", got)
	}
}

func TestAListIsTypedAsItemsWithCommas(t *testing.T) {
	m := editor(t, `{"orgs": ["one", "two"]}`, nil)
	goTo(t, m, "orgs")
	press(m, "enter")
	if m.input.Value() != "one, two" {
		t.Fatalf("the input starts with %q", m.input.Value())
	}
	has(t, m.render(), "type the items with commas between them, Enter save, ESC cancel\n")
	press(m, ", three ,", "enter")
	if got := resolved(t, m, "orgs"); !reflect.DeepEqual(got.V, []string{"one", "two", "three"}) {
		t.Errorf("orgs = %v", got.V)
	}
	// No text gives an empty list.
	press(m, "enter")
	for range len("one, two, three") {
		press(m, "backspace")
	}
	press(m, "enter")
	if got := resolved(t, m, "orgs"); !reflect.DeepEqual(got, settings.Value{V: []string{}, Source: "file"}) {
		t.Errorf("orgs = %+v, want an empty list from the file", got)
	}
	if got := splitItems(" a ,, b,"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("splitItems = %q", got)
	}
}

func TestEnterFlipsATrueOrFalseKey(t *testing.T) {
	m := editor(t, "", nil)
	goTo(t, m, "update.notice")
	press(m, "enter")
	if m.mode != browsing {
		t.Error("a true-or-false key opened an input")
	}
	if got := resolved(t, m, "update.notice"); got != (settings.Value{V: false, Source: "file"}) {
		t.Errorf("update.notice = %+v", got)
	}
	press(m, "space")
	if got := resolved(t, m, "update.notice"); got.V != true {
		t.Errorf("update.notice after a second flip = %+v", got)
	}
}

func TestAKeyWithNamedValuesOpensAListToPickFrom(t *testing.T) {
	m := editor(t, "", nil)
	goTo(t, m, "update.attestation")
	has(t, m.render(), "  one of when-present, required, default: when-present\n")
	press(m, "enter")
	if m.mode != picking || m.choice != 0 {
		t.Fatalf("mode %d, choice %d, want the list with the present value selected", m.mode, m.choice)
	}
	has(t, m.render(), "↑↓ select, Enter save, ESC cancel\n", "  ▶ when-present\n", "    required\n")
	press(m, "down", "down", "enter")
	if got := resolved(t, m, "update.attestation"); got != (settings.Value{V: "required", Source: "file"}) {
		t.Errorf("update.attestation = %+v", got)
	}
	// The list opens on the value that the key now has, and escape changes nothing.
	press(m, "enter")
	if m.choice != 1 {
		t.Errorf("the list opened on choice %d, want the present value", m.choice)
	}
	press(m, "up", "esc")
	if got := resolved(t, m, "update.attestation"); got.V != "required" || m.mode != browsing {
		t.Errorf("after escape: %+v, mode %d", got, m.mode)
	}
}

func TestAListKeyWithNamedValuesIsMarked(t *testing.T) {
	m := editor(t, "", nil)
	goTo(t, m, "update.harnesses")
	has(t, m.render(), "  any of claude, codex, pi, default: -\n")
	press(m, "enter")
	if m.mode != marking {
		t.Fatalf("mode %d, want the list to mark", m.mode)
	}
	has(t, m.render(), "↑↓ select, Space mark, Enter save, ESC cancel\n", "  ▶ [ ] claude\n", "    [ ] codex\n", "    [ ] pi\n")
	// Marked out of order, saved in the list's order.
	press(m, "down", "down", "space", "up", "up", "space")
	has(t, m.render(), "  ▶ [x] claude\n", "    [ ] codex\n", "    [x] pi\n")
	press(m, "enter")
	if got := resolved(t, m, "update.harnesses"); !reflect.DeepEqual(got.V, []string{"claude", "pi"}) {
		t.Errorf("update.harnesses = %v", got.V)
	}
	// It opens with the present items marked. With every mark gone, Enter saves an empty list.
	press(m, "enter")
	has(t, m.render(), "  ▶ [x] claude\n", "    [x] pi\n")
	press(m, "space", "down", "down", "space", "enter")
	if got := resolved(t, m, "update.harnesses"); !reflect.DeepEqual(got, settings.Value{V: []string{}, Source: "file"}) {
		t.Errorf("update.harnesses = %+v, want an empty list from the file", got)
	}
}

func TestXRemovesAKeyFromTheFile(t *testing.T) {
	m := editor(t, `{"batch": {"max": 2}}`, nil)
	goTo(t, m, "batch.max")
	press(m, "x")
	if got := resolved(t, m, "batch.max"); got != (settings.Value{V: 4, Source: "built-in"}) {
		t.Errorf("batch.max = %+v", got)
	}
	has(t, m.render(), "  removed batch.max from the file\n")
	press(m, "x")
	has(t, m.render(), "  batch.max is not in the file\n")
	// On the first menu, x does nothing.
	press(m, "esc", "x")
	if m.note != "" || m.screen != home {
		t.Errorf("x on the first menu: note %q, screen %d", m.note, m.screen)
	}
	// Backspace and delete remove nothing: a removal has no undo, and those two are pressed by habit.
	if _, _, err := settings.Set(m.env, "batch.max", []string{"2"}); err != nil {
		t.Fatal(err)
	}
	goTo(t, m, "batch.max")
	press(m, "backspace")
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if got := resolved(t, m, "batch.max"); got != (settings.Value{V: 2, Source: "file"}) {
		t.Errorf("batch.max after backspace and delete = %+v", got)
	}
}

func TestAModelIsSetAndRemovedOneAtATime(t *testing.T) {
	m := editor(t, "", nil)
	goTo(t, m, "lensModels.pi.default")
	has(t, m.render(), "Lens models\n", "▶ pi.default ", "  The model that a lens of the default tier runs on in pi.\n")
	press(m, "enter", "some/model", "enter")
	want := map[string]map[string]string{"pi": {"default": "some/model"}}
	if got := resolved(t, m, "lensModels"); !reflect.DeepEqual(got.V, want) {
		t.Errorf("lensModels = %v", got.V)
	}
	has(t, m.render(), "▶ pi.default             some/model")
	press(m, "x")
	if got := resolved(t, m, "lensModels"); got.V != nil && len(got.V.(map[string]map[string]string)) != 0 {
		t.Errorf("lensModels after the removal = %v", got.V)
	}
}

func TestSearchFindsAKeyInAnyGroup(t *testing.T) {
	m := editor(t, "", nil)
	press(m, "/")
	if m.screen != search || len(m.found) != len(m.rows) {
		t.Fatalf("screen %d, %d found; want the search with every key", m.screen, len(m.found))
	}
	has(t, m.render(), "/ ▏\n", "Search: 50 of 50 keys\ntype to search every key, ↑↓ select, Enter edit, ESC clear or go back\n")

	// A letter that is a key elsewhere is text here: q does not quit and x removes nothing.
	press(m, "qx")
	if m.query.Value() != "qx" || m.screen != search {
		t.Fatalf("typed %q on screen %d", m.query.Value(), m.screen)
	}
	has(t, m.render(), "Search: 0 of 50 keys\n", "  no key has that in its name or in what it is for\n")
	press(m, "enter")
	if m.mode != browsing {
		t.Error("enter on a search that found nothing opened an edit")
	}

	press(m, "esc")
	if m.query.Value() != "" || m.screen != search {
		t.Fatalf("the first escape left %q on screen %d, want the text cleared", m.query.Value(), m.screen)
	}
	press(m, "Parallel")
	if len(m.found) != 1 || m.rows[m.found[0]].path != "sweep.checkParallel" {
		t.Fatalf("found %d keys for a name, whatever its case", len(m.found))
	}
	has(t, m.render(), "/ Parallel▏\n", "Search: 1 of 50 keys\n", "▶ sweep.checkParallel  6 ", "  How many pull requests the precheck looks up at once.\n")

	// Enter changes the key that was found, and the search stays open.
	press(m, "enter", "backspace", "9", "enter")
	if got := resolved(t, m, "sweep.checkParallel"); got.V != 9 {
		t.Errorf("sweep.checkParallel = %+v", got)
	}
	if m.screen != search || m.mode != browsing {
		t.Errorf("after the save: screen %d, mode %d", m.screen, m.mode)
	}
	has(t, m.render(), "▶ sweep.checkParallel  9 ", "  saved sweep.checkParallel\n")

	// The text also matches what a key is for.
	press(m, "esc", "organizations")
	if len(m.found) != 1 || m.rows[m.found[0]].path != "orgs" {
		t.Errorf("a word of the help found %d keys", len(m.found))
	}
	// Escape clears the text, and a second one goes back to where the search was opened.
	press(m, "esc", "esc")
	if m.screen != home {
		t.Errorf("the search went back to screen %d, want the first menu", m.screen)
	}
	goTo(t, m, "bot.name")
	press(m, "/", "esc")
	if m.screen != keys || m.menu[m.group].name != "Bot" {
		t.Errorf("the search went back to screen %d, group %s", m.screen, m.menu[m.group].name)
	}
}

func TestSearchMarksThePartThatMatched(t *testing.T) {
	m := editor(t, "", nil)
	m.st = style.ForProfile(colorprofile.TrueColor, true)
	press(m, "/", "check")
	view := m.render()
	plain := style.Strip(view)
	for _, want := range []string{"sweep.checkSeconds", "bot.precheckSeconds", "update.checkSeconds", "extensions.checksSeconds"} {
		if !strings.Contains(plain, want) {
			t.Errorf("the search for check did not find %s:\n%s", want, plain)
		}
	}
	// In a row that is not selected, the matched part is its own run of color.
	marked := m.st.Paint(m.st.Match, "check")
	if !strings.Contains(view, "bot.pre"+marked+"Seconds") {
		t.Errorf("the match is not marked:\n%q", view)
	}
	if got := m.highlight("no match here", "check"); got != "no match here" {
		t.Errorf("highlight changed a label that has no match: %q", got)
	}
}

func TestTheEditorOpensOnAValueThatIsNotValidSoThatItCanBeMended(t *testing.T) {
	m := editor(t, `{"batch": {"max": 0}}`, map[string]string{"REVIEW_BATCH_CONFIRM_S": "soon"})
	has(t, m.render(), "0 from the file | 0 from a variable | 48 built-in | 2 not valid\n")
	goTo(t, m, "batch.max")
	has(t, m.render(), "▶ max                   not valid", "  not valid: must be at least 1\n")
	press(m, "enter", "3", "enter")
	if got := resolved(t, m, "batch.max"); got.V != 3 {
		t.Errorf("batch.max = %+v", got)
	}
	// A variable that fails its check is shown too. The file cannot mend it.
	goTo(t, m, "batch.confirmSeconds")
	has(t, m.render(), "  not valid: REVIEW_BATCH_CONFIRM_S=soon is not a positive number of seconds\n")
}

func TestTheEditorRefusesAFileThatIsNotJSON(t *testing.T) {
	home := t.TempDir()
	env := settings.Env{Home: home}
	path := settings.FilePath(env)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"batch": `), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := newModel(env, style.Plain()); err == nil || !strings.Contains(err.Error(), "is not one JSON object") {
		t.Errorf("err = %v", err)
	}
}

func TestMovingKeepsTheSelectedRowInView(t *testing.T) {
	m := editor(t, "", nil)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	goTo(t, m, "batch.max")
	if got := m.listHeight(); got >= len(m.menu[m.group].rows) || got < 3 {
		t.Fatalf("the list shows %d of %d rows, want some of them", got, len(m.menu[m.group].rows))
	}
	press(m, "end")
	rows := m.menu[m.group].rows
	if m.cursor[keys] != len(rows)-1 {
		t.Errorf("end moved to row %d of %d", m.cursor[keys], len(rows))
	}
	view := m.render()
	if !strings.Contains(view, "▶ limitHoldSeconds") || strings.Contains(view, "  max ") {
		t.Errorf("the view after end does not show the last row alone:\n%s", view)
	}
	press(m, "home")
	if view = m.render(); !strings.Contains(view, "▶ max ") || strings.Contains(view, "limitHoldSeconds") {
		t.Errorf("the view after home:\n%s", view)
	}
	press(m, "up", "k")
	if m.cursor[keys] != 0 {
		t.Errorf("up at the top moved to row %d", m.cursor[keys])
	}
	press(m, "j", "pgdown")
	if want := 1 + m.listHeight(); m.cursor[keys] != want {
		t.Errorf("down and a page down moved to row %d, want %d", m.cursor[keys], want)
	}
	// The view never has more lines than the terminal, in any state, with the frame that color adds and
	// without it.
	fits := func(state string) {
		t.Helper()
		if lines := strings.Count(m.render(), "\n"); lines > 20 {
			t.Errorf("%s: the view has %d lines in a terminal of 20", state, lines)
		}
	}
	for _, st := range []style.Style{style.Plain(), style.ForProfile(colorprofile.TrueColor, true)} {
		m.st = st
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
		goTo(t, m, "batch.max")
		fits("a group")
		press(m, "enter")
		fits("typing")
		press(m, "esc")
		goTo(t, m, "update.harnesses")
		press(m, "enter")
		fits("marking")
		press(m, "esc", "/")
		fits("the search")
		press(m, "esc", "esc")
		if m.screen != home {
			t.Fatalf("screen %d, want the first menu", m.screen)
		}
		fits("the first menu")
		// The first menu scrolls too, when the terminal is short.
		press(m, "end")
		if view := m.render(); !strings.Contains(view, "▶ Extensions") {
			t.Errorf("the last group is not in view:\n%s", view)
		}
		fits("the end of the first menu")
	}
}

func TestTheViewFillsTheTerminalAndHasAFrameWithColor(t *testing.T) {
	m := editor(t, "", nil)
	if got := m.View(); !got.AltScreen || got.Content != m.render() {
		t.Error("the view does not fill the terminal with what render gives")
	}
	m.st = style.ForProfile(colorprofile.TrueColor, true)
	view := style.Strip(m.render())
	has(t, view, "╭", "│ > ~/.config/gadfly/settings.json  (each change is saved at once)", "╰", "▶ General")
	if !strings.Contains(m.render(), "\x1b[") {
		t.Error("the view has no color")
	}
}

func TestQuitKeys(t *testing.T) {
	quits := func(m *model, key tea.KeyPressMsg) bool {
		_, cmd := m.Update(key)
		if cmd == nil {
			return false
		}
		_, ok := cmd().(tea.QuitMsg)
		return ok
	}
	q, esc, ctrlC := tea.KeyPressMsg{Code: 'q', Text: "q"}, tea.KeyPressMsg{Code: tea.KeyEscape}, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	for name, key := range map[string]tea.KeyPressMsg{"q": q, "esc": esc, "ctrl+c": ctrlC} {
		if !quits(editor(t, "", nil), key) {
			t.Errorf("%s on the first menu did not quit", name)
		}
	}
	// In a group, escape goes back and q quits.
	m := editor(t, "", nil)
	goTo(t, m, "bot.name")
	if quits(m, esc) || m.screen != home {
		t.Errorf("escape in a group: screen %d", m.screen)
	}
	goTo(t, m, "bot.name")
	if !quits(m, q) {
		t.Error("q in a group did not quit")
	}
	// While a value is typed, q is a letter, and ctrl+c still quits.
	press(m, "enter", "q")
	if m.mode != typing || !strings.HasSuffix(m.input.Value(), "q") {
		t.Errorf("q while typing: mode %d, input %q", m.mode, m.input.Value())
	}
	if !quits(m, ctrlC) {
		t.Error("ctrl+c while typing did not quit")
	}
}

func TestCut(t *testing.T) {
	if got := cut("short", 10); got != "short" {
		t.Errorf("cut = %q", got)
	}
	if got := cut("a value that is long", 8); got != "a value…" {
		t.Errorf("cut = %q", got)
	}
}

func TestPastedTextSearchesToo(t *testing.T) {
	m := editor(t, "", nil)
	press(m, "/")
	m.Update(tea.PasteMsg{Content: "batch.max"})
	if m.query.Value() != "batch.max" || len(m.found) != 1 || m.rows[m.found[0]].path != "batch.max" {
		t.Fatalf("after a paste: query %q, %d found", m.query.Value(), len(m.found))
	}
	// Enter changes the key that the pasted text found, and not the key that was selected before it.
	press(m, "enter", "backspace", "7", "enter")
	if got := resolved(t, m, "batch.max"); got.V != 7 {
		t.Errorf("batch.max = %+v", got)
	}
	if got := resolved(t, m, "flavor"); got.V != nil {
		t.Errorf("flavor = %+v, want it untouched", got)
	}
}

func TestALongSentenceIsWrappedAndNotCut(t *testing.T) {
	m := editor(t, "", nil)
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 40})
	fits := func(state string) {
		t.Helper()
		for _, line := range strings.Split(m.render(), "\n") {
			if got := len([]rune(line)); got > 60 {
				t.Errorf("%s: a line is %d columns wide in a terminal of 60: %q", state, got, line)
			}
		}
	}
	// The first group's description is longer than the terminal is wide.
	view := m.render()
	fits("the first menu")
	has(t, view, "  The flavor, the folders that hold local clones, the\n  organizations that the queue searches, and where a\n  repository keeps its risk rules.\n")
	goTo(t, m, "batch.ticketProjects")
	fits("a group")
	has(t, m.render(), "that count as real tickets")
	// A refusal that names both keys keeps its end.
	goTo(t, m, "sweep.checkSeconds")
	press(m, "enter", "0", "enter")
	fits("a refusal")
	if flat := strings.Join(strings.Fields(m.render()), " "); !strings.Contains(flat, "sweep.checkSeconds (450) must be below bot.precheckSeconds (60)") {
		t.Errorf("the refusal lost its end:\n%s", m.render())
	}
	// The list still fits with the lines that wrapping added.
	if lines := strings.Count(m.render(), "\n"); lines > 40 {
		t.Errorf("the view has %d lines in a terminal of 40", lines)
	}
}

func TestAKeyThatFailsForTheOtherKeyOfItsPairShowsItsOwnValue(t *testing.T) {
	// Only the limit is in the file, and it is too low for the built-in values that it is held against.
	m := editor(t, `{"bot": {"precheckSeconds": 30}}`, nil)
	goTo(t, m, "sweep.checkSeconds")
	has(t, m.render(),
		"▶ checkSeconds      45 ",
		"built-in\n",
		"  not valid: sweep.checkSeconds (45) must be below bot.precheckSeconds (30)\n",
	)
	// An edit starts from the value that the key has.
	press(m, "enter")
	if m.input.Value() != "45" {
		t.Errorf("the input starts with %q", m.input.Value())
	}
	press(m, "esc")
	// x says what is true: the key is not in the file.
	press(m, "x")
	has(t, m.render(), "  sweep.checkSeconds is not in the file\n")
	// The key that was set is the one to mend, and mending it clears all three.
	goTo(t, m, "bot.precheckSeconds")
	has(t, m.render(), "▶ precheckSeconds  30 ", "file\n")
	press(m, "enter", "backspace", "backspace", "90", "enter")
	has(t, m.render(), "1 from the file | 0 from a variable | 49 built-in\n")
	// Its removal is refused when that would break the order again.
	if _, _, err := settings.Set(m.env, "sweep.checkSeconds", []string{"80"}); err != nil {
		t.Fatal(err)
	}
	press(m, "x")
	has(t, m.render(), "bot.precheckSeconds cannot be removed: sweep.checkSeconds (80) must be below bot.precheckSeconds (60)")
	if got := resolved(t, m, "bot.precheckSeconds"); got.V != 90 {
		t.Errorf("bot.precheckSeconds = %+v", got)
	}
}

func TestAModelsObjectThatIsNotValidCanBeRemovedWhole(t *testing.T) {
	// A harness that the object cannot hold has no row of its own.
	m := editor(t, `{"lensModels": {"codex": {"default": "x"}}}`, nil)
	goTo(t, m, "lensModels")
	has(t, m.render(),
		"Lens models\n",
		"▶ (the whole object)     not valid",
		"  The whole object of models. It holds a member that is not valid, and x removes all of it.\n",
		"  not valid: the harness \"codex\" is not one of claude, pi\n",
	)
	// Enter cannot change an object, and says what can.
	press(m, "enter")
	if m.mode != browsing || !strings.Contains(m.note, "x removes the whole object") {
		t.Errorf("mode %d, note %q", m.mode, m.note)
	}
	press(m, "x")
	if got := resolved(t, m, "lensModels"); got.V != nil && len(got.V.(map[string]map[string]string)) != 0 {
		t.Errorf("lensModels = %v", got.V)
	}
	// The row goes with the problem, and each model can be set again.
	view := m.render()
	if strings.Contains(view, "(the whole object)") || !strings.Contains(view, "0 from the file | 0 from a variable | 50 built-in\n") {
		t.Errorf("the view after the removal:\n%s", view)
	}
	if len(m.rows) != len(settings.Keys)-1+4 {
		t.Errorf("the editor has %d rows", len(m.rows))
	}
}

func TestTheSearchAndTheValueDoNotBothHaveTheCursor(t *testing.T) {
	m := editor(t, "", nil)
	press(m, "/", "batch.max", "enter")
	if !m.input.Focused() || m.query.Focused() {
		t.Errorf("while a value is typed: input %v, search %v", m.input.Focused(), m.query.Focused())
	}
	// One caret in the view, in the value.
	if view := m.render(); strings.Count(view, caret) != 1 || !strings.Contains(view, "new value: 4"+caret) {
		t.Errorf("the carets:\n%s", view)
	}
	press(m, "esc")
	if m.input.Focused() || !m.query.Focused() {
		t.Errorf("after the edit: input %v, search %v", m.input.Focused(), m.query.Focused())
	}
}
