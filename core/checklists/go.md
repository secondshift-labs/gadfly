---
applies-to:
  - "*.go"
---

# Go Review Checklist

Stack-specific review criteria for Go projects. The reviewer agent loads this when `.go` files are in the diff.

## Stack identification

Check `go.mod` for:
- Go version (1.21+ has `slog`, 1.22+ has range-over-func and iteration-scoped loop vars, 1.23+ has iterators)
- Major dependencies: web framework (stdlib, Chi, Gin, Echo), ORM (GORM, sqlc, Ent)

## Error handling

- **Ignored errors** — `result, _ := doThing()` or calling a function that returns an error without checking it. Every ignored error needs justification.
- **Bare `err != nil` returns** — Returning `err` without wrapping loses context. Use `fmt.Errorf("doing X: %w", err)` to build an error chain.
- **`errors.Is` / `errors.As` vs `==`** — Direct error comparison (`err == sql.ErrNoRows`) breaks with wrapped errors. Use `errors.Is()` and `errors.As()`.
- **Shadowed `err`** — `:=` in an inner scope creating a new `err` that shadows the outer one. The outer `err` remains nil, hiding the failure.
- **Error strings** — Should not start with a capital letter or end with punctuation (Go convention for wrapping). Allows clean chaining: `fmt.Errorf("reading config: %w", err)`.
- **Returning concrete error types instead of `error` interface** — Functions should return the `error` interface, not `*MyError`. Returning a concrete type causes non-nil interface issues when the value is nil.
- **`%w` vs `%v` in `fmt.Errorf`** — Use `%w` when callers need to unwrap with `errors.Is`/`errors.As`. Use `%v` to intentionally hide the underlying error from unwrapping.
- **Don't panic in library code** — Libraries should return errors, not panic. Reserve `panic` for truly unrecoverable programmer errors (e.g., invalid regex in `init()`).
- **In-band error values** — Returning `-1`, `""`, or `nil` to signal errors instead of a separate `error` or `bool` return. Use multiple return values: `(value, ok)` or `(value, error)`.

## Concurrency

- **Race conditions** — Shared state accessed from multiple goroutines without sync. Check for map access, slice append, struct field writes without mutex or channels.
- **Goroutine leaks** — Goroutines blocked on channel operations that will never complete. Common with unbuffered channels when the receiver exits early. The garbage collector will not terminate a blocked goroutine.
- **Missing `context.Context` propagation** — Long-running operations without context for cancellation. HTTP handlers should pass `r.Context()` down.
- **Context stored in struct** — `context.Context` should be passed as the first function parameter, not stored as a struct field. Storing it obscures lifetime, prevents per-call deadlines, and risks resource exhaustion.
- **`sync.WaitGroup` misuse** — `Add()` called inside the goroutine instead of before `go func()`. `Done()` not deferred (panics skip it).
- **Channel direction** — Function parameters should use directional channels (`<-chan T` or `chan<- T`) when only one direction is needed.
- **Unsynchronized primitive variables** — Concurrent read/write of `int`, `bool`, etc. without `sync/atomic` or mutex. Non-atomic operations on primitives are data races even on 64-bit platforms.
- **Unsynchronized send and close** — Sending on a channel and closing it from different goroutines without coordination is a race. Ensure all sends complete before closing.
- **Unbounded goroutine creation** — Spawning a goroutine per request/item without a worker pool or semaphore. Use a fixed number of workers or `make(chan struct{}, N)` as a semaphore.
- **Prefer synchronous functions** — Functions should return results directly rather than communicating via channels. Let callers add concurrency. Hard to remove unnecessary concurrency at the caller side.
- **Goroutine lifetime clarity** — When goroutines are spawned, it should be obvious when and why they exit. If not obvious, document it. Review that every `go func()` has a clear termination path.

## Resource management

- **Missing `defer Close()`** — Opened resources (files, HTTP response bodies, DB connections) not closed. `defer resp.Body.Close()` should follow immediately after the error check.
- **`defer` in loops** — Deferred calls don't run until the function returns, not the loop iteration. Use a closure or explicit close.
- **HTTP response body** — Must be fully read and closed, even if you don't need the content. Unclosed bodies leak connections.
- **Copying sync types** — Never copy a `sync.Mutex`, `sync.WaitGroup`, or any struct containing them. Passing by value instead of pointer silently breaks synchronization. Methods on such types must use pointer receivers.

## Nil safety

- **Nil pointer dereference** — Returning `(*Type)(nil)` that satisfies a non-nil interface. `if err != nil` doesn't catch a nil pointer inside a non-nil interface value.
- **Nil slice vs empty slice** — `var s []T` (nil) vs `s := []T{}` (empty). Both have length 0 but JSON marshaling differs (`null` vs `[]`). Prefer `var s []T` unless you need `[]` in JSON.
- **Nil map writes** — Writing to a nil map panics. Reading is fine. Check initialization before first write.

## Naming and style

