---
applies-to:
  - "*.ts"
  - "*.tsx"
---

# TypeScript Review Checklist

Stack-specific review criteria for TypeScript projects. The reviewer agent loads this when `.ts`/`.tsx` files are in the diff.

This checklist focuses on type system usage — runtime behavior issues are covered by the Node, Vue, or other relevant checklists.

## Stack identification

Check `tsconfig.json` for:
- `"strict": true` — if false, many of these checks become more critical
- `"noUncheckedIndexedAccess"` — affects array/object access safety
- `"exactOptionalPropertyTypes"` — affects `undefined` vs missing distinction
- `"verbatimModuleSyntax"` — affects import/export style
- `"noUncheckedSideEffectImports"` (TS 5.6) — validates side-effect-only imports resolve to real modules
- `"isolatedDeclarations"` (TS 5.5) — affects `.d.ts` generation; requires explicit return types on exports
- `"erasableSyntaxOnly"` (TS 5.8) — for Node.js `--experimental-strip-types` compatibility; disallows enums, parameter properties, namespaces
- `"allowImportingTsExtensions"` — affects module resolution style
- Target/module settings mismatch — e.g., `ESNext` target with `CommonJS` module can produce surprising output

## Type safety escapes

- **`any` usage** — Every `any` is a gap in type safety. Flag new `any` unless there's a clear reason (third-party lib with no types, genuinely dynamic data). Prefer `unknown` for "I don't know the type" and narrow from there.
- **`as` type assertions** — Lying to the compiler. Flag `as` that narrows types without a runtime check. `as unknown as T` is almost always wrong.
- **`!` non-null assertions** — `obj!.property` suppresses null checks. Flag unless the non-null condition is guaranteed by a check the compiler can't see (and add a comment explaining why).
- **`@ts-ignore` / `@ts-expect-error`** — Should have a comment explaining why. `@ts-expect-error` is preferred (it errors when the suppression is no longer needed).
- **`// eslint-disable`** — Check that the disable is scoped (next-line, not whole-file) and has a reason.
- **`satisfies` misuse** — Using `satisfies` where a type annotation is needed. `satisfies` validates compatibility but doesn't narrow the variable's type — the variable keeps its inferred type.
- **Type-only imports used as values** — Importing a type and trying to use it at runtime. This compiles away to nothing and causes runtime errors.
- **`Function` type** — As bad as `any` for callables. Use specific signatures like `(arg: string) => void` instead of the bare `Function` type.

## Type design

- **Stringly-typed APIs** — Functions taking `string` where a union type (`"success" | "error"`) or enum would catch mistakes at compile time.
- **Overly broad types** — `Record<string, any>` or `object` where a specific interface exists or should be created.
- **Optional vs nullable confusion** — `prop?: string` (may be missing) vs `prop: string | null` (present but empty) vs `prop: string | undefined` (present but unset). These have different semantics.
- **Discriminated unions without exhaustive checks** — Switch/if chains on a union type's discriminant that don't handle all variants. Use `never` assertion for exhaustiveness: `const _exhaustive: never = value`.
- **Generic constraints too loose** — `<T>` where `<T extends SomeBase>` would catch misuse at call sites.
- **Branded/opaque types missing validation** — `type UserId = string & { __brand: 'UserId' }` without a constructor/factory that validates the input. The brand is only useful if creation is controlled.
- **`Record<string, T>` vs `Map<string, T>`** — `Record` allows any string key access without `undefined` in the result type; `Map` is safer for dynamic keys because `.get()` returns `T | undefined`.
- **Overloads with implementation signature exposed** — The implementation signature should not be callable externally. Check that overloads are ordered most-specific first.
- **Return type inference on public APIs** — Exported functions should have explicit return types. This prevents accidental API surface changes and speeds up compilation with `isolatedDeclarations`.
- **Utility type misuse** — `Partial<T>` making everything optional when only some fields should be. `Omit<T, 'key'>` silently succeeding when `'key'` doesn't exist in `T` (it doesn't check).
- **`void` vs `undefined` return** — `void` means "don't use the return value"; `undefined` means it explicitly returns `undefined`. Callbacks typed as `() => void` can return anything — this is intentional but surprising.
- **Interface vs type alias** — Interface for extendable contracts (declaration merging is intentional); type for unions, intersections, mapped types. Watch for inconsistent usage within a codebase.

## Common type errors

- **Indexed access without narrowing** — `arr[i]` returns `T` when it should return `T | undefined` (unless `noUncheckedIndexedAccess` is on). This hides out-of-bounds bugs.
- **Structural typing surprises** — Extra properties passing type checks when you expect exact shapes. Use `satisfies` for exact checks where needed.
- **Promise type mismatches** — Function returns `Promise<T>` but a code path returns `T` (missing `await`) or `Promise<Promise<T>>` (double-wrapping).
- **Enum pitfalls** — Numeric enums allowing any number at runtime. Prefer `as const` objects or string unions.
- **`in` operator narrowing pitfalls** — `'prop' in obj` narrows to `{ prop: unknown }`, not the expected specific type. Combine with type guards for precise narrowing.
- **Truthiness narrowing on `0` and `""`** — `if (value)` fails to handle falsy-but-valid values. Use `value !== undefined && value !== null` or `value != null` instead.
- **`Object.keys()` returns `string[]`** — Not `(keyof T)[]`. Using the result to index back into the object requires an assertion or a helper. This is by design (structural typing means extra keys may exist).
- **`JSON.parse()` returns `any`** — Parsed values should be validated (zod, io-ts, etc.) or narrowed with type guards, not directly used as typed data.
- **Type guard functions returning wrong predicate** — `function isString(x: unknown): x is string` that doesn't actually validate correctly. The compiler trusts the annotation unconditionally.
- **`Array.isArray()` widening** — `Array.isArray(x)` narrows to `any[]` in some contexts, losing the original type information.
- **Spread operator type loss** — `{...obj, prop: value}` can lose `readonly` modifiers and narrow types unexpectedly.
- **`typeof` check on class instances** — `typeof instance === 'object'`, not the class name. Use `instanceof` for class discrimination.

