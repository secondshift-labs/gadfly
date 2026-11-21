# Settings editor

## Overview

This package is the interactive editor that `gadfly settings edit` opens. It is a bubbletea program, in [settingsui.go](./settingsui.go). It shows the settings as a menu of groups, then the keys of one group, and says what the selected line is for. A search finds a key in any group. It holds no rule of its own about a value: every change goes through [settings](../settings/EGM.md), and every color comes from [style](../style/EGM.md).

## Interface

- `Run(env, st, in, out)` opens the editor on a terminal and returns when the person leaves it. `st` is the appearance for that terminal. Its error is a settings file that cannot be read, or a failure of the terminal. [settingsui.go:Run]
- **Three lists.** The first menu has eight groups, each with how many keys it has and how many are set. A group lists its keys, each with its value and its source. A search lists the keys that it found, from every group, by their whole paths. [settingsui.go:groups] [settingsui.go:renderGroups] [settingsui.go:renderRows]
- **Rows.** One row for each key of the table, in the table's order. The `lensModels` object has four rows instead of one, by the path `lensModels.<harness>.<tier>`, in the group Lens models. When the object holds a member that is not valid, one more row stands for the whole object, so that `x` can take it out of the file. [settingsui.go:reload] [settingsui.go:modelRows]
- **Above the list:** the program's name, a frame that holds the file's path or the search, a count of the values by their source, a heading, and the keys that do something now. **Under it:** what the selected line is for, what it takes with its default and its variables, and one line when its value is not valid or a variable wins over the file. [settingsui.go:above] [settingsui.go:under] [settingsui.go:renderAbout] [settingsui.go:hints]
- **Keys while moving.** Up, down, `k` and `j` move by one line, and page up, page down, home, end, `g` and `G` move further. Enter opens a group, or changes a key. `x` removes a key from the file. Backspace and delete remove nothing, because a removal has no undo. `/` opens the search. Escape goes back to the first menu, and quits from it. `q` quits. [settingsui.go:updateBrowsing]
- **Keys in the search.** Every letter is text. Up and down move among what was found, enter changes the selected key, and escape clears the text, or leaves the search when it has none. [settingsui.go:updateSearch]
- **Keys while a key is changed.** Enter saves and escape leaves the value as it was. In a list of named values, up and down move, and space marks a value of a list key. [settingsui.go:updateTyping] [settingsui.go:updateChoices]
- Ctrl+c quits from anywhere. [settingsui.go:Update]

## Invariants

- A change is `settings.Set` or `settings.Unset`, and nothing else writes the file. So the editor refuses what `gadfly settings set` refuses, with the same words. [settingsui.go:save] [settingsui.go:unset]
- A value that the settings refuse leaves the file as it was and keeps the edit open, with the reason shown. [settingsui.go:updateTyping] [settingsui.go:save]
- **How a key is changed follows its kind.** A key that is true or false flips. A text key with named values is picked from a list of them. A list key with named values is marked, and saved in the order of the list. Any other key is typed, and a list is typed as items with commas between them. [settingsui.go:startEdit]
- An item of a typed list cannot hold a comma here. `gadfly settings set` takes such an item. [settingsui.go:splitItems]
- The search matches a key's path and what the key is for, whatever the case. No text finds every key. In a row that is not selected, the part of the path that matched is marked. Text that is pasted searches as typed text does. [settingsui.go:find] [settingsui.go:highlight] [settingsui.go:Update]
- A key that fails only because of the key that it is held against shows its own value and its own source, with the reason under it, and an edit starts from that value. [settingsui.go:reload]
- The editor opens when a value fails its check, and shows that row as not valid with the reason, so that the value can be mended. A file that is not one JSON object stops it. [settingsui.go:reload] [settingsui.go:newModel]
- The settings are read again after each change, so the lists show what a command would read. [settingsui.go:reloadOrNote]
- A sentence that is wider than the terminal is wrapped, because bubbletea cuts a line at the terminal's edge. The list takes the lines that the rest of the view leaves, so the view has no more lines than the terminal while it has room for one line of the list. [settingsui.go:wrapped] [settingsui.go:listHeight] [settingsui.go:clamp]
- One input has the cursor at a time: the search gives it up while a value is typed, and takes it back after. [settingsui.go:startEdit] [settingsui.go:stopEdit]
- With color off, the view holds no escape sequence and no frame, and a caret marks where the next letter goes in the input that has the cursor. [settingsui.go:field] [settingsui.go:above]
- The view fills the terminal through the alternate screen, so the terminal's earlier text comes back when the editor ends. [settingsui.go:View]

## Side Effects

- **Files.** Reads and writes `settings.json` through the settings package. [settingsui.go:save]
- **The terminal.** Puts the terminal into raw mode and the alternate screen while it runs, and restores both when it ends. That is bubbletea's work. [settingsui.go:Run]
- It starts no process and calls nothing on the network.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/settingsui/`.
- The tests send key presses to the model and read the plain text of its view and the settings file. No test opens a terminal.
- `dist/gadfly settings edit` in a terminal runs the real one. It changes the settings file of the person who runs it.
