# gh wrapper

## Overview

This package holds gadfly's calls to GitHub. Each goes through the `gh` command, and gadfly uses no GitHub library. The code is in [ghcli.go](./ghcli.go). Each later stage of the binary adds the calls that it needs here.

## Interface

- `Client{Run}` makes the calls through a `proc.Runner`. [ghcli.go:Client]
- `AuthStatus(ctx)` runs `gh auth status --json hosts` and returns the active login on the host that `gh` uses, with that host and the login's scopes. `LoggedIn` is false when no account on that host is active with the state `success`, and `Host` is set also then. [ghcli.go:AuthStatus] [ghcli.go:Auth]
- `Auth.HasScope(scope)` reports whether the token carries a scope. For `read:org` it also accepts `write:org` and `admin:org`. [ghcli.go:HasScope]
- `LoggedIn(ctx)` runs `gh auth status` and reports whether it succeeded, which is the queue script's test for a login. [ghcli.go:LoggedIn]
- `Viewer(ctx)` runs `gh api graphql -f query={viewer{login}} --jq .data.viewer.login`, as the queue script did, and returns the login, or no text when GitHub gave none. [ghcli.go:Viewer]
- `GraphQL(ctx, fields, filter)` runs `gh api graphql` with one `-f name=value` for each field, in their order, and `--jq <filter>` when the filter has text. It returns what `gh` printed. It has two minutes. [ghcli.go:GraphQL] [ghcli.go:Field] [ghcli.go:graphqlLimit]
- `SearchCount(ctx, query)` returns how many results a search has, and reads none of them: one small call for a caller that asks whether anything matches. An answer with no count is an error, and never a count of none. [ghcli.go:SearchCount] [ghcli.go:countDocument]
- `Search(ctx, query)` runs one search for pull requests and returns `Found`: the count of all results, and the keys of the first hundred as `owner/name#number`. [ghcli.go:Search] [ghcli.go:Found] [ghcli.go:searchDocument]
- `ReleaseDownload(ctx, repo, tag, patterns, dir)` runs `gh release download` with `--repo`, `--dir`, `--clobber` and one `--pattern` for each pattern. An empty tag means the latest release. It has five minutes, and not the default limit of a call, because it downloads archives. [ghcli.go:ReleaseDownload] [ghcli.go:downloadLimit]
- `Release(ctx, repo, tag)` runs `gh release view --json tagName` and returns the tag of the latest release, or of the release with the tag that it is given. Its error wraps `ErrNoRelease` when there is none. GitHub answers "not found" too for a private repository that the login cannot see, so on that answer it asks for the repository itself, and a repository that cannot be read is an error that says so and names `gh auth status`. [ghcli.go:Release] [ghcli.go:ErrNoRelease] [ghcli.go:canRead]
- `Attested(ctx, repo, digest)` asks GitHub whether a SHA-256 digest of one of a repository's files has an attestation of build provenance, with `gh api --hostname <host> -X GET repos/<owner>/<name>/attestations/sha256:<digest> -f predicate_type=https://slsa.dev/provenance/v1`. `repo` names the host, as in `github.com/owner/name`. [ghcli.go:Attested] [ghcli.go:provenance]
- `AttestationVerify(ctx, repo, file)` runs `gh attestation verify <file> --repo <owner>/<name> --predicate-type https://slsa.dev/provenance/v1 --hostname <host>`. A file that does not pass is an error. [ghcli.go:AttestationVerify]
- `VerifyChecksum(file, checksums)` compares a file's SHA-256 with the line for its name in a checksums file of the form that goreleaser writes. `Checksum` does the same and returns the digest in hexadecimal. Neither starts `gh`. [ghcli.go:VerifyChecksum] [ghcli.go:Checksum]
- **The batch commands' calls**, each of which sends the arguments that the batch scripts sent, and each of which only reads. `User` is the login, from `gh api user`. `RepoSlug(dir)` is a folder's `owner/name`, or nothing when gh cannot tell. `OpenPulls(repo, limit, into)` and `DefaultBranch(repo)` read a repository. `PullView`, `Pull`, `PullFiles`, `PullReviews` and `PullState` read one pull request: the facts that a plan needs, the REST record that the trust check reads, the changed paths, the reviews as one line of JSON each, and the state. A function with `into` decodes gh's JSON into the caller's value. [pulls.go:User] [pulls.go:RepoSlug] [pulls.go:OpenPulls] [pulls.go:DefaultBranch] [pulls.go:PullView] [pulls.go:Pull] [pulls.go:PullFiles] [pulls.go:PullReviews] [pulls.go:PullState]
- `*CallError` is one of those calls that gave no answer. Its text is the batch scripts' line: `gh <the first three arguments> failed: <what gh printed on stderr>`, or `gh <...> returned unparseable JSON: <why>`. [pulls.go:CallError]