- **Initialisms** — Use consistent case: `URL` not `Url`, `ID` not `Id`, `HTTP` not `Http`. Applies to `ServeHTTP`, `userID`, `xmlHTTPRequest`.
- **Receiver names** — Use short (1-2 letter) abbreviations consistent across all methods. Never `this`, `self`, or `me`.
- **Receiver type consistency** — Don't mix pointer and value receivers on the same type. If any method needs a pointer receiver, use pointer receivers for all methods.
- **Package names** — Should be lowercase, single-word, no underscores. Avoid meaningless names: `util`, `common`, `misc`, `api`, `types`, `interfaces`.
- **Avoid stuttering** — Don't repeat the package name in identifiers: `chubby.ChubbyFile` should be `chubby.File`.
- **Getter names** — No `Get` prefix: use `obj.Owner()` not `obj.GetOwner()`. Setters use `Set`: `obj.SetOwner(user)`.
- **A predicate named for an intent but implemented as a presence test** — `IsSession()` returning `SessionToken != ""` reads as a discriminator and is not one: it answers "was a token supplied", so every other credential kind it was meant to exclude also returns true. The name is the contract callers rely on, and the mismatch is silent because both sides compile and the happy path agrees. Check each boolean helper's body against what its name claims to distinguish.
- **Variable name length** — Short names for short scopes (`i`, `r`, `c`). Longer names for wider scopes and globals.
- **Doc comments on exports** — All exported names must have doc comments starting with the name being described and ending with a period: `// Request represents a request to run a command.`
- **Named return parameters** — Only name them when it improves godoc clarity (e.g., multiple same-type returns). Don't name them just to avoid declaring a variable. Avoid naked returns except in very short functions.

## Imports

- **Import grouping** — Standard library first, then third-party, separated by blank lines. Use `goimports` to automate.
- **Renamed imports** — Avoid renaming imports except to resolve collisions. If renaming is needed, rename the most local/project-specific import.
- **Dot imports** — `import . "pkg"` only in tests with circular dependency issues. Never in production code.
- **Blank imports** — `import _ "pkg"` only in `main` package or tests for side effects (e.g., registering drivers).

## API design

- **Exported vs unexported** — New exports are public API. Flag accidental exports (capitalized names that should be lowercase).
- **Accept interfaces, return structs** — Functions should take the narrowest interface they need. Return concrete types to give callers flexibility.
- **Define interfaces at consumer, not implementor** — The package that uses an interface should define it. Don't pre-declare interfaces "for mocking" on the implementation side.
- **Don't define interfaces prematurely** — Wait for a realistic second use case before extracting an interface.
- **Option pattern** — For functions with many optional parameters, prefer functional options (`WithTimeout(5*time.Second)`) over config structs with zero-value ambiguity.
- **Context as first parameter** — Convention: `func Foo(ctx context.Context, ...)`. Flag context buried in a struct or as a non-first parameter.
- **Pass values, not pointers, for small types** — Don't pass `*string`, `*int`, or `*io.Reader`. Pass by value unless the struct is large or needs mutation.

## Testing

- **Table-driven tests** — Go convention. Flag repetitive test functions that should be a table.
- **Test helper functions** — Should call `t.Helper()` so failure locations point to the caller, not the helper.
- **Missing `t.Parallel()`** — Independent tests should run in parallel. Flag serial tests that don't share state.
- **Useful test failure messages** — Use `t.Errorf("Foo(%q) = %d; want %d", input, got, want)`. Include what was called, what was returned, and what was expected.
- **Race detector** — Tests for concurrent code should be run with `-race`. If the project has CI, check that `go test -race` is included.
- **Fuzzing** — For input-parsing code (decoders, parsers, validators), check whether fuzz tests exist. Go 1.18+ has native fuzzing support.
- **Interface compliance checks** — Verify interface satisfaction at compile time: `var _ json.Marshaler = (*MyType)(nil)`. Catches breakage when interfaces change.

## Security

- **SQL injection** — String concatenation in queries. Use parameterized queries or `sqlx.Named`.
- **Command injection** — `exec.Command` with user input. Validate/sanitize arguments.
- **Path traversal** — `filepath.Join` with user input without `filepath.Clean` + base directory check.
- **Hardcoded secrets** — Same as any language.
- **`math/rand` for security** — Never use `math/rand` or `math/rand/v2` to generate keys, tokens, or secrets. Use `crypto/rand.Reader` or `crypto/rand.Text()`.
- **Unsafe pointer usage** — `unsafe.Pointer` conversions bypass type safety. Flag any `unsafe` import and ensure it has a clear justification and correct `unsafe.Pointer` conversion rules.
- **TLS configuration** — Check for `InsecureSkipVerify: true` and minimum TLS version settings. Flag disabled certificate verification outside of tests.
- **Unvalidated HTTP redirects** — Custom `http.Client` with `CheckRedirect` that blindly follows redirects to attacker-controlled URLs.

## Performance

- **String concatenation in loops** — Using `+=` to build strings in a loop. Use `strings.Builder` or `bytes.Buffer` instead.
- **Unnecessary allocations in hot paths** — Returning `[]byte` that could be reused, creating maps/slices in tight loops when they could be pre-allocated. Use `make([]T, 0, knownCap)`.
- **Slice pre-allocation** — When the size is known or estimable, use `make([]T, 0, n)` to avoid repeated grow-and-copy.
- **`sync.Pool` for short-lived objects** — In high-throughput code, reuse buffers and temporary objects with `sync.Pool` instead of allocating each time.
- **Range over large value types** — `for _, v := range largeStructSlice` copies each element. Use `for i := range slice` and access `slice[i]` to avoid copies, or use a slice of pointers.
- **`defer` in hot loops** — `defer` has overhead per call. In performance-critical tight loops, consider explicit cleanup instead.

## Ripple effects (Go-specific)

- **Changed exported function signatures** → Check all callers across packages
- **Changed interface definitions** → Check all implementations (`grep -r "func.*InterfaceName" --include="*.go"`)
- **Changed struct fields** → Check all struct literals (Go requires updating all positional initializations)
- **Changed error types** → Check all `errors.Is`/`errors.As` callers
- **Changed protobuf/gRPC definitions** → Regenerate and check consumers
- **Changed `go.mod` dependencies** → Check for breaking changes in upgraded packages. Run `govulncheck` to scan for known vulnerabilities in new dependencies.
