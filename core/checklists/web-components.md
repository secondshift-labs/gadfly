---
applies-to:
  - "*.ce.vue"
  - "custom element definitions"
---

# Web Components Review Checklist

Stack-specific review criteria for Web Components / Custom Elements. The reviewer agent loads this when `.ce.vue` files or custom element definitions are in the diff.

## Custom Element lifecycle

- **`connectedCallback` / `disconnectedCallback`** — Cleanup must happen in `disconnectedCallback`. Elements can be connected, disconnected, and reconnected — don't assume single-use lifecycle.
- **`attributeChangedCallback`** — Only fires for attributes listed in `static observedAttributes`. Missing an attribute from this list is a silent bug.
- **`adoptedCallback`** — Rarely needed, but if the element moves between documents (e.g., iframes), state may be lost.
- **Constructor constraints** — Cannot read attributes, add children, or access DOM in `constructor`. Must defer to `connectedCallback`.
- **Upgrade timing** — `attributeChangedCallback` fires before `connectedCallback` if attributes exist in HTML markup. Code that reads DOM state in `attributeChangedCallback` may fail on first call.
- **`connectedMoveCallback`** — Elements moved via `moveBefore()` fire this instead of disconnect+connect cycle. Stateful elements that cache data or hold timers should implement this to avoid re-initialization.
- **Re-entrancy** — Setting an attribute inside `attributeChangedCallback` causes re-entrant calls. Guard with a flag or use properties internally.
- **`super()` first** — Constructor must call `super()` before any `this` access. Forgetting this throws.
- **Customized built-in elements** — `extends` option (`<p is="word-count">`) is not supported in Safari. Check that the project doesn't rely on this without a polyfill.

## Shadow DOM

- **Encapsulation leaks** — CSS custom properties (`--var`) cross shadow boundaries (by design), but class-based styles do not. Check that styling relies on custom properties for theming, not leaked global styles.
- **`::slotted()` limitations** — Only styles direct children of `<slot>`, not deeper descendants. Overly specific `::slotted()` selectors will silently fail.
- **`::part()` exposure** — Check that `part` attributes are intentional API surface, not accidentally exposed internals.
- **Event retargeting** — Events from shadow DOM are retargeted. `event.target` outside the shadow root points to the host element, not the original target. If code depends on `event.target` being a specific child, it will break.
- **Focus delegation** — `delegatesFocus: true` affects tab order and focus behavior. Missing it makes shadow DOM elements awkward to focus.
- **ARIA IDREF cross-boundary** — `aria-labelledby`, `aria-describedby`, `aria-controls`, etc. cannot reference IDs across shadow boundaries. Labels in light DOM cannot point to elements inside shadow DOM and vice versa. Use `ElementInternals` ARIA properties or `ariaLabelledByElements` instead.
- **`Event.composed`** — Only events with `composed: true` cross shadow boundaries. Custom events default to `composed: false`. If consumers outside the shadow root need to hear the event, set `composed: true` and `bubbles: true`.
- **`mode: "closed"` tradeoffs** — Prevents `element.shadowRoot` access from outside, but also breaks `element.shadowRoot` internally if not cached in constructor. Not a security boundary (devtools and extensions bypass it).
- **Constructable stylesheets** — `adoptedStyleSheets` allows sharing a single `CSSStyleSheet` across multiple shadow roots. More efficient than duplicating `<style>` elements in each shadow root. Check for this in component libraries.
- **Template cloning** — `template.content.cloneNode(true)` is required when reusing templates across multiple instances. Appending `template.content` directly moves (not copies) the nodes, breaking subsequent instances.

## Attribute vs Property binding

- **Attributes are always strings** — Setting a boolean attribute to `false` doesn't remove it. Use `removeAttribute()` or `toggleAttribute()`.
- **Property reflection** — If a property should be readable as an attribute (or vice versa), check that getters/setters and `attributeChangedCallback` are in sync.
- **Vue integration** — Vue uses `.prop` modifier or `v-bind` with `.` prefix for property binding. Without it, Vue sets attributes, which may not trigger the right code path.
- **Lazy property upgrade** — If a property is set on the element before it's defined/upgraded, the instance property shadows the class property. The CE should check for pre-existing properties in `connectedCallback` and delete the instance property after reading the value.

## Slot handling

- **Default slot content** — Fallback content only renders when no content is slotted. Check that fallback is meaningful, not just empty.
- **Named slots** — Verify that slot names match between provider and consumer.
- **Slot change detection** — Use `slotchange` event if the element needs to react to slotted content changes. MutationObserver won't see slot reassignments.

## Accessibility

- **No implicit ARIA role** — Custom elements have no default ARIA role. They appear as generic containers to screen readers unless you set `role` via `ElementInternals` or host attribute.
- **Label association** — `<label for="id">` cannot target elements inside shadow DOM. Use `ElementInternals.ariaLabel`, `ariaLabelledByElements`, or expose a slotted `<input>` in light DOM.
- **Focus management** — Elements with shadow DOM need `delegatesFocus: true` or explicit `tabindex` on internal focusable elements. Without this, tab order skips shadow DOM content.
- **Screen reader traversal** — Screen readers flatten the accessibility tree across shadow boundaries. Verify that the flattened tree order matches visual order. Reordering via CSS (`order`, `grid`) inside shadow DOM creates a mismatch.
- **Semantic HTML inside shadow DOM** — Prefer semantic elements (`<button>`, `<input>`) over `<div>` with ARIA roles inside shadow DOM. Screen readers handle native elements more reliably.
- **Live regions** — `aria-live` regions inside shadow DOM may not be announced in all screen readers. Test with at least NVDA/JAWS + VoiceOver.

## Form-associated custom elements

