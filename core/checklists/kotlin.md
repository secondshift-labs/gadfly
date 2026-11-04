---
applies-to:
  - "*.kt"
  - "*.kts"
---

# Kotlin Review Checklist

Stack-specific review criteria for Kotlin/JVM projects. The reviewer agent loads this when `.kt` / `.kts` files are in the diff.

## Stack identification

Check `build.gradle.kts` / `gradle/libs.versions.toml` for:
- Kotlin version and `jvmToolchain`; whether `kotlin("plugin.spring")` / `kotlin("plugin.jpa")` are applied (they make `@Configuration`/entity classes `open` — a missing plugin shows up as `@Bean` finality warnings).
- Framework: **Spring Boot** (modern default), **Dropwizard**, or both in one process (common here). Spring generation matters: Boot 3 / Spring 6 (modern) vs Spring 5 (legacy).
- Persistence: **jOOQ + Flyway** (typed DSL), with **R2DBC** for the reactive/coroutine services vs blocking JDBC/Hibernate in legacy ones.
- Test stack: **JUnit 5 + MockK + Kotest** matchers; `kotlinx-coroutines-test`.

## Error handling

- **Throw exceptions; never `Result<T>` or Arrow `Either`.** This is a hard project convention. Flag a new public API that returns `kotlin.Result<T>`/`Either` for error or control flow. (Plain data wrappers like `PaginatedResult<T>` are not this — they carry query results, not success/failure.)
- **Custom exceptions extend a per-service `sealed class`/`sealed interface` base.** A new exception type should join the service's existing hierarchy, not be a bare `RuntimeException`. A new subtype must be mapped (see next).
- **HTTP mapping lives in `@RestControllerAdvice`** (`ApiExceptionHandler`), one `@ExceptionHandler` per exception type → status + structured error response. Flag exceptions mapped inline in a controller, and flag a new sealed-exception subtype with no handler entry (it will fall through to a generic 500).
- **Validation errors carry a structured `details`/`FieldErrorDetail` list**, not a concatenated message string.
- **Don't swallow exceptions.** An empty or log-only `catch` that drops the error, especially inside a transaction (a swallowed exception there causes a silent partial commit/rollback). Let it propagate unless there's a documented reason. (detekt's `SwallowedException`/`TooGenericExceptionCaught` are off here, so the reviewer must catch this.)
- **`require`/`check` for preconditions** — `require(...)` (→ `IllegalArgumentException`) for arguments, `check(...)` (→ `IllegalStateException`) for state; a custom domain exception for business-rule violations. Flag manual `if (x) throw IllegalArgumentException(...)` that `require` expresses more clearly.

## Null safety

- **`!!` is rare and discouraged in production code.** It's near-absent in the newer services (a handful remain in older modules). Flag a **new** `!!` in `src/main` and ask for `?:`, `requireNotNull`/`checkNotNull`, or a redesign — don't treat existing ones as blocking.
- **Elvis-then-throw for missing required values** — `repo.findById(id) ?: throw ResourceNotFoundException(id)` is the house idiom. Flag silently returning `null`/a default where the absence is actually an error.
- **`?.let { }` / `?.takeIf { }?.let { }`** for optional transform/filter chains. Prefer these over `if (x != null)` ladders.
- **Platform types from Java interop** — a value crossing from Java is platform-typed (`T!`); pin its nullability explicitly at the boundary rather than letting it flow unchecked into Kotlin code.

## Immutability and data classes

- **`val` over `var`** — `var` should be near-absent from domain logic (acceptable only in localized config/accumulator setup). Flag a `var` that a `val` + transformation would replace.
- **`data class` for DTOs, entities, requests/responses**; immutable updates via `.copy()`. Flag a mutable holder class where a data class fits.
- **Immutable collections by default** — `listOf`/`setOf`/`mapOf` and `buildList { }` for conditional assembly. Flag a function that returns `MutableList`/`MutableMap` as its public type, or exposes a `mutableListOf` it keeps mutating.
- **`@JvmInline value class`** for single-field domain wrappers (ids, typed strings) instead of raw `String`/`Long` — improves type safety at no runtime cost.

## Idioms

- **Scope functions** — `?.let` for null-safe transforms is the dominant idiom; `apply`/`run`/`with`/`also` are used sparingly. Flag nested/overlapping scope functions that obscure the data flow more than a plain expression would.
- **Sealed types + exhaustive `when`** — model closed outcome sets as a `sealed interface`/enum and `when` over them with no `else`, so the compiler flags an unhandled case. Flag string-state comparisons (`status == "RUNNING"`) where an enum/sealed type belongs, and an `else ->` on a sealed/enum `when` that silently absorbs new variants.
- **Extension functions are top-level**, not in companion objects — mappers like `Record.toEntity()` / `Entity.toResponse()` live as top-level `fun` (often `internal` for jOOQ-record → entity, `public` for entity → response). Flag mapper logic stuffed into a companion object.
- **Companion objects for constants/factories**; the house logger style is top-level rather than a companion `val` (see Logging).

## Coroutines and concurrency

- **`suspend` is contagious and propagated end-to-end** — controller → service → repository are all `suspend` in the reactive services. Flag a blocking call sneaking into a suspend chain.
- **Bridge reactive results, don't block** — jOOQ-over-R2DBC returns `Publisher`s; bridge with `awaitFirstOrNull()` / `awaitSingle()` / `.asFlow().toList()`. **Flag `.block()` / `.blockOptional()` / `runBlocking` in production code** (test-only). `runBlocking` in app code blocks the event-loop thread.
- **Blocking JDBC/Hibernate inside a coroutine** — legacy services use blocking persistence. If blocking I/O runs inside a `suspend` function, it MUST be wrapped in `withContext(Dispatchers.IO)`; flag blocking calls on the default dispatcher.
- **Structured concurrency for fan-out** — independent work uses `coroutineScope { val a = async { } ... a.await() }`, not `GlobalScope`. Flag `GlobalScope.launch` and orphaned `async` whose result is never awaited.
- **Coroutine tests** use `runTest { }` with `@OptIn(ExperimentalCoroutinesApi::class)` and `coEvery`/`coVerify` for suspend mocks.

## Persistence (jOOQ + Flyway)

- **Programmatic transactions** via `DSLContext.transaction { }` (or the commons-db `transactionContextResult { }` wrapper). Flag `@Transactional` — it isn't the convention here, and mixing it with the reactive stack is a trap.
- **Typed DSL over raw SQL** — use generated table/field constants (`CAMPAIGN.ID.eq(x)`); reserve `DSL.sql`/plain SQL for genuinely DB-specific constructs and call that out.
- **No unbounded fetches** — list queries must bound results (the house pattern is `.limit(requested + 1)` to compute `hasNext` without a second count query, with the limit validated/capped in the controller). Flag a `.fetch()` with no limit on a user-facing path.
- **N+1** — fetching a list then querying per-row in a loop. Use a join or a single batched query.
- **Read-modify-write under concurrency** — `.forUpdate()` inside the transaction before the fetch to avoid lost updates.
- **Record → entity mapping** via extension functions into immutable data classes; flag leaking raw jOOQ `Record`s out of the repository layer.

## Spring DI and configuration

- **Feature wiring gated with `@ConditionalOnProperty`** so an app only activates (and only needs the secrets for) features it configures. Flag new feature beans wired unconditionally.
- **Config/secrets are per-app, never added to a shared `common` layer** — that widens every app's secret blast radius.

## HTTP API

- **Controllers** — `@RestController @RequestMapping("/v1/<resource>")`, `suspend` methods returning `ResponseEntity<T>`, `@GetMapping`/`@PostMapping` (never `@RequestMapping(method = ...)`).
- **Request/response DTOs are data classes**; response fields carry `@field:Schema(...)` for OpenAPI. Flag a new field with no schema annotation where siblings have them.
- **Validation is explicit and fail-fast in the controller** — validate (limits, date ranges, etc.) and throw `InvalidRequestException` before building the request DTO / calling the service, rather than relying on `@Valid` bean validation. Keep validation out of the service layer.
- **Jackson** — `ObjectMapper` registers the Kotlin module (`registerKotlinModule()` / `jacksonObjectMapper()`); snake_case naming strategy; unknown-property failure disabled. A Dropwizard app must `registerKotlinModule()` in `run()` or Kotlin data classes deserialize incorrectly.
- **Pagination is cursor-based** (opaque cursor + `hasNext`), not offset-based.

## Logging

- **Top-level `private val logger = KotlinLogging.logger { }`** (`kotlin-logging`) is the house style — preferred over a companion-object logger. (The older `companion object : KLogging()` trait also appears in some services and is acceptable; don't churn it.) Flag a raw SLF4J `LoggerFactory.getLogger(...)` in new code.
- **Lambda form** — `logger.warn { "..." }`, `logger.error(ex) { "..." }`. Flag eager string interpolation (`logger.info("... $x ...")`) which builds the string even when the level is disabled.

## Metrics

- **Inject `MeterRegistry` via the constructor** in Spring Boot apps; centralize names/tags in a per-service metrics helper. Flag `Metrics.globalRegistry` / the static `Metrics.counter(...)` facade in application code — it mutates shared global state and breaks tests.
- **Pre-register metrics at construction** (touch each counter/timer in `init {}`), so dashboards don't show "no series" until first emission.
- **Tag names are lowercase `snake_case`; keep cardinality bounded** — never tag with user/account/entity ids or timestamps.

## Testing

- **Kotest matchers, not JUnit asserts** — `shouldBe`, `shouldThrow<T> { }`, `shouldContain`, `shouldHaveSize`. Flag `assertEquals`/`assertTrue` mixed in.
- **Backtick test names** — `` fun `should X when Y`() ``. Flag camelCase (`testFooReturnsBar`) or mixed styles in a file.
- **MockK only — never Mockito.** `every`/`returns` and `coEvery` for suspend; `verify`/`coVerify(exactly = n)`; `slot<T>()` + `capture(slot)` for argument assertions. Flag `relaxed = true` on the unit under test (acceptable only for infrastructure deps).
- **Assert on output, not just mocks** — a test that only `verify`s calls without asserting the returned value is weak; flag it. Also flag assertion-free tests and tautological matchers (`x shouldBe x`).
- **Coroutine tests** — `runTest { }` + `@OptIn(ExperimentalCoroutinesApi::class)`, `coVerify` for suspend mocks.
- **Spring tests** — `@SpringBootTest`/`@SpringJUnitConfig` with `@TestPropertySource` for isolation; MockK mocks supplied via a nested `@TestConfiguration` `@Bean @Primary`. Tests inject dummy per-feature config, never real secrets or the full `common`.

## Security

- **SQL injection** — flag string-interpolated SQL; the typed jOOQ DSL parameterizes by default, so raw interpolated `DSL.sql("... $userInput ...")` is the red flag.
- **Hardcoded secrets** — no tokens/passwords in source or committed properties; config comes from per-app Vault paths.
- **Logging sensitive data** — flag tokens, credentials, or PII inside `logger { }` lambdas.
- **`Random` vs `SecureRandom`** — `kotlin.random.Random` for tokens/keys/ids-with-security-meaning is wrong; use `SecureRandom`.
- **Deserialization** — unknown-property handling and type restrictions on any Jackson `ObjectMapper` that reads untrusted input.

## Style and detekt

- **No wildcard imports**; one declaration per import.
- **Naming** — `PascalCase` types, `camelCase` functions/properties, `UPPER_SNAKE_CASE` const; detekt's naming rules are active.
- **Expression bodies** for one-liners (`fun f() = ...`) over a block with a single `return`.

## Ripple effects (Kotlin-specific)

- **Changed `sealed` hierarchy** → every exhaustive `when` over it must handle the new/removed subtype; a new exception subtype needs a `@RestControllerAdvice` handler. Grep for `when` over the type.
- **Changed `data class` fields** → check `.copy()` call sites, destructuring (`val (a, b) = x`), Jackson (de)serialization shape, and any DB mapping.
- **Changed function from/to `suspend`** → all callers must be in a coroutine context; a newly-`suspend` function called from blocking code won't compile, and a de-`suspend`ed one may now block a thread.
- **Changed public/`internal` visibility or `@JvmStatic`/`@JvmName`** → check Java callers in legacy modules (mixed Java/Kotlin services exist).
- **Changed jOOQ query shape or migration** → regenerate jOOQ sources; check record-mapping extension functions and downstream entities.
- **Changed `@ConfigurationProperties`/`@Value` keys** → update every environment's config and Vault paths; a new required property with no default crashes the app on boot.
- **Changed nullability of a public signature** (`T` ↔ `T?`) → callers' null handling and platform-type assumptions in Java interop.
