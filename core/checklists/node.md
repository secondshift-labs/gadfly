---
applies-to:
  - "server-side Node *.js and *.ts files, which also load the TypeScript checklist"
---

# Node.js Review Checklist

Stack-specific review criteria for Node.js projects. The reviewer agent loads this when server-side `.js`/`.ts` files are in the diff (not browser/component code).

## Stack identification

Check `package.json` for:
- `"type": "module"` vs CommonJS (default) — affects import/require and file extensions
- Runtime: Node version constraint (`"engines"`), Bun, Deno
- Framework: Express, Fastify, Hono, Koa, NestJS, etc.

## Module system

- **ESM/CJS mismatch** — `require()` in an ESM package or `import` in CJS without proper interop. Check `"type"` field in `package.json` and file extensions (`.mjs`/`.cjs`).
- **Barrel file bloat** — Re-exporting everything from `index.ts` pulls in modules that aren't needed. Check if new exports from barrel files drag in heavy dependencies for consumers that don't use them.
- **Dynamic `require()` with variable paths** — Prevents bundling, tree-shaking, and static analysis; potential security risk if the path includes user input.
- **Missing `node:` protocol prefix** — `require('fs')` vs `require('node:fs')`; the latter is unambiguous and prevents dependency confusion attacks where a malicious package claims a built-in name.

## Async patterns

- **Unhandled promise rejections** — `async` functions called without `await` or `.catch()`. Missing `await` in try/catch makes the catch block useless.
- **`forEach` with async** — Does NOT await callbacks. Use `for...of` or `Promise.all(arr.map(...))`.
- **Error-first callbacks mixed with promises** — Wrapping callbacks in `new Promise` without proper error forwarding.
- **Missing `AbortController` / timeout** — Long-running operations (HTTP requests, DB queries, file reads) without cancellation or timeout. One hung request shouldn't block the process.
- **Unhandled stream errors** — Piped streams where an error on the source doesn't propagate. Always attach error handlers or use `pipeline()`.
- **Event emitter memory leaks** — Adding listeners without removing them, especially in request handlers. Check for `MaxListenersExceededWarning` potential.
- **Sequential await in loops** — `for` loop with `await` inside when calls are independent. Should be `Promise.all` or batched to run concurrently.
- **Floating promises** — Promise-returning function called without `await` and without storing or returning the promise. The result is silently discarded.
- **`Promise.all` without error isolation** — One rejection kills all results. Consider `Promise.allSettled` when partial results are acceptable.
- **Async resource cleanup** — Missing `finally` blocks for cleanup of DB connections, temp files, locks, or other resources acquired in the try block.

## Error handling

- **Swallowed errors** — `catch (e) { console.log(e) }` in production code. Errors need to propagate or be handled meaningfully.
- **Missing `error` event handler on EventEmitters** — Crashes the process.
- **Unhandled rejection in middleware** — Express/Fastify: async route handlers that throw without `next(err)` or a wrapper. Check if the framework version handles async errors natively.
- **Thrown non-Error objects** — `throw 'string'` or `throw { message }` instead of `throw new Error()` loses the stack trace and breaks error handling conventions.
- **Error class hierarchy** — Custom errors should extend `Error` and set the `name` property for proper `instanceof` checks and serialization.
- **Uncaught exception handler doing async work** — `process.on('uncaughtException')` handler must be synchronous; the process should exit after cleanup. Doing async work here is unreliable.
- **Missing error codes** — Operational errors should have machine-readable codes (e.g., `error.code = 'INVALID_TOKEN'`), not just human-readable messages, so callers can branch on them.
- **Express error middleware signature** — Must have exactly 4 parameters `(err, req, res, next)` or Express won't recognize it as error-handling middleware.

## Security

- **Path traversal** — User input in `fs.readFile()`, `path.join()`, etc. without `path.resolve()` + boundary check.
- **Prototype pollution** — Deep merge/clone utilities that don't guard against `__proto__`, `constructor`, `prototype` keys.
- **Command injection** — `child_process.exec()` with string interpolation. Use `execFile()` or `spawn()` with argument arrays.
- **Regex DoS (ReDoS)** — User input passed to `new RegExp()` or regex with catastrophic backtracking.
- **Sensitive data in logs** — Request bodies, auth tokens, PII logged at info/debug level.
- **Mass assignment / over-posting** — Accepting full `req.body` into DB operations (e.g., `Model.create(req.body)`) instead of picking allowed fields. Attackers can set admin flags or internal fields.
- **Missing request payload size limits** — No `body-parser` limit or framework equivalent allows memory exhaustion. Set explicit `limit` option on body parsing middleware.
- **Timing attacks on string comparison** — Using `===` for secret/token comparison instead of `crypto.timingSafeEqual()`. Equality short-circuits on first mismatch, leaking information.
- **Insecure randomness** — `Math.random()` for tokens, session IDs, or secrets instead of `crypto.randomUUID()` or `crypto.randomBytes()`.
- **Missing HTTP security headers** — No Helmet or manual security headers (CSP, HSTS, X-Content-Type-Options, X-Frame-Options). Especially important for apps serving HTML.
- **Disabled TLS certificate validation** — `NODE_TLS_REJECT_UNAUTHORIZED=0` or `rejectUnauthorized: false` in production code. Disables all certificate checks including MITM protection.
- **SQL injection via template literals** — Raw SQL with `${variable}` interpolation instead of parameterized queries. ORMs usually prevent this, but raw query escape hatches are vulnerable.
- **Denial of service via JSON parsing** — Deeply nested JSON objects can block the event loop. Validate payload depth or use streaming JSON parsers for untrusted input.
- **Missing CORS configuration** — Wildcard `*` origin in production, or missing CORS entirely when needed by browser clients. Credentials mode and `*` are mutually exclusive.
- **JWT stored in localStorage** — Vulnerable to XSS. Prefer httpOnly cookies for token storage.

