# What Node prints

`recorded.json` holds what Node printed for a set of inputs, and `internal/jscompat/jscompat_test.go` compares the Go code with it. [record.js](./record.js) writes the file:

```
node internal/jscompat/testdata/record.js
```

The file that is checked in was written by Node v26.10.0, with ICU 78.3, in the locale `en-US`.

| Member | What it holds |
|---|---|
| `charOrder` | The printable ASCII characters in the order that `localeCompare` gives them. |
| `nameOrder` | Names of the kind that the batch code orders, sorted with `localeCompare`. |
| `pairs` | Pairs of texts with the sign of `a.localeCompare(b)`, for orders that a sorted list does not show. |
| `numbers` | Numbers, each as its source text and as `String(n)`. |
| `spaces` | The code points that `String.prototype.trim` removes and that `\s` matches. |
| `lengths` | Texts with their `.length`, which counts UTF-16 units. |
| `json` | Values as `JSON.stringify` writes them, with an indent of two and with none. The Go test builds the same values. |
| `reparse` | JSON texts, each with what `JSON.stringify(JSON.parse(text))` writes, with an indent of two and with none. The Go test parses the same text and writes it. |
| `unparseable` | Texts, each with whether `JSON.parse` refuses it. |

The order of ASCII text comes from the Unicode collation that ICU carries, and a later ICU can change it. A recording with a newer Node that differs from this one is a change to follow in `text.go`, and not a flaw of the recording.