## Generic patterns

- **Unnecessary type parameters** — `<T>(x: T): T` where the generic isn't constraining anything meaningful. The official TS docs call this out as a common mistake.
- **Type parameters that appear only once** — `<T>(x: T): void` doesn't need a generic; just use the constraint directly (e.g., `(x: SomeBase): void`).
- **Generic defaults hiding errors** — `<T = any>` effectively opts out of type checking at call sites that don't specify `T`.
- **Inference vs explicit type arguments** — Overriding inference with explicit type args when inference would be more correct. Unnecessary explicit args add noise and can mask issues.
- **Constrained generics with conditional returns** — `<T extends A | B>` with conditional runtime logic that should be separate overloads instead.
- **Generic type parameter naming** — Single letters (`T`, `U`, `K`, `V`) for simple cases; descriptive names (`TResult`, `TKey`) for complex generics with multiple parameters.

## TypeScript 5.x features

- **`satisfies` operator** (5.0) — Validates type compatibility without widening. Check: are they using `as` where `satisfies` would be more appropriate (safer)?
- **`const` type parameters** (5.0) — `<const T>` infers literal types instead of widening. Check: is it used where literal inference matters (e.g., routing tables, config objects)?
- **Decorator metadata** (5.0/5.2) — Stage 3 decorators are available. Check: mixing legacy (`experimentalDecorators`) and Stage 3 decorators in the same project causes silent breakage.
- **`using` declarations** (5.2) — `using` and `await using` for explicit resource management via `Symbol.dispose`. Check: resources that should be disposed but aren't using `using`.
- **`import type` / `import { type }` inline** — Check consistency with `verbatimModuleSyntax`. Mixing styles in the same file is confusing.
- **`NoInfer<T>`** utility type (5.4) — Prevents inference from a specific position in a generic. Check: complex generic functions where inference picks the wrong type from multiple candidates.
- **`isolatedDeclarations`** (5.5) — Requires explicit return types on exported functions for parallel `.d.ts` generation. Check: if enabled, all exports must have annotations.
- **Regular expression syntax checking** (5.5) — TS now validates regex syntax in `/pattern/` literals. Check: regex patterns are correctly typed and valid.
- **`--erasableSyntaxOnly`** (5.8) — Only allows syntax that can be erased (no enums, no parameter properties, no namespaces). Check: if targeting Node.js strip-types mode.

## Performance considerations

- **Deep conditional types** — Recursive conditional types can blow up compilation time. Flag deeply nested `extends ? :` chains.
- **Large union types** — Unions with 100+ members cause slow type checking. Consider alternatives like branded strings or lookup objects.
- **Complex mapped types on large objects** — `{ [K in keyof LargeType]: ... }` can be expensive. Check if the transformation is actually necessary.
- **Interface over intersection for extension** — `interface B extends A` is faster than `type B = A & { ... }` because interfaces are cached by the compiler.
- **Avoiding `any` for performance** — Counterintuitively, `any` can slow down type checking because it disables caching optimizations in the compiler.
- **Barrel file re-exports** — `export * from` in `index.ts` files forces loading entire dependency trees. Prefer named exports for tree-shaking.
- **Type-only imports for faster builds** — `import type` can be stripped without evaluating the module, speeding up bundling and compilation.
- **Excessive type-level computation** — Template literal types generating huge unions (e.g., `` `${A}${B}${C}` `` where each is a large union) can freeze the compiler.

## Strict mode and migration

- **Incremental strict mode adoption** — `strict: false` with individual flags enabled. Check that new code doesn't rely on lax settings that will break when full `strict` is enabled.
- **`strictNullChecks` implications** — The single most impactful strict flag. New code should be written as if it's on, even if the project hasn't enabled it yet.
- **`strictFunctionTypes`** — Enables contravariant parameter checking. Code that assigns `(animal: Animal) => void` to `(dog: Dog) => void` will break when enabled.
- **`useUnknownInCatchVariables`** — `catch (e)` gives `unknown` instead of `any`. Check: new catch blocks should narrow `e` before using it.
- **`noImplicitOverride`** — Subclass methods overriding a parent must use the `override` keyword. Check: missing `override` on intentional overrides.

## Declaration and module patterns

- **Missing `export type`** — Types re-exported without `type` keyword cause runtime imports of empty modules. Use `export type { Foo }` for type-only exports.
- **Circular type dependencies** — Types importing each other across module boundaries. Usually a sign that a shared types file should be extracted.
- **Declaration merging surprises** — Interfaces merge, types don't. Accidental interface merging across files can add unexpected properties.

## Ripple effects (TypeScript-specific)

- **Changed type definitions or interfaces** → Check all importers. `as` casts may hide breakage that the compiler won't catch.
- **Changed generic constraints** → Check all call sites — they may rely on the old, looser constraint.
- **Changed `tsconfig.json` compiler options** → Can cause new errors across the entire codebase. Flag strictness changes.
- **Changed barrel file exports** → Check for circular dependency introduction and tree-shaking impact.
- **Changed function return types** → Even if explicit, downstream code using `ReturnType<typeof fn>` or type inference will be affected.
- **Added/removed overloads** → Call sites may resolve to a different overload after the change.
- **Changed `satisfies` to `as` or vice versa** → Different type narrowing behavior downstream; `as` asserts while `satisfies` only validates.
