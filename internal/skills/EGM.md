# The skills' guides

## Overview

This package serves each skill's guide from the binary. A skill has two files in its folder under `skills/`. `SKILL.md` is a stub, which is what a harness loads. `guide.md` is the skill's text. The stub tells the agent to run `gadfly skills get <name>` and to follow what that prints, so the guide that an agent follows is the guide of the `gadfly` that it runs.

[skills.go](./skills.go) holds all of it. The guides are embedded by `guides.go` at the repository's root, because Go embeds a file only from the folder of a Go file or from below it. `internal/cli/skills.go` is the command. The model is the one that Orca's command-line program uses for its own skills.

## Interface

- `Guide{Name, Description, Body}` is one guide. `Name` is the skill's name, which is its folder's. `Description` is one line for a list. `Body` is the guide as Markdown, without its frontmatter, and ends with one newline. [skills.go:Guide]
- `All()` returns every guide that the binary carries, in the order of their names. [skills.go:All]
- `Get(name)` returns one guide. For a name that no guide has, the error is an `*Unknown`, which holds the name and the names that exist. [skills.go:Get] [skills.go:Unknown]
- `Guide.Print(version)` returns what `gadfly skills get` writes: the line `<!-- start of the guide <name>, <N> lines -->`, an empty line, the body, an empty line, and the line `<!-- end of the guide <name>, from gadfly <version> -->`. `<N>` counts every line of the output. [skills.go:Print]
- `StartPrefix` and `EndPrefix` are how those two lines start. Each stub names both. [skills.go:StartPrefix]
- `MaxPrinted` is the most bytes that a printed guide may have: 45,000. [skills.go:MaxPrinted]

## Invariants

- **A guide file has one form.** It starts with a frontmatter of exactly two keys, `name` and `description`, each on one line, and the guide follows. The name MUST be the folder's name. A file in another form is an error that names the file, and never a guide with a part missing. [skills.go:parse] [skills_test.go:TestAGuideFileThatIsNotWellFormedIsRefused]
- **A printed guide starts and ends with a line of its own, and no line of a guide starts as either does.** A harness cuts a long output short, and each keeps a different part: Claude Code keeps the start, Pi keeps the end, and Codex keeps both ends. A reader that has met both lines, with no word from the harness that it left part out, has the whole guide. [skills.go:Print] [skills.go:parse] [skills_test.go:TestAPrintedGuideStartsAndEndsWithALineOfItsOwn]
- **No printed guide is larger than `MaxPrinted`.** Pi keeps the last 50 KB of a command's output, and Codex 0.171 delivered an output of exactly that size whole, made of the largest guide's own text, so a guide of that size arrives whole in both. Claude Code keeps an output over about 30 KB in a file and shows its start, and the agent reads the rest from the file. [skills_test.go:TestNoPrintedGuideIsLargerThanWhatEveryHarnessDeliversWhole]
- **Every skill has a guide, and every guide has a skill.** The guides in the binary are the folders under `skills/` that hold a `SKILL.md`. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill]
- **This package reads the binary alone.** It reads no file, no setting and no variable, and starts no program. So a guide can be loaded on a machine where everything else is broken, and from any working folder. [skills.go:load]
- **What ties a stub to its guide.** These are rules about the files under `skills/`, and the tests here hold them. [skills_test.go:TestEachStubSendsItsReaderToItsGuideAndBindsWhatTheGuideNames]
  - The stub gives `gadfly skills get <name>` as a command to run, with its own folder's name, and grants it as the first line of `allowed-tools`, so that a run with no one to approve can load the guide.
  - The stub names `StartPrefix` and `EndPrefix`, and tells the agent to read the rest when either line is missing.
  - Every skill needs the binary, so the stub stops when the command fails. It prints the command that installs `gadfly` when there is none on `PATH`, and the command's error for any other failure.
  - The `guide.md` beside the stub is the source that the binary is built from, and can be another version than the binary's. No stub sends the agent to it, and each one tells the agent not to work from it.
  - A harness fills values into a `SKILL.md` as it loads it, and fills nothing into the output of a program. So each value that a guide names is bound in its stub: the arguments, the root, and the skill's folder. A stub binds no value that its guide does not name. A guide never names the plugin root as a variable.
  - The stub holds no step of the skill, and is at most 360 words.
- **No command in a guide holds a value that only a harness fills in.** In a guide's prose, `$ARGUMENTS` is a word that the stub binds. In a fenced block it would be a shell variable that no shell has, and the command would run with nothing in its place. The same holds for the two `CLAUDE_` variables. A command that needs such a value asks the agent to write it in. [skills_test.go:TestNoCommandInAGuideHoldsAValueThatOnlyAHarnessFillsIn]
- **A skill's name starts with `gadfly-`.** Pi and Codex keep every skill in one list, so the prefix is what tells gadfly's skills from another package's. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill]
- **The description is a line of a list:** at most 90 characters, with no full stop at the end. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill]

## Side Effects

None. The package reads what the binary holds, and writes nothing.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/skills/`.
- The tests read the embedded guides, and the stubs from `skills/` in the repository. No test starts a program.
- `gadfly skills get <name>` in a real harness is how an agent loads a guide. No test here runs a harness.