## Invariants

- "Not logged in" is an answer of `AuthStatus`, and not an error. [ghcli.go:AuthStatus]
- **The login is the one on the host that `gh` takes for a call that names none.** That is `gh`'s own rule: the variable `GH_HOST` when it is set, the only host when `gh` knows exactly one, and `github.com` otherwise. A login on another host is not the answer, and the order in which `gh` lists its hosts never decides. The variable is read from this process, which is where `gh` gets it. [ghcli.go:defaultHost] [ghcli_test.go:TestAuthStatusReadsTheHostThatGhUses]
- Every function returns an error when `gh` cannot be started, when it exits with a status that the caller did not ask about, and when its output is not the JSON that the function reads. The error names the call, the status and the first line that `gh` printed. [ghcli.go:failed]
- A missing `gh` gives an error that wraps `proc.ErrNotFound`. [ghcli.go:AuthStatus]
- `gh` exits with a status other than 0 for a GraphQL answer that holds errors, and `GraphQL` returns that as an error, with nothing of the answer. [ghcli.go:GraphQL]
- A result of a search that is no pull request is left out of the keys and stays in the count. [ghcli.go:Search]
- A call for a repository that names its host asks that host, and not the one that `GH_HOST` names: `Release` and `ReleaseDownload` through `--repo`, and `Attested`, `AttestationVerify` and the question whether a repository can be read through `--hostname`. [ghcli.go:split]
- "No attestation" is an answer of `Attested`, and not an error. GitHub answers 404 for a digest that has none, and an empty list counts the same. Any other failure of the call is an error, and the caller decides what it means. [ghcli.go:Attested]
- **`Attested` and `AttestationVerify` ask about one kind of attestation, build provenance, and both name it.** GitHub lists an attestation of its own for each file of an immutable release, which says that the file belongs to the release, and `gh attestation verify` does not count it. A question that named no kind would say that such a file is attested, and the check would then fail for every release whose build has no attestation yet. [ghcli.go:provenance] [ghcli_test.go:TestAttested]
- A checksums file with no line for the file, a file that is missing, and a digest that differs are each an error of `Checksum`. A name in the list may carry the `*` that marks a binary file. [ghcli.go:Checksum]
- A token that reports no scopes gives an empty `Scopes` list. The caller decides what that means. [ghcli.go:AuthStatus]
- A batch call may take five minutes, where any other call gets half a minute: a list of a thousand pull requests, and a file list that gh pages through, take longer. [pulls.go:batchLimit]
- A batch call whose answer has no text is no error, and leaves the caller's value as it was, as the script read it. [pulls.go:decode] [pulls_test.go:TestABatchCallThatFailsNamesItsFirstThreeArguments]

## Side Effects

- Starts `gh`, which reads its own login and calls GitHub. `ReleaseDownload` writes the release's files into the folder that it is given. Nothing here writes to GitHub. [ghcli.go:ReleaseDownload]
- `Checksum` reads the two files that it is given. [ghcli.go:Checksum]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/ghcli/`.
- The tests use a stand-in `gh`. No test calls GitHub.
