---
applies-to:
  - "*.php"
---

# PHP Review Checklist

Stack-specific review criteria for PHP projects. The reviewer agent loads this when `.php` files are in the diff.

## Stack identification

Check `composer.json` for:
- PHP version constraint (`"php": "^8.1"` etc.)
- Framework: Laravel (`laravel/framework`), Symfony (`symfony/*`), etc.
- Static analysis: PHPStan/Psalm level, if configured
- Test stack pin: read `composer.lock` for the exact PHPUnit / mock-library version — mock semantics differ across majors and the manifest range does not settle them

**Framework and version sections are gated on the stack actually found.** The Laravel-specific, Symfony-specific, and PHP 8.x sections below apply only when `composer.json` shows that framework or a PHP floor that allows those features. On a legacy codebase (CakePHP 2.x on PHP 5/7-era constraints) they MUST be skipped rather than waived item by item — roughly half this checklist is theirs.

## Type safety

- Missing `declare(strict_types=1)` at top of file
- Loose comparisons (`==` vs `===`) — especially dangerous with `0`, `""`, `null`, `false`
- Missing return types, especially on public methods
- Nullable types without null checks before use
- Union type mishandling: checking for one variant but not others
- `mixed` used where a more specific type is possible
- Implicitly nullable parameters deprecated in 8.4: `function foo(T1 $a = null)` should be `?T1 $a = null`
- Enum misuse: mutable state in enums, using strings/ints where backed enums belong
- Readonly property/class misuse: attempting to modify after initialization
- `never` return type misuse: function that actually returns something
- Property hooks (8.4): virtual properties with expensive computations in get hooks called in loops
- Asymmetric visibility (8.4): set-visibility wider than get-visibility (invalid)

## Null safety

- Null dereference paths: method calls on potentially null values
- Missing null coalescing (`??`) or nullsafe operator (`?->`)
- Nullable parameter defaults that propagate null deeper than expected
- `empty()` hiding type errors (it accepts undefined variables without warning)
- `empty()` on object properties with `__isset` — surprising behavior
- Chained nullsafe with side effects: `$obj?->method()` still evaluates args

## Security

- **SQL injection** — Even with ORMs: raw queries, dynamic column/table names, `whereRaw()` with user input
- **XSS** — Unescaped output in views/templates, especially in Blade `{!! !!}`
- **Command injection** — `exec()`, `shell_exec()`, `system()`, `passthru()`, `proc_open()` with unsanitized input
- **Unsafe deserialization** — `unserialize()` on user-controlled data (use `json_decode()` instead)
- **Path traversal** — User input in file paths without basename/realpath validation
- **Hardcoded secrets** — API keys, passwords, tokens in source code
- **Mass assignment** — Missing `$fillable` or `$guarded` on Eloquent models
- **CSRF** — Missing CSRF token verification on state-changing routes
- **SSRF** — User-controlled URLs passed to `file_get_contents()`, `curl`, or HTTP clients without allowlist
- **Header injection** — User input in `header()` calls without newline stripping
- **XML External Entity (XXE)** — `libxml_disable_entity_loader()` not called (pre-8.0), or LIBXML_NOENT flag
- **Insecure randomness** — `rand()`, `mt_rand()`, `array_rand()` for security-sensitive values instead of `random_int()`/`random_bytes()`
- **Open redirect** — Redirecting to user-supplied URL without domain validation
- **SQL injection via column/table names** — PDO doesn't bind identifiers; must whitelist
- **Regex DoS (ReDoS)** — User input in regex patterns without `preg_quote()`
- **File upload** — Missing MIME validation, trusting client extension, no size limits
- **Session fixation** — Not regenerating session ID after authentication (`session_regenerate_id()` or `$request->session()->regenerate()`)

## Error handling

- Swallowed exceptions: empty `catch` blocks or catch-and-log-only for critical errors
- Overly broad `catch (\Exception $e)` or `catch (\Throwable $e)` hiding specific errors
- Missing error context in rethrows: `throw new AppException('failed')` loses the original stack
- Inconsistent error response shapes across API endpoints
- `trigger_error()` with `E_USER_ERROR` deprecated in 8.4 — use exceptions
- Missing `previous` exception in rethrows: `throw new AppException('msg', 0, $e)`
- Error handler that returns `false` without understanding the severity
- Production code using `@` error suppression operator

## Dependency injection

- Service locator anti-pattern: `app()` or `Container::get()` inside business logic
- Hidden dependencies via static method calls (facades are fine if the team uses them intentionally)
- Constructor with 5+ dependencies suggesting SRP violation
- Injecting concrete implementations instead of interfaces (coupling to implementation)

## PSR compliance

- PSR-4: Class name and namespace match the file path and directory structure
- PSR-12: Deviations that affect readability (not formatting nitpicks — that's PHP-CS-Fixer's job)
- PSR-7/PSR-15: Middleware contract violations (if applicable)
- PSR-3: Logger interface — `$context` array instead of string interpolation in messages
- PSR-6/PSR-16: Cache interface violations — not handling cache misses (null vs false)
- PSR-11: Container interface — catching `NotFoundExceptionInterface` instead of checking `has()`
- PSR-18: HTTP client — not handling `ClientExceptionInterface` properly

