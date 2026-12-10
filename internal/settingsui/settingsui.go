// Package settingsui is the interactive editor that `gadfly settings edit` opens. It shows the settings as a
// short menu of groups, then the keys of one group, with what the selected line is for under the list. A search
// finds a key in any group. Each change goes to the settings file at once.
package settingsui

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/style"
)

// Run opens the editor on a terminal and returns when the person leaves it. st is the appearance for that
// terminal. Each change is written through the same functions that `gadfly settings set` and `unset` use.
func Run(env settings.Env, st style.Style, in io.Reader, out io.Writer) error {
	m, err := newModel(env, st)
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out)).Run()
	return err
}

// row is one key of the table, or one model of the lensModels object.
type row struct {
	path string
	// name is the path without its group's part, which is what the group's list shows.
	name string
	kind settings.Kind
	help string
	// choices lists every value that the key takes, for a key that takes only named ones.
	choices []string
	// vars and def describe the key: its variables in the order they are tried, and its built-in value.
	vars []string
	def  string
	// value is the value as it is shown, and typed is the value itself, which an edit starts from.
	value  string
	typed  any
	source string
	// problem says why the value is not valid. The editor still opens, so that the value can be mended.
	problem string
	// variable names a variable that gives the key its value, and so wins over the file.
	variable string
}

// group is one line of the first menu.
type group struct {
	id    string
	name  string
	about string
	rows  []int
}

// groups is the first menu, in order. A key belongs to the group whose id starts its path, and any other key,
// such as one with no dot or hooks.prNudge, belongs to the first.
var groups = []group{
	{id: "", name: "General", about: "The flavor, local clone folders, the queue's organizations, the pre-PR review nudge, and where a repository keeps its risk rules."},
	{id: "lensModels", name: "Lens models", about: "The model that a lens tier runs on, for each harness."},
	{id: "queue", name: "Queue", about: "The pull requests that the queue leaves out."},
	{id: "batch", name: "Batch", about: "How many reviews run at once, the review command, and the batch's time limits."},
	{id: "sweep", name: "Sweep", about: "When the hourly precheck gives up, and how it looks for work."},
	{id: "bot", name: "Bot", about: "The Orca bot's name, its project, its two schedules, and what a precheck gets."},
	{id: "update", name: "Update", about: "A release to hold this machine at, whether a newer one installs itself, and what an update installs."},
	{id: "flavors", name: "Flavors", about: "How long a resolved flavor folder is kept."},
	{id: "risk", name: "Risk", about: "Whether a review gives the change a risk verdict."},
	{id: "extensions", name: "Extensions", about: "When an extension's flavor is refreshed, and the time limits of an extension's calls."},
	{id: "routing", name: "Routing", about: "The reviews that run each lens that routing selects."},
}

// The three lists that the editor shows.
type screen int

const (
	home   screen = iota // the groups
	keys                 // the keys of one group
	search               // the keys that a search found, from every group
)

// What the keyboard does: it moves in a list, types a value, picks one choice, or marks several.
type mode int

const (
	browsing mode = iota
	typing
	picking
	marking
)

type model struct {
	env  settings.Env
	st   style.Style
	path string
	rows []row
	menu []group

	screen screen
	// from is the list that the search was opened from, which escape goes back to.
	from   screen
	group  int
	cursor [3]int
	offset int
	width  int
	height int

	mode   mode
	input  textinput.Model
	query  textinput.Model
	found  []int
	choice int
	marked map[string]bool

	// note is the last thing that happened, or why a change was refused.
	note    string
	refused bool
}

func newModel(env settings.Env, st style.Style) (*model, error) {
	m := &model{env: env, st: st, width: 100, height: 30, input: textinput.New(), query: textinput.New()}
	m.input.Prompt, m.query.Prompt = "", ""
	if err := m.reload(); err != nil {
		return nil, err
	}
	return m, nil
}

