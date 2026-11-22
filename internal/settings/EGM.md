# gadfly settings

## Overview

This package holds gadfly's settings. [keys.go](./keys.go) is the table of keys and the one definition of them. [paths.go](./paths.go) gives the configuration folder and the state folder. [file.go](./file.go) reads and writes `settings.json` and holds the three changes that a person can make to it. [resolve.go](./resolve.go) finds a key's value and says where it came from. `internal/cli/settings.go` is the command.

Two commands read keys for their own work: `gadfly update` reads the ones under `update`, and `gadfly queue`, which the queue skill calls, reads `orgs` and `queue.exclude`. The batch skill's sweep starts `gadfly queue`, and so follows those two keys. The scripts of the other skills read no file otherwise. Each later stage reads the keys that it needs.

## Interface

- `Env{Lookup, Home}` is what the settings read from the process: the environment variables and the home folder. [paths.go:Env]
- `ConfigDir`, `StateDir` and `FilePath` give `gadfly` under `XDG_CONFIG_HOME` (or `~/.config`), `gadfly` under `XDG_STATE_HOME` (or `~/.local/state`), and `settings.json` in the first. An XDG variable that is set and empty counts as not set. [paths.go:ConfigDir] [paths.go:StateDir] [paths.go:FilePath]
- `BatchStateDir` gives `gadfly-review-batch` under `XDG_STATE_HOME` (or `~/.local/state`). It is the folder that the batch skill's script kept its state and its lock in, so a sweep of the binary finds the state that the script left, and takes the lock that the script took. [paths.go:BatchStateDir]
- `Keys` is the table: 46 rows, each with a path, a kind, one sentence of help, its variables, a built-in value and a check. A key that takes only named values lists them in `Choices`. `Find(path)` returns one row. [keys.go:Keys] [keys.go:Find] [keys.go:help]
- `LensHarnesses` and `LensTiers` are the names that a model's path takes, `lensModels.<harness>.<tier>`. [keys.go:LensHarnesses]
- **Kinds and the Go type of a value.** `Text` is a `string`, `List` a `[]string`, `Whole` an `int`, `Number` a `float64`, `Bool` a `bool`, and `Models` a `map[string]map[string]string`. A key with no value has `nil`. [keys.go:Kind]
- `Load(env)` reads the file and returns a `*Settings`. `Exists` says whether the file is there, and `Unknown` lists each member of the file that the table lacks. [resolve.go:Load] [resolve.go:Settings]
- `Resolve(path)` returns a `Value`: the value and its `Source`, which is `variable`, `file`, `flavor <name>` or `built-in`. [resolve.go:Resolve] [resolve.go:Value]
- `Settings.Text(path)`, `Int(path)`, `Bool(path)` and `List(path)` return a key's value in its Go type. `Text` gives no text for a key that has no value. `List` also says whether the key has a value, because for some keys no value means something other than an empty list. Each returns the error of `Resolve`, and `Int` and `Bool` return an error for a key of another kind. [resolve.go:Text] [resolve.go:Int] [resolve.go:Bool] [resolve.go:List]
- `Settings.Variable(path)` names the variable that gives a key its value, `Settings.InFile(path)` says whether the file gives it one, and `Settings.Own(path)` returns a key's value without the order that it is held in. `Format(value)` prints a value for a person, with `-` for none. [resolve.go:Variable] [resolve.go:InFile] [resolve.go:Own] [resolve.go:Format]
- `Env.Flavor` is the function that gives the defaults of the chosen flavor's chain. The flavor package supplies it through the command line, because that package reads the settings and so cannot be read by them. `Load` calls it when a flavor is chosen, and keeps the lookup in `Settings.FlavorDefaults`. With nil, no flavor has defaults. `Env.Lenient` returns the environment with a flavor that cannot be read taken as no flavor. [paths.go:Env] [paths.go:Lenient] [resolve.go:bindFlavor] [resolve.go:Settings]
- `ParseDefaults(path, bytes)` reads a flavor's `defaults.json`, which is written as the settings file is, and returns the raw value of each key that the table has. [file.go:ParseDefaults]
- `Set(env, path, words)` replaces a key's whole value in the file. `Unset(env, path)` removes a key. `Init(env, force)` creates the file from the variables that are set. `IsKey(path)` says whether `Set` takes a path. [file.go:Set] [file.go:Unset] [file.go:Init] [file.go:IsKey]
- **Errors.** `*Invalid` is a value that fails its check when it is read. `*Refused` is a change that `Set` or `Init` will not make. `*BadUse` is the wrong number of words for a key. Any other error is a fault, such as a file that is not JSON. [resolve.go:Invalid] [file.go:Refused] [file.go:BadUse]
- `ExpandHome(path, home)` turns a leading `~` into the home folder. [paths.go:ExpandHome]
- `Qualifier(text)` reports, as an error, that a text is not one search qualifier in the form that `queue.exclude` takes. A caller that takes a qualifier from a flag checks it here, so the setting and the flag hold to one form. [keys.go:Qualifier] [keys.go:qualifier]

## Invariants

