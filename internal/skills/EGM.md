# The skills' guides

## Overview

This package serves each skill's guide from the binary. A skill has two files in its folder under `skills/`. `SKILL.md` is a stub, which is what a harness loads. `guide.md` is the skill's text. The stub tells the agent to run `gadfly skills get <name>` and to follow what that prints, so the guide that an agent follows is the guide of the `gadfly` that it runs.

[skills.go](./skills.go) holds all of it. The guides are embedded by `guides.go` at the repository's root, because Go embeds a file only from the folder of a Go file or from below it. `internal/cli/skills.go` is the command. The model is the one that Orca's command-line program uses for its own skills.

## Interface

- `Guide{Name, Description, Body}` is one guide. `Name` is the skill's name, which is its folder's. `Description` is one line for a list. `Body` is the guide as Markdown, without its frontmatter, and ends with one newline. [skills.go:Guide]
- `All()` returns every guide that the binary carries, in the order of their names. [skills.go:All]
- `Get(name)` returns one guide. For a name that no guide has, the error is an `*Unknown`, which holds the name and the names that exist. [skills.go:Get] [skills.go:Unknown]
- `Guide.Print(version)` returns what `gadfly skills get` writes: the body, an empty line, and the line `<!-- end of the guide <name>, from gadfly <version> -->`. [skills.go:Print]
- `EndPrefix` is how that last line starts: `<!-- end of the guide`. Each stub names it. [skills.go:EndPrefix]

## Invariants

- **A guide file has one form.** It starts with a frontmatter of exactly two keys, `name` and `description`, each on one line, and the guide follows. The name MUST be the folder's name. A file in another form is an error that names the file, and never a guide with a part missing. [skills.go:parse] [skills_test.go:TestAGuideFileThatIsNotWellFormedIsRefused]
- **No line of a guide starts as the end line does.** So the end line is in a printed guide once, and a reader that has met it has read the whole guide. A harness cuts a long output short, and nothing else in the output would show that. [skills.go:parse] [skills_test.go:TestAPrintedGuideEndsWithTheLineThatNamesItAndItsGadfly]
- **Every skill has a guide, and every guide has a skill.** The guides in the binary are the folders under `skills/` that hold a `SKILL.md`. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill]
- **This package reads the binary alone.** It reads no file, no setting and no variable, and starts no program. So a guide can be loaded on a machine where everything else is broken, and from any working folder. [skills.go:load]
- **What ties a stub to its guide.** These are rules about the files under `skills/`, and the tests here hold them. [skills_test.go:TestEachStubSendsItsReaderToItsGuideAndBindsWhatTheGuideNames]
  - The stub gives `gadfly skills get <name>` as a command to run, with its own folder's name, and grants it as the first line of `allowed-tools`, so that a run with no one to approve can load the guide.
  - The stub names `EndPrefix`, and tells the agent to read the rest when the line is missing.
  - The stub says one thing for a machine with no `gadfly`: read `guide.md` beside the stub, or stop and print the install command. A skill whose guide calls `gadfly queue` MUST stop.
  - A harness fills values into a `SKILL.md` as it loads it, and fills nothing into the output of a program. So each value that a guide names is bound in its stub: the arguments, the root, and the skill's folder. A stub binds no value that its guide does not name. A guide never names the plugin root as a variable.
  - The stub holds no step of the skill, and is at most 280 words.
- **A skill's name starts with `gadfly-`.** Pi and Codex keep every skill in one list, so the prefix is what tells gadfly's skills from another package's. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill]
- **The description is a line of a list:** at most 90 characters, with no full stop at the end. [skills_test.go:TestTheBinaryCarriesAGuideForEverySkill]

## Side Effects

None. The package reads what the binary holds, and writes nothing.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/skills/`.
- The tests read the embedded guides, and the stubs from `skills/` in the repository. No test starts a program.
- `gadfly skills get <name>` in a real harness is how an agent loads a guide. No test here runs a harness.
