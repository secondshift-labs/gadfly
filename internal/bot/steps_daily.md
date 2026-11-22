Run `{{gadfly}} update` for your owner, and do nothing else.

- When it ends with status 0, report its last line.
- When it refuses, report its line that starts with `fix:`, and the line before it.
- When it printed that a harness's plugin was not installed, report that line too.
