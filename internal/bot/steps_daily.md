Run `{{gadfly}} update` for your owner, and do nothing else.

- When it ends with status 0, report its last line.
- When it ends with another status, report that status, and each of its lines that starts with `error:` or `fix:`.
- Report each line that starts with "updated the automation", with the indented lines under it. gadfly rewrote that automation of yours, and those lines say what it replaced.
- When it printed that a harness's plugin was not installed, report that line too.