## Laravel-specific

- **N+1 queries** — Relationships accessed in loops without `with()` eager loading; enable `Model::preventLazyLoading()` in non-production
- **Missing authorization** — Controller actions without `$this->authorize()`, Gate check, or policy; Form Request `authorize()` returning `true` unconditionally
- **Validation gaps** — Using `$request->all()` instead of `$request->validated()`; missing `nullable` on optional fields; inline validation instead of Form Request classes for complex rules
- **Raw queries** — `DB::raw()`, `whereRaw()`, `selectRaw()` without parameter binding
- **Column name injection** — User input in `orderBy()`, `groupBy()`, `select()` without whitelist
- **Mass assignment** — `$guarded = []` (allows everything); sensitive columns not excluded from `$fillable`
- **Queue/Job** — Missing `$tries`, `$timeout`, `$backoff` on jobs; no `failed()` method; no idempotency for retried jobs
- **Middleware** — Auth middleware missing on routes that need it; CORS misconfiguration; rate limiting absent on public endpoints
- **Eloquent** — Using `chunk()` instead of `chunkById()` when modifying records; `get()` + `count()` instead of `exists()`; selecting all columns when only some needed

## Symfony-specific

- **Missing `#[IsGranted]`** or `denyAccessUnlessGranted()` on controller actions
- **Form type** — Missing CSRF protection (`csrf_protection: true` is default but can be disabled)
- **Voter** — `ACCESS_ABSTAIN` when should be `ACCESS_DENIED`; missing voter for new entity types
- **Doctrine** — Lazy-loaded associations in loops (use `fetch: EAGER` or DQL join); missing cascade/orphanRemoval on OneToMany; flushing inside loops instead of batch flush
- **Service definitions** — Public services that should be private; missing autowire/autoconfigure

## Test doubles (PHPUnit)

- **`->method('x')` on a mock whose `setMethods()` list omits `x`** — errors the whole test at setup under phpunit-mock-objects 3.x rather than silently passing; under other majors the stub silently returns null. Either way, a new public method needs adding to every double of its class.
- **Bare `->with()` with no argument constraints** — supplies zero constraints and therefore asserts nothing about arguments; it reads as coverage in every report and can never fail on a wrong argument.
- **Partial mocks pinning a method list** — `setMethods()`/`onlyMethods()` freezes which methods are stubbed vs real; a class gaining a method is a ripple site in every test that doubles it (see Ripple effects).

## Performance

- **N+1 queries** — Relationships/associations loaded inside loops without eager loading (applies to any ORM)
- **Unbounded queries** — Missing `LIMIT` on queries that could return thousands of rows
- **String concatenation in loops** — Using `.=` in tight loops instead of `implode()` or array building
- **Regex in hot paths** — `preg_match()` inside loops when `str_contains()`/`str_starts_with()` suffices
- **Inefficient array operations** — `array_merge()` inside loops (quadratic); use spread operator or `array_push()`
- **Missing database indexes** — New columns used in `WHERE`/`ORDER BY` without migration adding index
- **Memory** — Loading large datasets with `get()` instead of `lazy()`/`cursor()`/`chunk()`
- **Serialization** — `serialize()`/`unserialize()` for caching when `json_encode()`/`json_decode()` is faster and safer

## PHP 8.x modern features review

- **Deprecated functions** — `get_class()` without args (8.3), `assert_options()` (8.3), `utf8_encode()`/`utf8_decode()` (8.2)
- **Implicit nullable** — `function f(Type $x = null)` deprecated in 8.4, use `?Type $x = null`
- **Dynamic properties** — Deprecated in 8.2; classes need `#[AllowDynamicProperties]` or should use `__get`/`__set`
- **String `${}` interpolation** — `"${var}"` deprecated in 8.2; use `"{$var}"` or simple `"$var"`
- **Readonly promotion** — Not using constructor promotion with readonly where appropriate
- **Match vs switch** — `switch` with return values where `match` expression is cleaner and safer (exhaustive)
- **Named arguments** — Breaking changes when renaming parameters on public API methods (callers using named args break)
- **First-class callables** — Using string function names (`'strlen'`) instead of `strlen(...)` syntax

## Ripple effects (PHP-specific)

- **Changed method signatures** → `grep -r "methodName(" --include="*.php"` for callers
- **Changed interface contracts** → Check all implementations
- **Changed abstract class methods** → Check all subclasses
- **Changed route definitions** → Check middleware, controllers, and frontend API consumers
- **Changed config keys or env vars** → Check usage and deployment configs
- **Changed database migrations** → Check models, queries, and seeders for affected tables/columns
- **Changed event/listener contracts** → Check all listeners for the event
- **Changed enum cases** — Check all match expressions and comparisons against the enum
- **Changed constructor promoted properties** — Check all instantiation sites
- **Changed return types** — Check all callers that use the return value
- **Changed exception types** — Check all catch blocks for the old exception type
- **New public methods on a class doubled in tests** — Check every test double's `setMethods()`/`onlyMethods()`/partial-mock configuration for that class
