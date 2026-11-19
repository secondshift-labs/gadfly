---
applies-to:
  - "*.vue"
---

# Vue Review Checklist

Stack-specific review criteria for Vue projects. The reviewer agent loads this when `.vue` files are in the diff.

## Stack identification

Read the installed Vue version from the lockfile, not the `package.json` range, to determine which section applies. A range such as `"vue": "^2.6.14"` installs 2.7, and an exact pin matches no range pattern. Match on the resolved version:

- 2.7.x → Vue 2.7 (Composition API backport)
- 3.x → Vue 3

Both versions use Composition API with `<script setup>`, but there are important differences noted below.

## General Vue (both versions)

**Reactivity correctness**
- Lost reactivity: destructuring props or reactive objects without `toRefs`
- Raw assignment to reactive arrays (use `.splice()`, `.push()`, or spread)
- Missing `computed` where values derive from reactive state
- `watch` vs `watchEffect` misuse
- Side effects in computed properties or render paths
- Stale closures capturing reactive values in callbacks
- ref unwrapping only works at top level in templates; nested refs in objects render as `[object Object]`
- refs inside reactive arrays/collections are NOT auto-unwrapped (must use `.value`)
- Replacing a `reactive()` object breaks reactivity connection (use `Object.assign` or property-by-property)
- Mutating the raw object instead of the reactive proxy has no effect
- Computed properties returning new objects each time trigger unnecessary downstream effects (return old value when unchanged, Vue 3.4+)
- `onUpdated` callback mutating reactive state causes infinite loops

**Component design**
- Props vs emits contract: are the boundaries clear?
- Slot usage: default vs named, are scoped slots needed?
- Provide/inject: scope leaks, missing default values
- Components doing too much (SRP violation)
- Missing `emits` declaration causes events to fall through as native DOM events (Vue 3)
- `inheritAttrs: false` without explicit `v-bind="$attrs"` silently drops passed attributes
- Multi-root components without explicit `$attrs` binding triggers runtime warning and drops attrs
- Prop mutation: modifying prop values directly instead of emitting events
- Props not validated with type/required/validator when they should be

**Composables**
- Composable called outside `setup()` or `<script setup>` (breaks lifecycle hook registration)
- Composable called after `await` in non-`<script setup>` context (loses component instance)
- Returning `reactive()` from composable instead of plain object of refs (destructuring breaks reactivity)
- Missing cleanup in composables (event listeners, subscriptions not removed in `onUnmounted`)
- Not using `toValue()` to normalize ref/getter/plain-value inputs
- Composable not prefixed with `use` (naming convention)

**Security**
- `v-html` with user-provided content (XSS vector)
- Dynamic `:href` without URL sanitization (`javascript:` protocol injection)
- User-provided strings used in component templates (arbitrary code execution)
- Dynamic `:style` with user input (CSS clickjacking)
- Dynamic event handler bindings (`:onclick`) with user content

**Performance**
- Large lists without virtual scrolling
- Deep reactive wrapping of large immutable datasets (use `shallowRef`/`shallowReactive`)
- Unnecessary component abstractions in hot paths (component instances >> DOM nodes)
- Props instability: passing values that change identity on every render to child components in v-for
- Missing `v-once` for static content that references runtime data but never updates
- Missing `v-memo` for expensive v-for lists where most items don't change
- Element selectors in scoped CSS (slower than class selectors)
- Not using `defineAsyncComponent` for heavy components that aren't immediately needed

