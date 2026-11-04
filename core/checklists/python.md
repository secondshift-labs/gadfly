---
applies-to:
  - "*.py"
---

# Python Review Checklist

Stack-specific review criteria for Python projects. The reviewer agent loads this when `.py` files are in the diff.

Runtime behavior specific to a web framework or async runtime is covered here; project conventions still come from the repo's own `CLAUDE.md`.

## Stack identification

Check `pyproject.toml` for:

- `requires-python` — pins which syntax is available. `match` needs 3.10, `except*` and `Self` need 3.11, `type` statements and PEP 695 generics need 3.12. Code using a newer feature than the floor allows breaks on the oldest supported interpreter, not in CI on the newest.
- `[tool.mypy]` / `[tool.pyright]` — `strict`, `disallow_untyped_defs`, `warn_return_any`. With none of these on, annotations are documentation rather than a checked contract, and a wrong one is worse than none.
- `[tool.ruff.lint] select` — which rule families are on. A narrow `select` means most of what this checklist covers is unenforced, so it has to be read for.
- Packaging backend — `uv`, `hatch`, `poetry`, `setuptools`. Mixed backends across a monorepo's packages means lockfiles and resolution differ per deployable.
- `src/` layout vs flat — a flat layout lets tests import the working copy rather than the installed package, so a missing `__init__.py` or a packaging mistake passes tests and fails on deploy.
- Async in use — an `async def` anywhere in the diff, or `anyio`/`trio`/FastAPI/aiohttp in the dependency list. Decides whether the async section below applies at all. (`asyncio` is stdlib, so it will never appear as a dependency; look for the keyword instead.)

## Type annotations

- **Annotations that lie** — an annotation is unchecked at runtime, and with mypy off it is unchecked everywhere. Flag a signature whose body can return something the annotation excludes, particularly an implicit `None` from a fall-through branch.
- **`Optional` that is never narrowed** — `x: Foo | None` then `x.method()` with no guard. This is the most common real crash in a typed Python codebase.
- **Bare `Any`, and `Dict[str, Any]` as a domain model** — a payload passed through several layers as `dict[str, Any]` loses every guarantee at the first hop. Look for a `TypedDict`, dataclass, or pydantic model that already exists.
- **`# type: ignore` without a code** — `# type: ignore[arg-type]` narrows the suppression to the error actually being suppressed; a bare ignore hides every future error on that line too.
- **Mutable default arguments** — `def f(items: list = [])` shares one list across every call. Ruff `B006` catches it; if that family is off, read for it.
- **`is` on values rather than identity** — `x is 0`, `x is "s"` work by interning accident and stop working when the value comes from parsing. `is` is for `None`, `True`, `False`, and sentinels.
- **Return type `None` vs no return** — a function annotated `-> None` that has a `return value` on one branch is a real bug the annotation invites.

## Error handling

- **Bare `except:` / `except Exception:`** — bare also swallows `KeyboardInterrupt` and `SystemExit`, so the process stops being killable. Both hide the error class the caller needed. Flag unless the handler re-raises or logs with `exc_info`.
- **`except` that swallows and returns a falsy value** — the caller cannot distinguish "failed" from "legitimately empty". Convention here is fail fast with a descriptive error.
- **Losing the cause** — `raise NewError(...)` inside an `except` block without `from exc` drops the original traceback context. Use `raise ... from exc`, or `from None` when the chaining is deliberately hidden.
- **`assert` for runtime validation** — `python -O` strips asserts, so an `assert` guarding user input is a no-op in optimized deployments. Asserts are for invariants a test would catch, not for validation.
- **Exception in a `finally`** — a `return` or `raise` in `finally` silently discards the in-flight exception.
- **Catching around too much** — a `try` wrapping twenty lines to catch one call's failure will also catch a `KeyError` from unrelated code and report it as that call failing.

## Async

- **Blocking calls inside `async def`** — `requests.get`, `time.sleep`, `open().read()`, a synchronous DB driver, or any CPU-heavy loop stalls the entire event loop, not just that coroutine. This is the defining async bug and it does not show up under single-request testing.
- **Un-awaited coroutines** — calling an `async def` without `await` returns a coroutine object and runs nothing. It is truthy, so `if await_me():` passes. Python warns at GC time, which is often never in a long-lived process.
- **Fire-and-forget `asyncio.create_task`** — a task with no reference held can be garbage-collected mid-flight, and its exception surfaces nowhere. Keep a reference and attach a done-callback, or use a `TaskGroup`.
- **`asyncio.gather` without `return_exceptions`** — the first exception propagates while siblings keep running unawaited, producing "task exception was never retrieved" noise and partial side effects. Prefer `TaskGroup` (3.11+) which cancels the rest.
- **No timeout on network I/O** — an `await` on a socket with no `asyncio.timeout` / client-level timeout hangs forever, and in a request handler that leaks a connection per hang.
- **Shared mutable state across concurrent tasks** — `await` is a yield point, so an invariant held across one is not held. Check-then-act across an `await` needs a lock.
- **Sync/async duplication drifting** — a module exposing both must have the sync path delegate or the two diverge silently.

