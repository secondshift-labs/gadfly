#!/usr/bin/env bash
# A PreToolUse hook on the Bash tool, for Claude Code. Inside a run of one of gadfly's agents, the reviewer,
# the verifier or the codebase-reviewer, it denies a command that would write to GitHub, push, or publish a
# loupe review. The main session is left alone, because the person publishes from there.
#
# Claude Code adds the field `agent_type` to a hook's input inside an agent's run, as `<plugin>:<agent>`. The
# main session's input has no such field, and this script then allows every call.
#
# When the hook cannot run, because jq is missing or its input or the manifest cannot be read, it says so on
# stderr and allows the call. A pass with no word would look like a check that ran.
set -euo pipefail

notice() { printf 'deny-github-writes: %s\n' "$1" >&2; }

if ! command -v jq >/dev/null 2>&1; then
  notice "jq is missing, so the guard against writes is off for this call"
  exit 0
fi

input=$(cat)
if ! agent=$(printf '%s' "$input" | jq -r '.agent_type // ""' 2>/dev/null); then
  notice "the hook's input is not JSON, so the guard against writes is off for this call"
  exit 0
fi
[ -n "$agent" ] || exit 0

# The plugin's name comes before the agent's in agent_type. It is read from the manifest and not written
# here, so that a plugin under another name keeps the guard with no edit.
manifest="${CLAUDE_PLUGIN_ROOT:-}/.claude-plugin/plugin.json"
if ! plugin=$(jq -r '.name // empty' "$manifest" 2>/dev/null) || [ -z "$plugin" ]; then
  notice "the plugin's name cannot be read from $manifest, so the guard against writes is off for this call"
  exit 0
fi
case "$agent" in
  "$plugin:reviewer" | "$plugin:verifier" | "$plugin:codebase-reviewer") ;;
  *) exit 0 ;;
esac

cmd=$(printf '%s' "$input" | jq -r '.tool_input.command // ""')
[ -n "$cmd" ] || exit 0

# The patterns below name the bare program. So a path in front of it, such as /opt/homebrew/bin/gh, and a
# lookup around it, such as $(which gh) or $(command -v gh), are folded away first. Without this, an agent
# that finds gh by hand after a PATH problem would pass every rule.
cmd=$(printf '%s' "$cmd" | sed -E \
  -e 's#\$\((which|command -v) +(gh|git|loupe)\)#\2#g' \
  -e 's#(^|[[:space:];&|(])[^[:space:];&|()]*/(gh|git|loupe)([[:space:]]|$)#\1\2\3#g')

