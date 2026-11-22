# The skills' guides

## Overview

This package serves each skill's guide from the binary. A skill has one source, its guide: `skill-guides/<name>.md` at the repository's root. The guide's frontmatter is what a harness reads about the skill, and its body is the skill's text. What a harness loads is `skills/<name>/SKILL.md`, a stub that tells the agent to run `gadfly skills get <name>` and to follow what that prints. So the guide that an agent follows is the guide of the `gadfly` that it runs.

[skills.go](./skills.go) holds all of it. The guides are embedded by `guides.go` at the repository's root, because Go embeds a file only from the folder of a Go file or from below it. `internal/cli/skills.go` is the command. `scripts/skill_stubs.py` writes each stub from its guide and from `skill-stubs/stub.md`, and [scripts/EGM.md](../../scripts/EGM.md) is its contract. The layout is the one that Orca's command-line program uses for its own skills.

## Interface

- `Guide{Name, Summary, Body}` is one guide. `Name` is the skill's name, which is the name of the guide's file and of the skill's folder. `Summary` is one line for a list. `Body` is the guide as Markdown, without its frontmatter, and ends with one newline. [skills.go:Guide]
- `All()` returns every guide that the binary carries, in the order of their names. [skills.go:All]
- `Get(name)` returns one guide. For a name that no guide has, the error is an `*Unknown`, which holds the name and the names that exist. [skills.go:Get] [skills.go:Unknown]
- `Guide.Print(version)` returns what `gadfly skills get` writes: the line `<!-- start of the guide <name>, <N> lines -->`, an empty line, the body, an empty line, and the line `<!-- end of the guide <name>, from gadfly <version> -->`. `<N>` counts every line of the output. [skills.go:Print]
- `StartPrefix` and `EndPrefix` are how those two lines start. Each stub names both. [skills.go:StartPrefix]
- `MaxPrinted` is the most bytes that a printed guide may have: 45,000. [skills.go:MaxPrinted]

## Invariants

- **A guide file has one form.** It starts with a frontmatter, and the guide follows. The frontmatter's keys are `name`, `summary`, `description`, `argument-hint` and `allowed-tools`, and any other is refused. A line under a key goes on with it: a folded text, or the items of a list. `name` and `summary` are one line each, the name MUST be the file's name, and a `description` is required. A file in another form is an error that names the file, and never a guide with a part missing. [skills.go:parse] [skills.go:frontKeys] [skills_test.go:TestAGuideFileThatIsNotWellFormedIsRefused]
- **This package and the script that writes the stubs MUST refuse the same files.** Both read a guide's frontmatter, and neither uses a YAML library. This package uses the name and the summary. The script copies the rest into the stub. [skills.go:parse]
- **A printed guide starts and ends with a line of its own, and no line of a guide starts as either does.** A harness cuts a long output short, and each keeps a different part: Claude Code keeps the start, Pi keeps the end, and Codex keeps both ends. A reader that has met both lines, with no word from the harness that it left part out, has the whole guide. [skills.go:Print] [skills.go:parse] [skills_test.go:TestAPrintedGuideStartsAndEndsWithALineOfItsOwn]
- **No printed guide is larger than `MaxPrinted`.** Pi keeps the last 50 KB of a command's output, and Codex 0.171 delivered an output of exactly that size whole, made of the largest guide's own text, so a guide of that size arrives whole in both. Claude Code keeps an output over about 30 KB in a file and shows its start, and the agent reads the rest from the file. [skills_test.go:TestNoPrintedGuideIsLargerThanWhatEveryHarnessDeliversWhole]
- **Every skill has a guide, and every guide has a skill.** The guides in the binary are the folders under `skills/` that hold a `SKILL.md`. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill]
- **This package reads the binary alone.** It reads no file, no setting and no variable, and starts no program. So a guide can be loaded on a machine where everything else is broken, and from any working folder. [skills.go:load]
- **What ties a stub to its guide.** These are rules about the files under `skills/`. The script writes the stubs to them, and the tests here hold them a second time, from the files alone. [skills_test.go:TestEachStubSendsItsReaderToItsGuideAndBindsWhatTheGuideNames]
  - The stub gives `gadfly skills get <name>` as a command to run, with its own folder's name, and grants it as the first line of `allowed-tools`, so that a run with no one to approve can load the guide.
  - The stub names `StartPrefix` and `EndPrefix`, and tells the agent to read the rest when either line is missing.
  - Every skill needs the binary, so the stub stops when the command fails. It prints the command that installs `gadfly` when there is none on `PATH`, and the command's error for any other failure.
  - A file that holds the guide can be another version than the binary's. No stub names such a file, and each one tells the agent not to work from a copy of the guide in a file.
  - A harness fills values into a `SKILL.md` as it loads it, and fills nothing into the output of a program. So each value that a guide names is bound in its stub: the arguments, the root, and the skill's folder. A stub binds no value that its guide does not name. A guide never names the plugin root or the skill's folder as a variable.
  - The stub holds no step of the skill, and is at most 360 words.
- **No command in a guide holds a value that only a harness fills in.** In a guide's prose, `$ARGUMENTS` is a word that the stub binds. In a fenced block it would be a shell variable that no shell has, and the command would run with nothing in its place. A command that needs such a value asks the agent to write it in. [skills_test.go:TestNoCommandInAGuideHoldsAValueThatOnlyAHarnessFillsIn]
- **A skill's name starts with `gadfly-`.** Pi and Codex keep every skill in one list, so the prefix is what tells gadfly's skills from another package's. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill]
- **The summary is a line of a list:** at most 90 characters, with no full stop at the end. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill]

## Side Effects

None. The package reads what the binary holds, and writes nothing.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/skills/`.
- The tests read the embedded guides, and the stubs from `skills/` in the repository. No test starts a program.
- `gadfly skills get <name>` in a real harness is how an agent loads a guide. No test here runs a harness.