// reload reads the settings again and rebuilds the rows and the menu. A file that cannot be read is an error.
func (m *model) reload() error {
	s, err := settings.Load(m.env)
	if err != nil {
		return err
	}
	m.path = s.Path
	m.rows = m.rows[:0]
	for _, key := range settings.Keys {
		if key.Kind == settings.Models {
			m.rows = append(m.rows, modelRows(s, key)...)
			continue
		}
		r := row{path: key.Path, kind: key.Kind, help: key.Help, choices: key.Choices, def: settings.Format(key.Default)}
		for _, v := range key.Vars {
			r.vars = append(r.vars, v.Name)
		}
		if name, ok := s.Variable(key.Path); ok {
			r.variable = name
		}
		value, err := s.Resolve(key.Path)
		if err != nil {
			r.value, r.problem = "not valid", reason(err)
			switch {
			case r.variable != "":
				r.source = settings.FromVariable
			case s.InFile(key.Path):
				r.source = settings.FromFile
			default:
				r.source = settings.FromBuiltIn
			}
			// A key can fail because of the key that it is held against, while its own value is sound. Then
			// the row shows that value, and an edit starts from it.
			if own, ownErr := s.Own(key.Path); ownErr == nil {
				r.value, r.typed, r.source = settings.Format(own.V), own.V, own.Source
			}
		} else {
			r.value, r.typed, r.source = settings.Format(value.V), value.V, value.Source
		}
		m.rows = append(m.rows, r)
	}
	m.menu = slices.Clone(groups)
	for i := range m.menu {
		m.menu[i].rows = nil
	}
	for i := range m.rows {
		g := groupOf(m.rows[i].path)
		m.rows[i].name = strings.TrimPrefix(m.rows[i].path, m.menu[g].id+".")
		if m.rows[i].path == m.menu[g].id {
			m.rows[i].name = "(the whole object)"
		}
		m.menu[g].rows = append(m.menu[g].rows, i)
	}
	m.find()
	return nil
}

// groupOf returns the index of the group that a key belongs to. A key whose first name is no group's id belongs
// to the first group. The lensModels object is a group of its own.
func groupOf(path string) int {
	first, _, _ := strings.Cut(path, ".")
	if i := slices.IndexFunc(groups, func(g group) bool { return g.id == first }); i > 0 {
		return i
	}
	return 0
}

// modelRows gives one row for each model that the lensModels object can hold.
func modelRows(s *settings.Settings, key settings.Key) []row {
	value, err := s.Resolve(key.Path)
	models, _ := value.V.(map[string]map[string]string)
	var rows []row
	if err != nil {
		// A member that the object cannot hold, such as another harness, has no row of its own. This row
		// stands for the whole object, so that x can take it out of the file.
		rows = append(rows, row{
			path: key.Path, kind: settings.Models,
			help:  "The whole object of models. It holds a member that is not valid, and x removes all of it.",
			def:   "-",
			value: "not valid", source: settings.FromFile, problem: reason(err),
		})
	}
	for _, harness := range settings.LensHarnesses {
		for _, tier := range settings.LensTiers {
			r := row{
				path: key.Path + "." + harness + "." + tier,
				kind: settings.Text,
				help: fmt.Sprintf("The model that a lens of the %s tier runs on in %s.", tier, harness),
				def:  "-",
			}
			switch model, ok := models[harness][tier]; {
			case err != nil:
				r.value, r.source, r.problem = "not valid", settings.FromFile, reason(err)
			case ok:
				r.value, r.typed, r.source = model, model, value.Source
			default:
				r.value, r.source = "-", settings.FromBuiltIn
			}
			rows = append(rows, r)
		}
	}
	return rows
}

// reason is the short form of why a value is not valid.
func reason(err error) string {
	var invalid *settings.Invalid
	if errors.As(err, &invalid) && invalid.Reason != "" {
		return invalid.Reason
	}
	return err.Error()
}