**Lifecycle and cleanup**
- Missing cleanup in `onUnmounted`: event listeners, timers, subscriptions
- Stale closures over reactive state in cleanup functions
- Template ref timing: accessing refs before mount
- Lifecycle hooks registered outside synchronous `setup()` execution (won't bind to component)
- `onMounted` won't fire during SSR; code relying on DOM in setup without guard

**Template correctness**
- `v-if` vs `v-show` misuse (frequent toggle = `v-show`, conditional render = `v-if`)
- Missing or non-unique `v-for` keys
- `v-if` and `v-for` on the same element (always wrong)
- Complex expressions in templates instead of computed properties
- Missing `key` on `<template v-for>` wrapper elements

**Design system adherence**

Review this block ONLY when a design-system component/token catalog has been injected into your context (the orchestrator fetches it from the design-system MCP that the grounding step names). No catalog means the DS grounding was intentionally skipped (no DS dependency, or the MCP isn't available) — skip this entire block; MUST NOT guess whether a DS component or token exists. When the catalog is present, flag against that list and do not assert a component or token exists unless it appears there.

- Reimplementing a component the DS already provides — hand-rolled skeleton/loading placeholder, badge, tooltip, avatar, empty-state, chip. Flag it and name the DS component that should be used.
- Hardcoded values where a design token exists — raw `border-radius`, color, spacing, font-size, box-shadow, or z-index literals instead of the token (`var(--...)`). Border-radius and color drift most visibly from the system.
- Partial adoption — using the DS component but overriding its internals with ad-hoc CSS, defeating the token contract.
- Wrong DS layer — mixing legacy and current DS components/tokens where the file's siblings have standardized on one.

**Style guide compliance**
- Single-word component names (conflict with HTML elements)
- Props declared as array of strings without type definitions

**TypeScript (when applicable)**
- Template refs typed without `| null` (accessing before mount)
- Event handlers without explicit `Event` type annotation
- Mutable default values in `withDefaults` not wrapped in factory functions
- `inject()` without handling `undefined` return type
- Using `reactive<T>()` generic instead of interface annotation
- String injection keys instead of typed `InjectionKey` symbols

**Accessibility**
- Missing ARIA attributes on interactive custom elements
- Keyboard navigation gaps (can you tab to it? use it with Enter/Space?)
- Focus management after dynamic content changes
- Screen reader considerations for reactive updates (live regions)
- `aria-hidden="true"` on focusable elements
- Form inputs without associated labels (missing `for`/`id` pairing)
- Placeholders used as sole label (contrast issues, disappears on input)
- Missing focus management on route changes (SPA navigation)
- Buttons without explicit `type` attribute (defaults to submit)

## Vue 2.7 gotchas

These are specific to Vue 2.7's Composition API backport and are easy to miss if you're used to Vue 3:

- **No `defineModel`** — Must use `props` + `emit('update:propName')` pattern manually
- **No `Suspense`** — Async setup is not supported; use async lifecycle hooks instead
- **No `Teleport`** — Use portal-vue or DOM manipulation as workaround
- **`$attrs` behavior** — Does NOT include class/style (they always fall through in 2.x)
- **Reactivity caveats** — `reactive()` cannot track property addition/deletion on plain objects (Vue 2's Object.defineProperty limitation). Use `Vue.set()`/`Vue.delete()` or replace the entire object.
- **`ref` unwrapping in templates** — Only works at the top level of `setup()` return. Nested refs inside reactive objects are NOT auto-unwrapped in Vue 2.7 templates.
- **`effectScope`** — Available but has edge cases around component boundary cleanup
- **No Fragments** — Components must have a single root element
- **Array reactivity** — `reactive()` returns same proxy on same object (no identity issue like Vue 3), but the Object.defineProperty limitation means you can't detect index-based array changes
- **Computed caching** — Edge cases with the older reactivity system

## Vue 3 specific

- **`defineModel` usage** — Correct two-way binding setup
- **`Suspense` boundaries** — Proper fallback handling, error boundaries
- **Multi-root components** — `$attrs` binding when no single root to inherit onto
- **`Teleport` targeting** — Target element must exist when component mounts
- **`emits` declaration** — Missing emits option causes events to fall through as native events
- **`defineOptions`** — Available for `inheritAttrs` and other component options in `<script setup>`
- **`onServerPrefetch`** — For SSR data fetching
- **Computed stability (3.4+)** — Returning new objects defeats caching optimization
- **`useTemplateRef` (3.5+)** — Preferred over legacy `ref()` for template refs

## Ripple effects (Vue-specific)

Search for these when Vue files change:

- **Changed props or emits** → `grep -r "propName" --include="*.vue"` for parent consumers
- **Changed slot interface** → Check all parent components passing slot content
- **Changed provide keys** → Check all components that `inject` them
- **Changed composable return values** → Check all files that import the composable
- **Changed CSS class names** → Search templates and SCSS for old names
- **Changed Pinia/Vuex store shape** → Check all consuming components
- **Changed composable lifecycle hooks** → Check all components using the composable
- **Changed `inheritAttrs` setting** → Check if parent components rely on attribute fallthrough
- **Changed Options-API mixin** → Enumerate every consumer component and check which of `setup()`/`data`/`methods`/`computed` supplies each member the mixin reads (`this.x` in a mixin resolves against the consumer) — a mixin method calling a member no consumer provides is undefined at runtime, and the wiring is invisible from the mixin's own file

## Testing considerations

- **Changed component props/emits** → Existing component tests need updating
- **New composable without corresponding unit test**
- **Component test testing implementation details instead of behavior** (brittle)
- **Missing test for error/edge states on async operations**