- **The order of sources.** A value comes from the first that has it: a variable of the key, in the order of `Vars`; the file; the flavor's defaults; the built-in value. [resolve.go:lookup]
- **An empty variable.** A variable that is set and empty counts as not set, unless its row has `EmptyIsValue`. Four names have it, for three variables in the design's count: `GADFLY_FLAVOR` and `GADFLY_OVERLAY` (no flavor), `GADFLY_CLONE_ROOT` (no folder, and the older variable is not read) and `REVIEW_BATCH_LOUPE_CMDS` (an empty list). Each keeps the meaning that the script gives it. [resolve.go:fromVariable] [keys.go:Keys]
- `GADFLY_FLAVOR` is tried before `GADFLY_OVERLAY`, so it wins when both are set. [keys.go:Keys]
- **A value is checked wherever it comes from.** A variable's value, the file's and a flavor's each pass through the row's check. A failure is an `*Invalid` that names the key and the source. The built-in value is not checked. [resolve.go:lookup] [resolve.go:checked]
- A seconds variable is read as the batch script reads it, which is as JavaScript's `Number` reads text, and a bad one keeps the script's own message: `<NAME>=<value> is not a positive number of seconds`. Go's own reading differs for `1_000`, `0x10` and a hexadecimal fraction. [keys.go:scriptSeconds] [keys.go:jsNumber]
- A `GITHUB_ORGS` that yields no login is an error with the queue script's message, and is never an empty list that would win over the file. The list is the boundary of what the queue searches. The variable is split as bash splits it, on the space, the tab and the newline, so any other whitespace stays in its login and fails the check of a login. [keys.go:orgsVariable]
- An item of `queue.exclude` is one search qualifier: a name, a colon, and a value that is one word or a text in double quotes. It has no dash before it, no space outside the quotes and no parenthesis, so it cannot hold a second qualifier or an OR. It holds no backslash: GitHub's search reads a backslash and a quote as a quote that does not end the text, so two items could otherwise pair their quotes and leave a qualifier of their own between them. It holds no comma, which the editor reads as the end of an item, and no separator or control character of Unicode. [keys.go:qualifier]
- A list holds no empty item, from any source: a variable, the file, a flavor or `Set`. The scripts drop one from a variable. [keys.go:nonEmpty] [resolve.go:fromText] [resolve.go:fromJSON]
- **Two pairs of keys are held in order.** `sweep.checkSeconds` and `update.checkSeconds` MUST each be below `bot.precheckSeconds`. `Resolve` of any of the three fails when a pair is out of order. The error names the key to mend: the one that somebody set, when the other has its built-in value. `Set` refuses a value that would break a pair, and `Unset` refuses a removal that would. [keys.go:below] [resolve.go:checkOrder] [file.go:orderWithout]
- A flavor's defaults cannot set `flavor` or `update.version`. [keys.go:Keys] [resolve.go:fromFlavor]
- **A flavor that cannot be read is no error of `Load`.** A key that a variable or the file sets keeps its value, and `flavor` itself can still be read and set, which is how the choice is mended. For every other key the flavor's fault is the answer, because nobody can say what the flavor would have set. [resolve.go:bindFlavor] [resolve.go:fromFlavor]
- **The models of `lensModels` are taken one by one.** Where the file and a flavor both give the key, the file's models go over the flavor's, so a person who sets one tier's model keeps the flavor's model for another. The value's source is then `file`. Every other key comes whole from the first source that has it. [resolve.go:lookup] [resolve.go:mergeModels]
- **The file is one JSON object.** A dotted key is a nested object. A member whose own name holds a dot is not a key, even when the name spells one: it is listed in `Unknown`, and `Unset` removes it by that name. [file.go:flatten] [file.go:remove]
- **The file can be a link.** A write replaces the file that the link names, through up to eight links, and the link stays. [file.go:throughLink]
- **A folder is stored in full.** `Set` and `Init` turn a folder that is given from the working folder into its full path, for the keys with `Folder`. A value that starts with `~`, an extension's name and a value that the file already holds stay as they are. [keys.go:absolute]
- **The rest of the file's rules.** A file that does not exist gives no values and is not an error. A file that is not one JSON object is an error. [file.go:readRaw] [file.go:parseRaw]
- **A member that the table lacks is ignored when the file is read,** and listed in `Unknown`, so that an older binary can read a file that a newer one wrote. `Set` refuses such a key. `Unset` removes one. [file.go:flatten] [file.go:Set] [file.go:Unset]
- **A write keeps what it does not change.** `Set` and `Unset` work on the whole file as it is written, with numbers kept as text, so a member that the table lacks and an exact number stay as they were. [file.go:change] [file.go:readRaw]
- **A write is whole.** The new text goes to a temporary file in the same folder, which is then renamed onto the file. A failure removes the temporary file and leaves the old file as it was. [file.go:writeWith]
- `Set` writes nothing when it refuses, and `Unset` writes nothing when the key was not set. `Unset` refuses the name of a group of keys, such as `bot`, because one command removes one key. [file.go:Set] [file.go:Unset] [file.go:change]
- `Init` refuses a file that exists. Its fix is `gadfly settings set <key> <value>` and never `--force`, which would replace every key that was set by hand. [file.go:Init]
- A value of the `lensModels` object is set and removed one at a time, by the path `lensModels.<harness>.<tier>`. [file.go:setModel]
- `Init` leaves out a flavor variable that is set and empty, because a file with no flavor says the same. [file.go:Init]
- The keys of `Keys` and the keys of the table under "The keys" in `docs/install.md` are the same list, in the same order. `docs_test.go` fails when they differ. [docs_test.go:TestTheGuideListsTheSameKeys]

## Side Effects

- **Files read.** `settings.json`, and `os.Stat` on a folder that a key's check names. [file.go:readRaw] [resolve.go:newWorld]
- **Files written.** `Set`, `Unset` and `Init` write `settings.json`, with mode `0644`, and create its folder with mode `0755`. Nothing else is written, and `Load` and `Resolve` write nothing. [file.go:writeWith]
- **Environment.** Read only through `Env.Lookup`. The package starts no process and calls nothing on the network.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/settings/`.
- Each test builds its own home folder and its own variables, so no test reads the settings of the person who runs it.