// find fills found with the rows that the search's text names: a row whose path or whose help holds the text,
// whatever its case. No text finds every row.
func (m *model) find() {
	text := strings.ToLower(strings.TrimSpace(m.query.Value()))
	m.found = m.found[:0]
	for i, r := range m.rows {
		if text == "" || strings.Contains(strings.ToLower(r.path), text) || strings.Contains(strings.ToLower(r.help), text) {
			m.found = append(m.found, i)
		}
	}
	m.clamp()
}

// list returns the rows of the list that is shown, as indexes into rows. The first menu has none.
func (m *model) list() []int {
	switch m.screen {
	case keys:
		return m.menu[m.group].rows
	case search:
		return m.found
	}
	return nil
}

// length is how many lines the list that is shown has.
func (m *model) length() int {
	if m.screen == home {
		return len(m.menu)
	}
	return len(m.list())
}

// selected returns the row under the cursor, or nil on the first menu and in a search that found nothing.
func (m *model) selected() *row {
	list := m.list()
	if m.screen == home || len(list) == 0 {
		return nil
	}
	return &m.rows[list[m.cursor[m.screen]]]
}

func (m *model) Init() tea.Cmd { return nil }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clamp()
		return m, nil
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch {
		case m.mode == typing:
			return m.updateTyping(msg)
		case m.mode == picking || m.mode == marking:
			return m.updateChoices(msg)
		case m.screen == search:
			return m.updateSearch(msg)
		}
		return m.updateBrowsing(msg)
	}
	// Anything else is for the input that has the cursor: its blink, or text that was pasted.
	var cmd tea.Cmd
	switch {
	case m.mode == typing:
		m.input, cmd = m.input.Update(msg)
	case m.screen == search:
		before := m.query.Value()
		m.query, cmd = m.query.Update(msg)
		if m.query.Value() != before {
			m.cursor[search], m.offset = 0, 0
			m.find()
		}
	}
	return m, cmd
}

func (m *model) updateBrowsing(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key := msg.String(); key {
	case "q":
		return m, tea.Quit
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "pgup":
		m.move(-m.listHeight())
	case "pgdown":
		m.move(m.listHeight())
	case "home", "g":
		m.move(-m.length())
	case "end", "G":
		m.move(m.length())
	case "/":
		return m, m.openSearch()
	case "esc", "left", "h":
		if m.screen == home {
			if key == "esc" {
				return m, tea.Quit
			}
			return m, nil
		}
		m.show(home)
	case "enter", "right", "l", "e", "space":
		if m.screen == home {
			m.group = m.cursor[home]
			m.cursor[keys] = 0
			m.show(keys)
			return m, nil
		}
		if key != "right" && key != "l" {
			return m, m.startEdit()
		}
	case "x":
		// One key only, and not backspace or delete: a removal has no undo, and those two are pressed by habit.
		if m.screen == keys {
			m.unset()
		}
	}
	return m, nil
}

// show changes the list, and starts it from its top.
func (m *model) show(s screen) {
	m.screen, m.offset, m.note, m.refused = s, 0, "", false
	m.clamp()
}

func (m *model) move(by int) {
	m.cursor[m.screen] += by
	m.note, m.refused = "", false
	m.clamp()
}

// clamp keeps the cursor on a line of the list, and that line inside the part of the list that is shown.
func (m *model) clamp() {
	c := &m.cursor[m.screen]
	*c = max(0, min(m.length()-1, *c))
	height := m.listHeight()
	if *c < m.offset {
		m.offset = *c
	}
	if *c >= m.offset+height {
		m.offset = *c - height + 1
	}
	m.offset = max(0, min(m.offset, max(0, m.length()-height)))
}

// listHeight is how many lines of the list fit: what the terminal has, less the lines above the list and the
// lines under it. Both change with what is selected, because a long sentence is wrapped.
func (m *model) listHeight() int {
	around := strings.Count(m.above(), "\n") + strings.Count(m.under(), "\n")
	return max(1, min(m.length(), m.height-around))
}

func (m *model) openSearch() tea.Cmd {
	m.from = m.screen
	m.query.SetValue("")
	m.cursor[search] = 0
	m.show(search)
	m.find()
	m.query.SetWidth(max(10, m.width-10))
	return m.query.Focus()
}