- **`static formAssociated = true`** — Must be declared on the class or `attachInternals()` throws. This is the most common omission.
- **`setFormValue()` on every change** — Must be called whenever the element's value changes, not just on initialization. Forgetting this means form submission sends stale or empty values.
- **`setValidity()` with anchor element** — Third argument to `setValidity(flags, message, anchor)` controls where the browser positions the validation popup. Omitting it may show the popup in an unexpected location.
- **Form reset handling** — Custom elements don't automatically respond to form reset. Must implement `formResetCallback()` (the CE lifecycle hook) or listen for the form's `reset` event.
- **`formDisabledCallback()`** — Must be implemented to respond to the `disabled` attribute on the host or a parent `<fieldset disabled>`. Otherwise the element stays interactive when it should be disabled.
- **`formStateRestoreCallback()`** — Required for browser autofill and back/forward cache restoration. Omitting it means the element loses its value on navigation.
- **`willValidate` is read-only** — Determined by form association and disabled state. Cannot be overridden.
- **`CustomStateSet` for CSS states** — Use `this.internals.states.add('--checked')` with `:state(--checked)` CSS selector instead of toggling classes on the host for internal states.

## Cross-framework interop

- **Vue ↔ CE** — Props passed to custom elements from Vue need explicit attribute/property handling. Complex objects must be passed as properties, not attributes.
- **Event naming** — Custom Elements use `CustomEvent` with `detail` payload. Vue listens with `@event-name`. Check that event names and payload shapes match across the boundary.
- **Form participation** — If the CE implements `ElementInternals` for form association, check `formAssociated`, `setFormValue()`, and validation hooks.
- **React >=19** — React 19+ passes properties (not just attributes) to custom elements if the property exists on the element instance. Verify the CE defines properties in the constructor so React can detect them. Older React requires refs to set properties.
- **React event handling** — React uses `onEventName` (lowercase after `on`) for custom events. The CE must dispatch with matching case: `new CustomEvent('speak')` -> `<my-el onspeak={handler}>`. Dashes in event names work: `onsay-hi`.
- **Vue `isCustomElement` config** — Without `compilerOptions.isCustomElement`, Vue warns about failed component resolution for any tag with a dash. This config is required in `vite.config` or `vue.config`.
- **Vue provide/inject** — Does not work from Vue app to CE or vice versa. Only works between Vue-defined CEs that share the same Vue runtime.
- **Vue scoped slots** — Web Component native slots don't support Vue's `v-slot` / scoped slot syntax. Must use `<div slot="name">` attribute syntax.
- **Vue `.ce.vue` extension** — SFC styles in shadow DOM require the `.ce.vue` file extension so the build tool inlines styles into the shadow root instead of extracting them to a global stylesheet.
- **Angular property binding** — Angular uses `[property]="value"` syntax which sets properties by default, but requires `CUSTOM_ELEMENTS_SCHEMA` in the module to avoid template errors for unknown elements.

## Performance

- **Avoid shadow DOM when not needed** — Shadow DOM adds overhead (memory per shadow root, style recalculation). If the CE doesn't need style encapsulation, consider light DOM.
- **Constructable stylesheets over `<style>` duplication** — Each shadow root with its own `<style>` duplicates parsing cost. `adoptedStyleSheets` shares one parsed stylesheet object.
- **Lazy shadow DOM attachment** — Consider deferring `attachShadow()` until `connectedCallback` rather than constructor to avoid creating shadow roots for elements that may never be connected.
- **Avoid `innerHTML` in hot paths** — Setting `innerHTML` triggers HTML parsing. For frequently-updated content, use `document.createElement` and `textContent`.
- **Registration timing** — `customElements.define()` triggers upgrade of all matching elements in the document synchronously. Deferring registration until after DOMContentLoaded or using `customElements.whenDefined()` avoids blocking the main thread during parsing.
- **Scoped registries** — `new CustomElementRegistry()` avoids name collisions in micro-frontend architectures and allows multiple versions of the same component. Check if the project needs this.

## Design system adherence

Review this block ONLY when a design-system component/token catalog has been injected into your context (the orchestrator fetches it from the design-system MCP that the grounding step names). No catalog means the DS grounding was intentionally skipped (no DS dependency, or the MCP isn't available) — skip this entire block; MUST NOT guess whether a DS component or token exists. When the catalog is present, flag against that list and do not assert a component or token exists unless it appears there.

- Reimplementing a component the DS already provides — hand-rolled skeleton/loading placeholder, badge, tooltip, avatar, empty-state. Flag it and name the DS component to use instead.
- Hardcoded values where a design token exists — raw `border-radius`, color, spacing, font-size, box-shadow, or z-index literals instead of the token (`var(--...)`). Custom properties cross the shadow boundary by design, so tokens are the correct theming channel — a hardcoded literal opts out of it.
- Wrong DS layer — mixing legacy and current DS components/tokens where the file's siblings have standardized on one.

## Ripple effects (Web Component-specific)

- **Changed attribute names** → Search for all usage of the old attribute name in HTML and framework templates
- **Changed event names or `detail` shape** → Search for listeners across all consuming frameworks
- **Changed slot names** → Search for `slot="name"` in consumer templates
- **Changed CSS custom properties** → Search for `--property-name` in consumer stylesheets
- **Changed `part` names** → Search for `::part(name)` in external stylesheets
- **Changed `static observedAttributes`** → If an attribute is removed from the list, any code depending on `attributeChangedCallback` for that attribute silently stops working
- **Changed `formAssociated` or `ElementInternals` usage** → Verify form submission still includes the element's value; check validation still triggers
- **Changed `composed` flag on dispatched events** → Events that were crossing shadow boundaries may stop propagating (or vice versa)
