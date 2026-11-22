---
skills: [gadfly-review-local, gadfly-review-pr]
when: "the diff's product is a static artifact or rendered UI"
worked-by: orchestrator
---

# A rendered artifact → render it, and measure it against what it claims parity with

Where the diff's *product* is a static artifact or rendered UI, reading the code that composes it establishes structure and nothing else.

**Render it.** One PR emitted four deployment-final static pages; served behind a catch-all answering every URI with the document — the deployment shape the pages targeted — the page made exactly one request, which turned self-containment from an argument into a measurement.

**And where it claims parity with an existing asset, fetch the reference and measure both.** One PR composed a favicon onto a tile it said matched the production favicon. Reading confirmed structure; rasterising both the composed SVG and the production `.ico`'s 256px member and measuring ink bounding box, tile color, corner transparency and corner radius produced the run's two most concrete results — the mark matches within 2px, and the corner radius does not match at all, 7 against a measured ~9.1. No amount of reading surfaces that.

**A measurement that contradicts something the author says they verified is evidence about the measurement first.** Re-derive it before writing it up. Measured: `document.getAnimations()` returned 0 against a PR body claiming 36, which read as a false claim by the author — but that API does not cross shadow roots, and `shadowRoot.getAnimations()` returned exactly 36. On a declarative-shadow-DOM or web-component artifact the document-level API silently under-reports, so what was nearly posted was a false finding against a correct PR.