## Performance

- **Event loop blocking** — Synchronous `fs` methods (`readFileSync`, `writeFileSync`), `JSON.parse` on large payloads, or CPU-heavy computation in request handlers. Use worker threads or offload to a queue.
- **Unbounded concurrency** — `Promise.all` on thousands of items without batching (e.g., thousands of DB queries or HTTP calls simultaneously). Use a concurrency limiter like `p-limit` or batch manually.
- **Missing connection pooling** — Creating new DB or HTTP connections per request instead of reusing pools. Check for `new Pool()` vs per-request `new Client()`.
- **Large payload buffering** — Reading entire request body or file into memory instead of streaming. Watch for `Buffer.concat()` or collecting stream chunks into an array.
- **Inefficient regex on hot paths** — Backtracking regex on user input or large strings in request handlers. Compile regex once outside the handler.
- **Unnecessary middleware on hot paths** — Body parsing, session lookup, auth on routes that don't need them (e.g., health check, metrics endpoints).
- **Missing response compression** — No gzip/brotli for API responses. Better to delegate to a reverse proxy, but the app should at least not prevent it.
- **`delete` operator on hot objects** — Deoptimizes V8 hidden classes. Prefer setting the property to `undefined` if the key must remain.
- **Creating functions inside loops/request handlers** — Repeated allocation of closures that could be hoisted to module scope or outside the loop.

## Memory leak patterns

- **Growing caches without eviction** — Module-level `Map` or object used as cache without TTL, LRU, or size bound. Grows forever under load.
- **Closures capturing large scope** — Inner function referencing one variable keeps the entire parent scope alive in memory.
- **Unbounded arrays/maps in module scope** — Pushing to a module-level array per request without cleanup or rotation.
- **`setInterval` without `clearInterval`** — Timers that outlive their purpose, especially timers set in error-recovery paths or request handlers.
- **Detached promises** — Promises that never resolve or reject, holding their callback chain and closed-over variables in memory forever.
- **Event listeners not removed** — Adding listeners in request handlers or on long-lived objects without corresponding removal.
- **Global state accumulating per-request data** — Module-level variables that grow with each request (connection maps, request logs, etc.).
- **`Buffer.alloc` vs `Buffer.allocUnsafe`** — `allocUnsafe` may expose old memory contents if the buffer is not fully written before being sent.

## Process and resource management

- **Graceful shutdown** — SIGTERM/SIGINT handlers that close connections and drain requests. Missing this causes dropped requests on deploy.
- **File descriptor leaks** — Opened files/sockets not closed in error paths.
- **Missing health check endpoint** — No `/health` or `/ready` route for orchestrators (Kubernetes, ECS, etc.) to probe. Liveness and readiness should be separate.
- **Synchronous operations at startup vs. request time** — `readFileSync` is acceptable at boot for loading config/certs, but not inside request handlers. Check the calling context.
- **Missing request ID propagation** — No correlation ID threaded through the async call chain for debugging distributed requests. Check for `AsyncLocalStorage` usage or middleware that sets a request ID.
- **Hardcoded ports/hosts** — Not reading from environment variables, which blocks containerization and multi-environment deployment.
- **Missing `npm ci` in CI** — Using `npm install` in CI pipelines, which can update the lockfile and produce non-deterministic builds.

## Framework-specific

- **Express: `express.json()` without size limit** — Default is 100kb but should be explicit. Use `express.json({ limit: '10kb' })` or similar based on expected payload size.
- **Express: missing `trust proxy` setting** — Rate limiters, IP logging, and `req.ip` break behind reverse proxies (nginx, ALB, CloudFront) without `app.set('trust proxy', ...)`.
- **Express: route parameter pollution** — `?param=a&param=b` creates an array; handler expects a string. Validate or take first element.
- **Fastify: not using schema validation** — Fastify's built-in JSON Schema validation is both a security and performance feature. Skipping it wastes the framework's main advantage.
- **Fastify: sync route handlers** — Fastify expects async handlers or explicit `reply.send()`. Sync handlers with callback style are an anti-pattern.
- **NestJS: circular dependency injection** — `forwardRef()` usage indicates an architecture smell. Refactor to break the cycle.
- **Middleware ordering** — Auth and rate-limiting must come before body parsing; CORS before route handlers; error handler must be registered last in Express.

## Dependency management

- **Pinned vs. range versions** — `^` allows minor bumps that can break; critical dependencies should be pinned in production apps. Use a lockfile and consider exact versions for deployment-critical packages.
- **Missing lockfile** — `package-lock.json` (or `yarn.lock`, `pnpm-lock.yaml`) not committed to the repository. Builds become non-deterministic.
- **Unused dependencies** — Packages in `dependencies` that aren't imported anywhere. Increases install time, image size, and attack surface.
- **Dev dependencies in production** — Packages that should be in `devDependencies` (test frameworks, linters, build tools) listed under `dependencies`, bloating production images.
- **Native addon compatibility** — Packages with native bindings (`node-gyp`) may fail across platforms or architectures (e.g., ARM vs x86, Linux vs macOS).

## Ripple effects (Node-specific)

- **Changed exports** → Check all importers, especially if the module is shared across packages in a monorepo
- **Changed middleware signature or order** → Check the route/middleware chain
- **Changed environment variables** → Check `.env.example`, Docker configs, CI, deployment manifests
- **Changed package.json scripts** → Check CI pipelines and documentation that reference them
- **Changed API response shapes** → Check frontend consumers and API documentation
- **Changed dependency versions** → Check for breaking changes in changelogs, especially for major version bumps. Verify lockfile is updated consistently.