// updateSearch types into the search and moves among what it found. Enter changes the selected key, and
// escape clears the text, or leaves the search when it has none.
func (m *model) updateSearch(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up":
		m.move(-1)
	case "down":
		m.move(1)
	case "pgup":
		m.move(-m.listHeight())
	case "pgdown":
		m.move(m.listHeight())
	case "enter":
		if m.selected() != nil {
			return m, m.startEdit()
		}
	case "esc":
		if m.query.Value() != "" {
			m.query.SetValue("")
			m.cursor[search] = 0
			m.find()
			return m, nil
		}
		m.query.Blur()
		m.show(m.from)
	default:
		var cmd tea.Cmd
		m.query, cmd = m.query.Update(msg)
		m.cursor[search], m.offset = 0, 0
		m.find()
		return m, cmd
	}
	return m, nil
}

// startEdit begins a change of the selected key. A key that is true or false flips. A key with named values
// opens a list of them: one to pick for a text key, any number to mark for a list key. Any other key opens an
// input that starts with the present value.
func (m *model) startEdit() tea.Cmd {
	r := m.selected()
	m.note, m.refused = "", false
	switch {
	case r.kind == settings.Models:
		m.note, m.refused = "x removes the whole object, and then each model can be set", true
	case r.kind == settings.Bool:
		current, _ := r.typed.(bool)
		m.save(r.path, []string{fmt.Sprint(!current)})
	case len(r.choices) > 0 && r.kind == settings.List:
		m.mode, m.choice, m.marked = marking, 0, map[string]bool{}
		items, _ := r.typed.([]string)
		for _, item := range items {
			m.marked[item] = true
		}
	case len(r.choices) > 0:
		current, _ := r.typed.(string)
		m.mode, m.choice = picking, max(0, slices.Index(r.choices, current))
	default:
		m.mode = typing
		m.input.SetValue(editText(*r))
		m.input.CursorEnd()
		m.input.SetWidth(max(10, m.width-16))
		// One input has the cursor at a time.
		m.query.Blur()
		m.clamp()
		return m.input.Focus()
	}
	m.clamp()
	return nil
}

// editText is what the input starts with: the present value, with a list's items joined by commas.
func editText(r row) string {
	switch v := r.typed.(type) {
	case []string:
		return strings.Join(v, ", ")
	case nil:
		return ""
	case string:
		return v
	default:
		return settings.Format(v)
	}
}