## Data model and mutability

- **Dataclass with a mutable default** — needs `field(default_factory=list)`; a bare `= []` raises at class definition for dataclasses but not for plain classes or pydantic v1.
- **`@dataclass` without `frozen=True` used as a dict key or in a set** — unhashable by default once `eq=True`, and mutating a member after insertion corrupts the container.
- **Mutating a caller's argument** — a function taking a `list`/`dict` and mutating it in place surprises every caller. Return a new value or document it.
- **Shallow copy where deep was meant** — `dict(d)` and `d.copy()` share nested values; mutating `d["a"]["b"]` mutates the original.
- **Iterating a collection while mutating it** — `RuntimeError` for dicts and sets; for lists it silently skips elements.
- **Class attribute used as instance state** — a mutable declared at class scope is shared by every instance.

## Resource management

- **File, socket, or connection without a context manager** — relying on refcounting to close works in CPython and not under an exception path or on other interpreters.
- **`subprocess` without a timeout** — hangs the caller indefinitely. Also check `shell=True` (see Security) and that a non-zero exit is detected — `subprocess.run` does not raise unless `check=True`.
- **Unbounded caches** — `functools.cache` or `lru_cache(maxsize=None)` on a method keyed by `self` retains every instance forever. Bare `@lru_cache` is *not* this: it defaults to `maxsize=128`, so flagging it as unbounded is a false positive — though it still pins up to 128 instances.
- **Thread/process pools not shut down** — a `ThreadPoolExecutor` created per request leaks threads. Use a module-level pool or a context manager.
- **Text I/O without an explicit `encoding=`** — `open()`, `subprocess` text mode, and stdout inherit `locale.getpreferredencoding()`, so code passes on a UTF-8 dev box and raises `UnicodeEncodeError` or writes mojibake under Windows cp1252 or `LANG=C` CI. The failure is invisible in the reviewer's own environment; check the CI matrix, not a local run.

## Security

- **`shell=True` with interpolated input** — command injection. Pass an argument list instead.
- **`eval` / `exec` / `pickle.loads` on anything externally supplied** — pickle is arbitrary code execution by design; use JSON for untrusted data.
- **`yaml.load` without `SafeLoader`** — same class of problem. `yaml.safe_load` is the fix.
- **String-built SQL** — f-strings or `%` into a query. Use parameter binding; an ORM's `.raw()` and `text()` need it too.
- **Secrets in defaults or logs** — a default credential in a config dataclass, or a whole request/response object logged at info level.
- **Path traversal** — user-supplied segments joined into a filesystem path without resolving and confirming the result stays under the intended root.
- **`tempfile.mktemp`** — race between name generation and use. Use `NamedTemporaryFile` or `mkstemp`.

## Performance

- **Quadratic accumulation** — string `+=` in a loop, or `list.insert(0, x)`. Use `join` and `deque`.
- **Membership test against a list in a loop** — `in` on a list is O(n); on a set it is O(1).
- **N+1 queries** — a loop issuing one query per item where a single `IN` or a join would do. The most common real slowness in a Python service.
- **Loading an entire result set** — `.all()` or `read()` on something unbounded. Stream or paginate.

## Testing

- **Mocking the thing under test** — a test patching the function it claims to cover asserts only that the mock was called.
- **`mock.patch` targeting the definition rather than the use site** — patch where the name is looked up, not where it was defined, or the patch silently does nothing and the test passes against real code.
- **Async tests without an async runner** — a plain `def test_...` calling a coroutine never runs the body; without `pytest-asyncio` (or `anyio`) configured, the test passes having asserted nothing.
- **Time and randomness unfrozen** — a test depending on `datetime.now()` or unseeded `random` is flaky by construction.
- **Fixture scope too broad** — a `session`-scoped fixture holding mutable state leaks between tests and makes failures order-dependent.
- **Asserting on a log or an exception message string** — brittle; assert on the exception type or a structured field.

## Ripple effects (Python-specific)

- **Changed function signature** → Python has no compile step, so a stale call site fails only when that line executes. Grep every caller; keyword-argument callers break on a rename that positional callers survive.
- **Changed or removed module-level name** → check `__all__`, star imports, and any dynamic `getattr`/`importlib` use that a grep for the plain name misses.
- **Changed dataclass or pydantic model field** → check serialization boundaries in both directions, plus anything persisted in the old shape.
- **Changed exception type raised** → callers catching the old type stop catching it, and the failure surfaces as an unhandled exception somewhere else entirely.
- **Sync function made async** → every call site needs `await` and must itself be async. A missed one silently returns a coroutine.
- **Changed default argument value** → every caller relying on the default changes behavior with no diff at the call site.
- **New or bumped dependency** → check it is added to the right package's `pyproject.toml` in a monorepo, and that the lockfile was regenerated.