# The command with each line as it was written, for the split of the `gh api` rules below: a comment ends at
# its line's end, also where that line ends in a backslash.
lines=$cmd
# A backslash at a line's end joins the next line to it, and each rule that reads the whole command reads one
# line.
cmd=${cmd//$'\\\n'/ }

deny() {
  jq -nc --arg reason "$1" '{hookSpecificOutput: {hookEventName: "PreToolUse", permissionDecision: "deny", permissionDecisionReason: $reason}}'
  exit 0
}

# A command counts where its name stands at the start of the line, or after a space, `;`, `&`, `|` or `(`, so
# a compound command is covered.
start='(^|[[:space:];&|(])'

# Flags can stand between the words of a command, as in `gh -R owner/name pr merge 7` and
# `gh pr --repo=owner/name merge 7`. A flag is a word that starts with a dash. Some take their value as the
# next word: -R and --repo of gh, and -C, -c and four more of git. A word can hold a text in quotes, with
# spaces in it. These patterns take a word with a quote that never closes too, because a wrong yes here
# only denies one more command.
rest="(([^[:space:]\"']|\"[^\"]*\"|'[^']*')*|[^[:space:]]*)"
value="(([^[:space:]\"']|\"[^\"]*\"|'[^']*')+|[^[:space:]]+)"
flag="[[:space:]]+-${rest}"
flags="([[:space:]]+(-R|--repo)[[:space:]]+${value}|${flag})*"
gitflags="([[:space:]]+(-[Cc]|--git-dir|--work-tree|--namespace|--exec-path)[[:space:]]+${value}|${flag})*"

# The verbs of `gh pr` that write.
if printf '%s' "$cmd" | grep -qE "${start}gh${flags}[[:space:]]+pr${flags}[[:space:]]+(review|comment|merge|edit|close|ready|reopen|create|checkout|update-branch|lock|unlock|revert)([[:space:]]|\$)"; then
  deny "A gadfly agent never writes to GitHub: gh pr review, comment, merge, edit, close, ready, reopen, create, checkout, update-branch, lock, unlock and revert are denied. Report the finding. The skill files it, and the person publishes."
fi

# The verbs of the other gh groups that write.
if printf '%s' "$cmd" | grep -qE "${start}gh${flags}[[:space:]]+(issue${flags}[[:space:]]+(comment|create|close|edit|delete|reopen|lock|unlock|pin|unpin|transfer|develop)|release${flags}[[:space:]]+(create|delete|edit|upload|delete-asset)|workflow${flags}[[:space:]]+(run|enable|disable)|run${flags}[[:space:]]+(rerun|cancel|delete)|repo${flags}[[:space:]]+(create|delete|edit|rename|archive|unarchive|fork|sync)|label${flags}[[:space:]]+(create|edit|delete|clone)|secret${flags}[[:space:]]+(set|delete)|variable${flags}[[:space:]]+(set|delete)|gist${flags}[[:space:]]+(create|edit|delete))([[:space:]]|\$)"; then
  deny "A gadfly agent never writes to GitHub: the verbs of gh issue, release, workflow, run, repo, label, secret, variable and gist that write are denied."
fi

# The rules of `gh api` judge one simple command at a time: the text between two of `;`, `&`, `|` and a
# line's end that stand outside quotes. So a flag of another program on the same line, such as -f of rm or
# -F of grep, is no field of the call, a GET of one call excuses no field of another, and a GraphQL query
# beside a call of another endpoint is judged on its own. A text in quotes that runs over lines is one text,
# and its line breaks become spaces.
#
# The split reads the command as a shell does in four more ways, because a part that it cut off a call would
# not be judged with the call. A comment runs to its line's end, so an apostrophe in one opens no quote, and
# it ends there also where the line ends in a backslash. A backslash at the end of any other line joins the
# next line. The `&` and the `|` of a redirect, as in 2>&1, &> and >|, end no command. And where a quote is
# still open at the command's end, as after an apostrophe in a here-document, the split cannot be trusted:
# the whole command is then one part, as it is where awk cannot run.
parts=$(printf '%s\n' "$lines" | LC_ALL=C awk '{
  n = length($0)
  if (!joined) p = ""
  joined = 0
  for (i = 1; i <= n; i++) {
    c = substr($0, i, 1)
    if (q == "\047") { if (c == "\047") q = ""; printf "%s", c }
    else if (q == "\"") {
      if (c == "\\") { printf "%s", substr($0, i, 2); i++ }
      else { if (c == "\"") q = ""; printf "%s", c }
    }
    else if (c == "\047" || c == "\"") { q = c; printf "%s", c }
    else if (c == "\\" && i == n) { joined = 1; break }
    else if (c == "\\") { printf "%s", substr($0, i, 2); i++ }
    else if (c == "#" && (p == "" || p == " " || p == "\t" || p == ";" || p == "&" || p == "|" || p == "(")) break
    else if (c == "&" && (p == ">" || p == "<" || substr($0, i + 1, 1) == ">")) printf "%s", c
    else if (c == "|" && p == ">") printf "%s", c
    else if (c == ";" || c == "&" || c == "|") printf "\n"
    else printf "%s", c
    p = c
  }
  if (q != "" || joined) printf " "; else printf "\n"
}
END { if (q != "") exit 3 }' 2>/dev/null) || parts=$(printf '%s' "$cmd" | tr '\n' ' ')

# A call of the GraphQL endpoint is one whose first word after `api` and its flags is graphql. Whether a call
# is one decides which rule judges it, and a wrong yes would let a write of another endpoint pass. So this
# pattern takes nothing on trust: a word is read whole, with its quotes closed, a flag that takes a value
# takes it, and only the flags of `gh api` that are known to take none stand alone. The word graphql inside a
# header, a field or a filter then makes no call a GraphQL one. A call that the pattern cannot read is judged
# as a call of another endpoint.
word="([^[:space:]\"']|\"[^\"]*\"|'[^']*')+"
ghapi="${start}gh([[:space:]]+(-R|--repo)[[:space:]]+${word}|[[:space:]]+(--repo=|-R)${word})*[[:space:]]+api"
apiflags="([[:space:]]+(-R|--repo|-i*[HfFXqtp]|--header|--field|--raw-field|--method|--input|--jq|--template|--cache|--preview|--hostname)[[:space:]]+${word}|[[:space:]]+(-i+|--include|--paginate|--slurp|--silent|--verbose|--[a-z-]+=(${word})?|-i*[HfFXqtp]${word}))*"
graphqlcall="${ghapi}${apiflags}[[:space:]]+(graphql|\"graphql\"|'graphql')([[:space:]]|\$)"

# count prints how many times a pattern matches in a text.
count() { { printf '%s\n' "$1" | grep -oE "$2" || true; } | wc -l | tr -d '[:space:]'; }

# gh reads one short flag after another in one word, so -i can stand in front of each: -if is -i and -f.
api="${start}gh${flags}[[:space:]]+api"
anygraphql=0
while IFS= read -r part; do
  printf '%s' "$part" | grep -qE "${api}([[:space:]]|\$)" || continue
  # A method that writes, given outright. Its value can follow the flag at once, as in -XDELETE, and can
  # be in quotes.
  if printf '%s' "$part" | grep -qiE "(^|[[:space:]])(-i*X|--method)[[:space:]=]*[\"']?(POST|PUT|PATCH|DELETE)[\"']?([[:space:]]|\$)"; then
    deny "A gadfly agent never writes to GitHub: gh api with the method POST, PUT, PATCH or DELETE is denied."
  fi
  calls=$(count "$part" "${api}([[:space:]]|\$)")
  graphql=$(count "$part" "$graphqlcall")
  if [ "$graphql" -gt 0 ]; then
    anygraphql=1
    # A query from a file, which this script cannot read.
    if printf '%s' "$part" | grep -qE "(^|[[:space:]])(--input([[:space:]=]|\$)|(-i*[fF]|--field|--raw-field)[[:space:]=]*[\"']?query=@)"; then
      deny "A gadfly agent never writes to GitHub: a GraphQL query from a file is denied, because a mutation in a file cannot be checked here. Pass the query in the command, with -f query=."
    fi
  fi
  # A body field on another endpoint makes gh api send a POST, unless the method is given as GET, which
  # sends the fields as query parameters. The field can follow -f and -F at once, as a name and an equals
  # sign: -fbody=hi. A GET excuses the fields of a part that holds one call. Where a part holds more, as the
  # whole command does after a quote that never closed, the GET of one call would excuse the field of
  # another, so it excuses none.
  excused=0
  if [ "$calls" -eq 1 ] && printf '%s' "$part" | grep -qiE "(^|[[:space:]])(-i*X|--method)[[:space:]=]*[\"']?GET[\"']?([[:space:]]|\$)"; then
    excused=1
  fi
  if [ "$calls" -gt "$graphql" ] && [ "$excused" -eq 0 ] &&
    printf '%s' "$part" | grep -qE "(^|[[:space:]])((-i*[fF]|--field|--raw-field|--input)([[:space:]=]|\$)|-i*[fF][^[:space:]=]+=)"; then
    deny "A gadfly agent never writes to GitHub: gh api with -f, -F, --field, --raw-field or --input sends a POST. Use a plain GET, or pass -X GET to send the fields as query parameters."
  fi
done <<PARTS
$parts
PARTS

# A mutation is looked for in the whole command, because the query can stand in a variable that another
# part of the line sets.
if [ "$anygraphql" -eq 1 ] && printf '%s' "$cmd" | grep -qE '(^|[^[:alnum:]_])mutation([^[:alnum:]_]|$)'; then
  deny "A gadfly agent never writes to GitHub: a GraphQL mutation is denied."
fi

# git push, with any global options between git and push.
if printf '%s' "$cmd" | grep -qE "${start}git${gitflags}[[:space:]]+push([[:space:]]|\$)"; then
  deny "A gadfly agent never pushes: git push is denied. Nothing that an agent does in a review's tree is meant to leave the machine."
fi

if printf '%s' "$cmd" | grep -qE "${start}loupe[[:space:]]+(publish|review)([[:space:]]|\$)"; then
  deny "loupe publish and loupe review are for the person alone, and a gadfly agent files nothing into loupe: the skill does, from the main session."
fi

exit 0