func (m *model) updateTyping(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.stopEdit()
		m.note, m.refused = "", false
		return m, nil
	case "enter":
		r := m.selected()
		text := strings.TrimSpace(m.input.Value())
		words := []string{text}
		if r.kind == settings.List {
			words = splitItems(text)
		}
		if m.save(r.path, words) {
			m.stopEdit()
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// updateChoices moves in the list of a key's named values. Enter saves the one under the cursor, or every
// marked one for a list key, in the order of the list.
func (m *model) updateChoices(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	r := m.selected()
	switch msg.String() {
	case "esc":
		m.stopEdit()
		m.note, m.refused = "", false
	case "up", "k":
		m.choice = max(0, m.choice-1)
	case "down", "j":
		m.choice = min(len(r.choices)-1, m.choice+1)
	case "space", "x":
		if m.mode == marking {
			m.marked[r.choices[m.choice]] = !m.marked[r.choices[m.choice]]
		}
	case "enter":
		words := []string{r.choices[m.choice]}
		if m.mode == marking {
			words = []string{}
			for _, c := range r.choices {
				if m.marked[c] {
					words = append(words, c)
				}
			}
		}
		if m.save(r.path, words) {
			m.stopEdit()
		}
	}
	return m, nil
}

func (m *model) stopEdit() {
	m.mode = browsing
	m.input.Blur()
	if m.screen == search {
		m.query.Focus()
	}
	m.clamp()
}

// splitItems reads a list as the input takes it: items separated by commas. No text gives an empty list.
func splitItems(text string) []string {
	items := []string{}
	for _, item := range strings.Split(text, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

// save sets one key in the file and reads the settings again. It reports whether the file took the value. A
// value that the settings refuse leaves the file as it was, and the reason becomes the note.
func (m *model) save(path string, words []string) bool {
	_, variable, err := settings.Set(m.env, path, words)
	if err != nil {
		m.note, m.refused = err.Error(), true
		return false
	}
	m.note, m.refused = "saved "+path, false
	if variable != "" {
		m.note += "; the variable " + variable + " is set and wins over the file"
	}
	m.reloadOrNote()
	return true
}

// unset removes the selected key from the file.
func (m *model) unset() {
	path := m.selected().path
	removed, err := settings.Unset(m.env, path)
	switch {
	case err != nil:
		m.note, m.refused = err.Error(), true
		return
	case removed:
		m.note, m.refused = "removed "+path+" from the file", false
	default:
		m.note, m.refused = path+" is not in the file", false
	}
	m.reloadOrNote()
}

func (m *model) reloadOrNote() {
	if err := m.reload(); err != nil {
		m.note, m.refused = err.Error(), true
	}
}

func (m *model) View() tea.View {
	view := tea.NewView(m.render())
	view.AltScreen = true
	return view
}

// The marker of the selected line, and the space that stands in for it on every other line.
const (
	marker = "▶ "
	blank  = "  "
)

func (m *model) render() string {
	var list strings.Builder
	if m.screen == home {
		m.renderGroups(&list)
	} else {
		m.renderRows(&list)
	}
	return m.above() + list.String() + m.under()
}

// above is the part of the view over the list: the name, the frame, the counts, the heading and the keys.
func (m *model) above() string {
	st := m.st
	var b strings.Builder
	b.WriteString(st.Paint(st.Brand, "gadfly settings") + "\n")
	// The frame holds the file's path, or the search while one is open.
	// It is cut to the terminal's width here, because without color there is no frame to cut it.
	framed := st.Paint(st.Dim, cut("> "+m.shortPath()+"  (each change is saved at once)", max(10, m.width-6)))
	if m.screen == search {
		framed = st.Paint(st.Accent, "/ ") + m.field(m.query)
	}
	b.WriteString(st.Box(framed, m.width-2) + "\n")
	b.WriteString(blank + m.counts() + "\n\n")
	b.WriteString(st.Paint(st.Bold, m.heading()) + "\n")
	b.WriteString(m.wrapped(st.Dim, "", m.hints()))
	b.WriteString("\n")
	return b.String()
}

// under is the part of the view below the list: what the selected line is for, the input or the choices
// while a key is changed, and the note.
func (m *model) under() string {
	var b strings.Builder
	b.WriteString("\n")
	m.renderAbout(&b)
	m.renderEdit(&b)
	if m.note != "" {
		role := m.st.Good
		if m.refused {
			role = m.st.Bad
		}
		b.WriteString(m.wrapped(role, blank, m.note))
	}
	return b.String()
}

// wrapped writes text in a role, indented, on as many lines as the terminal's width asks for. bubbletea cuts
// a line that is wider than the terminal, so a long sentence would lose its end.
func (m *model) wrapped(role lipgloss.Style, indent, text string) string {
	var b strings.Builder
	for _, line := range strings.Split(ansi.Wrap(text, max(20, m.width-len(indent)-1), ""), "\n") {
		b.WriteString(indent + m.st.Paint(role, line) + "\n")
	}
	return b.String()
}

// shortPath is the settings file's path, with the home folder written as ~.
func (m *model) shortPath() string {
	if rest, ok := strings.CutPrefix(m.path, m.env.Home+"/"); ok && m.env.Home != "" {
		return "~/" + rest
	}
	return m.path
}

// counts says where the values come from, across every key.
func (m *model) counts() string {
	st := m.st
	var file, variable, builtIn, invalid int
	for _, r := range m.rows {
		switch {
		case r.problem != "":
			invalid++
		case r.source == settings.FromFile:
			file++
		case r.source == settings.FromVariable:
			variable++
		default:
			builtIn++
		}
	}
	sep := st.Paint(st.Dim, " | ")
	parts := []string{
		st.Paint(st.Good, fmt.Sprintf("%d from the file", file)),
		st.Paint(st.Warn, fmt.Sprintf("%d from a variable", variable)),
		st.Paint(st.Dim, fmt.Sprintf("%d built-in", builtIn)),
	}
	if invalid > 0 {
		parts = append(parts, st.Paint(st.Bad, fmt.Sprintf("%d not valid", invalid)))
	}
	return strings.Join(parts, sep)
}

func (m *model) heading() string {
	switch m.screen {
	case keys:
		return m.menu[m.group].name
	case search:
		return fmt.Sprintf("Search: %d of %d keys", len(m.found), len(m.rows))
	}
	return "Settings"
}

// hints names the keys that do something now.
func (m *model) hints() string {
	switch {
	case m.mode == typing && m.selected().kind == settings.List:
		return "type the items with commas between them, Enter save, ESC cancel"
	case m.mode == typing:
		return "type the value, Enter save, ESC cancel"
	case m.mode == picking:
		return "↑↓ select, Enter save, ESC cancel"
	case m.mode == marking:
		return "↑↓ select, Space mark, Enter save, ESC cancel"
	case m.screen == search:
		return "type to search every key, ↑↓ select, Enter edit, ESC clear or go back"
	case m.screen == keys:
		return "↑↓ select, Enter edit, (x) remove from the file, / search, ESC back, (q)uit"
	}
	return "↑↓ select, Enter open, / search every key, (q)uit"
}

func (m *model) renderGroups(b *strings.Builder) {
	st := m.st
	width := 0
	for _, g := range m.menu {
		width = max(width, len(g.name))
	}
	for i := m.offset; i < min(len(m.menu), m.offset+m.listHeight()); i++ {
		g := m.menu[i]
		set := 0
		for _, r := range g.rows {
			if m.rows[r].source != settings.FromBuiltIn {
				set++
			}
		}
		count := fmt.Sprintf("%d keys", len(g.rows))
		if len(g.rows) == 1 {
			count = "1 key"
		}
		if set > 0 {
			count += fmt.Sprintf(", %d set", set)
		}
		name := fmt.Sprintf("%-*s", width, g.name)
		if i == m.cursor[home] {
			b.WriteString(st.Paint(st.Accent.Bold(true), marker+name) + "  " + st.Paint(st.Dim, count) + "\n")
		} else {
			b.WriteString(blank + name + "  " + st.Paint(st.Dim, count) + "\n")
		}
	}
}

func (m *model) renderRows(b *strings.Builder) {
	st := m.st
	list := m.list()
	if len(list) == 0 {
		b.WriteString(blank + st.Paint(st.Dim, "no key has that in its name or in what it is for") + "\n")
		return
	}
	nameWidth := 0
	for _, i := range list {
		nameWidth = max(nameWidth, len(m.label(m.rows[i])))
	}
	const sourceWidth = 10
	valueWidth := max(10, m.width-len(blank)-nameWidth-2-2-sourceWidth-1)
	text := strings.ToLower(strings.TrimSpace(m.query.Value()))
	for at := m.offset; at < min(len(list), m.offset+m.listHeight()); at++ {
		r := m.rows[list[at]]
		label := m.label(r)
		pad := strings.Repeat(" ", nameWidth-len(label))
		value := fmt.Sprintf("%-*s", valueWidth, cut(r.value, valueWidth))
		source := st.Paint(st.Dim, r.source)
		switch {
		case r.problem != "":
			value = st.Paint(st.Bad, value)
		case r.source == settings.FromFile:
			source = st.Paint(st.Good, r.source)
		case r.source == settings.FromVariable:
			source = st.Paint(st.Warn, r.source)
		case r.source == settings.FromBuiltIn:
			value = st.Paint(st.Dim, value)
		}
		if at == m.cursor[m.screen] {
			b.WriteString(st.Paint(st.Accent.Bold(true), marker+label) + pad + "  " + value + "  " + source + "\n")
			continue
		}
		if m.screen == search {
			label = m.highlight(label, text)
		}
		b.WriteString(blank + label + pad + "  " + value + "  " + source + "\n")
	}
}

// label is how a row is named in the list that is shown: its whole path in a search, and its name in a group.
func (m *model) label(r row) string {
	if m.screen == search {
		return r.path
	}
	return r.name
}

// highlight marks the part of a label that the search's text matched.
func (m *model) highlight(label, text string) string {
	i := strings.Index(strings.ToLower(label), text)
	if text == "" || i < 0 {
		return label
	}
	return label[:i] + m.st.Paint(m.st.Match, label[i:i+len(text)]) + label[i+len(text):]
}

// renderAbout writes what the selected line is for, what it takes, and what is wrong with it or what wins
// over it.
func (m *model) renderAbout(b *strings.Builder) {
	st := m.st
	plain := lipgloss.NewStyle()
	if m.screen == home {
		b.WriteString(m.wrapped(plain, blank, m.menu[m.cursor[home]].about))
		return
	}
	r := m.selected()
	if r == nil {
		return
	}
	b.WriteString(m.wrapped(plain, blank, r.help))
	about := kindWords(*r) + ", default: " + r.def
	if len(r.vars) > 0 {
		about += ", variable: " + strings.Join(r.vars, ", then ")
	}
	b.WriteString(m.wrapped(st.Dim, blank, about))
	switch {
	case r.problem != "":
		b.WriteString(m.wrapped(st.Bad, blank, "not valid: "+r.problem))
	case r.variable != "":
		b.WriteString(m.wrapped(st.Warn, blank, "the variable "+r.variable+" is set and wins over the file"))
	}
}

// renderEdit writes the input, or the list of a key's named values, while a key is changed.
func (m *model) renderEdit(b *strings.Builder) {
	st := m.st
	switch m.mode {
	case typing:
		b.WriteString(blank + st.Paint(st.Accent, "new value: ") + m.field(m.input) + "\n")
	case picking, marking:
		for i, choice := range m.selected().choices {
			line := choice
			if m.mode == marking {
				box := "[ ] "
				if m.marked[choice] {
					box = "[x] "
				}
				line = box + choice
			}
			if i == m.choice {
				b.WriteString(blank + st.Paint(st.Accent.Bold(true), marker+line) + "\n")
			} else {
				b.WriteString(blank + blank + line + "\n")
			}
		}
	}
}

// caret marks where the next letter goes in an input, when there is no color to draw a cursor with.
const caret = "▏"

// field draws an input. With color, the input draws its own cursor, in reverse video. With color off no
// escape sequence is written, so the text is shown as it is, with a caret where the cursor is, while the
// input has the cursor.
func (m *model) field(input textinput.Model) string {
	if m.st.Color {
		return input.View()
	}
	text := []rune(input.Value())
	if !input.Focused() {
		return string(text)
	}
	at := max(0, min(len(text), input.Position()))
	return string(text[:at]) + caret + string(text[at:])
}

// kindWords says what a key takes.
func kindWords(r row) string {
	switch {
	case len(r.choices) > 0 && r.kind == settings.List:
		return "any of " + strings.Join(r.choices, ", ")
	case len(r.choices) > 0:
		return "one of " + strings.Join(r.choices, ", ")
	case r.kind == settings.List:
		return "a list"
	case r.kind == settings.Whole:
		return "a whole number"
	case r.kind == settings.Number:
		return "a number"
	case r.kind == settings.Bool:
		return "true or false"
	case r.kind == settings.Models:
		return "an object"
	}
	return "text"
}

// cut shortens a value that does not fit its column.
func cut(s string, width int) string {
	runes := []rune(s)
	if len(runes) <= width {
		return s
	}
	return string(runes[:width-1]) + "…"
}
