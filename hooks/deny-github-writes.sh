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
# that finds gh by hand after a PATH problem would pass every rule. The name ends at a space, at the line's
# end, or at the backslash that joins the next line.
cmd=$(printf '%s' "$cmd" | sed -E \
  -e 's#\$\((which|command -v) +(gh|git|loupe)\)#\2#g' \
  -e 's#(^|[[:space:];&|(])[^[:space:];&|()]*/(gh|git|loupe)([[:space:]]|\\?$)#\1\2\3#g')

# The command with each line as it was written, for the split of the `gh api` rules below: a comment ends at
# its line's end, also where that line ends in a backslash.
lines=$cmd
# A backslash at a line's end joins the next line to it, and each rule that reads the whole command reads one
# line. awk does the join, because the shell's own replace takes time that grows with the square of the
# number of lines that it joins.
if joined=$(printf '%s\n' "$cmd" | LC_ALL=C awk '{ if (sub(/\\$/, " ")) printf "%s", $0; else print }' 2>/dev/null); then
  cmd=$joined
else
  cmd=${cmd//$'\\\n'/ }
fi

# has reports whether a text holds a match of a pattern, and hasi does so with no regard to the case of
# letters. grep counts the matches, and so reads the whole text. With -q it would stop at the first match,
# and the writer on the other side of the pipe would fail on a closed pipe where it had not yet written
# the whole text: a long command behind a write, or a text of two lines. Under pipefail that failure is the
# pipeline's, and the rule that asked would not fire.
has() { printf '%s\n' "$1" | grep -cE -- "$2" >/dev/null; }
hasi() { printf '%s\n' "$1" | grep -ciE -- "$2" >/dev/null; }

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
if has "$cmd" "${start}gh${flags}[[:space:]]+pr${flags}[[:space:]]+(review|comment|merge|edit|close|ready|reopen|create|checkout|update-branch|lock|unlock|revert)([[:space:]]|\$)"; then
  deny "A gadfly agent never writes to GitHub: gh pr review, comment, merge, edit, close, ready, reopen, create, checkout, update-branch, lock, unlock and revert are denied. Report the finding. The skill files it, and the person publishes."
fi

# The verbs of the other gh groups that write.
if has "$cmd" "${start}gh${flags}[[:space:]]+(issue${flags}[[:space:]]+(comment|create|close|edit|delete|reopen|lock|unlock|pin|unpin|transfer|develop)|release${flags}[[:space:]]+(create|delete|edit|upload|delete-asset)|workflow${flags}[[:space:]]+(run|enable|disable)|run${flags}[[:space:]]+(rerun|cancel|delete)|repo${flags}[[:space:]]+(create|delete|edit|rename|archive|unarchive|fork|sync)|label${flags}[[:space:]]+(create|edit|delete|clone)|secret${flags}[[:space:]]+(set|delete)|variable${flags}[[:space:]]+(set|delete)|gist${flags}[[:space:]]+(create|edit|delete))([[:space:]]|\$)"; then
  deny "A gadfly agent never writes to GitHub: the verbs of gh issue, release, workflow, run, repo, label, secret, variable and gist that write are denied."
fi

# The rules of `gh api` judge one simple command at a time: the text between two of `;`, `&`, `|` and a
# line's end that stand outside quotes. So a flag of another program on the same line, such as -f of rm or
# -F of grep, is no field of the call, a GET of one call excuses no field of another, and a GraphQL query
# beside a call of another endpoint is judged on its own. A text in quotes that runs over lines is one text,
# and its line breaks become spaces.
#
# The split reads the command as a shell does, because a part that it cut off a call would not be judged with
# the call:
#   - A comment runs to its line's end, so an apostrophe in one opens no quote, and it ends there also where
#     the line ends in a backslash. A backslash at the end of any other line joins the next line.
#   - The `&` and the `|` of a redirect, as in 2>&1, &> and >|, end no command.
#   - A command in parentheses is a part of its own, and the part around it holds the word _ in its place:
#     in $( ), also inside double quotes, in <( ), and in plain parentheses. So a read whose path or field
#     holds another read is two reads, each with its own GET.
#   - The lines of a here-document are no command. They are one part, which no GET excuses, because a shell
#     can be the program that reads them. A here-document counts where the line that ends it is found.
#
# The split prints two lines for each part. The first is the part as it was written. The second is the part
# as the program gets it: the quotes are taken off each word, and a word in quotes that holds a space or a
# command is the word _, because it is one value and can hold no flag of the call. The second line is empty
# for a text that the split did not read as a shell reads it: the lines of a here-document, and a part with
# a backtick, whose command the split does not read.
#
# A text in $'...' is read as a shell reads it: a backslash keeps the next character, an apostrophe too.
#
# Where a quote or a parenthesis is still open at the command's end, the split cannot be trusted. The
# whole command is then one part with an empty second line, as it is where awk cannot run. So it is where a
# parenthesis closes a command inside a case statement, which can be the end of a pattern, and where an esac
# or a ;; stands with no case statement open, which says that the split did not see where one began. The ;;
# of a loop inside (( )) is none of these. A parenthesis inside ${ } closes nothing. A here-document word of
# some 200 characters or more makes the split give up too: it reads so many of a line behind a <<.
#
# A long command is not split either, because a hook that runs past its time limit guards nothing. The
# split's time grows with the square of the text that it reads character by character, so it gives up after
# 100,000 characters of commands. The lines of a here-document are not read that way and do not count.
parts=$(printf '%s\n' "$lines" | LC_ALL=C awk 'function add(t) { raw[d] = raw[d] t; bare[d] = bare[d] t }
function addq(t) { raw[d] = raw[d] t; seg[d] = seg[d] t; if (t ~ /[ \t]/) wide[d] = 1 }
function openq(c, written) { q[d] = c; seg[d] = ""; wide[d] = 0; raw[d] = raw[d] written }
function closeq() {
  # Once a text in double quotes of a part has held a command, a text in quotes of that part with the word gh
  # in it is not trusted: a parenthesis that the split took for the end of the command, as the one inside
  # ${x//)/}, leaves the rest of the command in such a text.
  if (nest[d] && seg[d] ~ /(^|[^A-Za-z0-9])gh[ \t]/) blind[d] = 1
  raw[d] = raw[d] (q[d] == "A" ? SQ : q[d]); bare[d] = bare[d] (wide[d] ? "_" : seg[d]); q[d] = ""
}
# cased counts the case statements that are open at a level, from the words of the part that ends. Each
# `case <word> in` of the part opens one. An esac closes one where it is the first word of the part, or
# stands behind the } of a group, which is where the shell reads it as the end of a statement: as an
# argument, as in `grep esac`, it is a word like any other. An esac with no statement open means that the
# split did not see where one began, so it gives up.
function cased(    t) {
  t = bare[d]
  while (match(t, /(^|[ \t;&|(`])case[ \t]+[^ \t]+[ \t]+in([ \t]|$)/)) {
    cases[d]++
    t = substr(t, RSTART + RLENGTH - 1)
  }
  if (bare[d] ~ /^[ \t]*(}[ \t]*)*esac([ \t;&|)<>`]|$)/) {
    if (cases[d] == 0) exit 3
    cases[d]--
  }
}
function emit() {
  if (!counted) cased()
  counted = 0
  if (raw[d] != "") printf "%s\n%s\n", raw[d], (blind[d] ? "" : bare[d])
  raw[d] = ""; bare[d] = ""; blind[d] = 0; nest[d] = 0
}
function push(inner) { d++; q[d] = ""; raw[d] = ""; bare[d] = ""; blind[d] = 0; nest[d] = 0; cases[d] = 0; br[d] = 0; sums[d] = inner }
function pop() {
  # Inside a case statement a parenthesis ends a pattern, and the split cannot tell it from the one that ends
  # the command around the statement. So the split gives up, and the whole command is one part. A statement
  # whose patterns open with a parenthesis too is read as it is.
  cased()
  if (cases[d] > 0) exit 3
  counted = 1
  emit(); d--; if (q[d] == "") add("_"); else { nest[d] = 1; addq("_") }
}
# heredoc notes the word that ends a here-document, with its quotes taken off.
function heredoc(t,    dash, w, k, ch, qq) {
  dash = 0
  if (substr(t, 1, 1) == "-") { dash = 1; t = substr(t, 2) }
  sub(/^[ \t]+/, "", t)
  w = ""; qq = ""
  for (k = 1; k <= length(t); k++) {
    ch = substr(t, k, 1)
    if (qq != "") { if (ch == qq) qq = ""; else w = w ch }
    else if (ch == SQ || ch == "\"") qq = ch
    else if (ch == "\\") { k++; w = w substr(t, k, 1) }
    else if (ch ~ /[ \t;&|()<>]/) break
    else w = w ch
  }
  # A word that runs to the end of the piece can go on behind it, and would then be found in no line.
  if (k > length(t) && length(t) >= 190) exit 3
  if (w != "") { nh++; word[nh] = w; tabs[nh] = dash }
}
# The lines are kept, with the last place of each line as it is and with its leading tabs off, so that a word
# which ends no here-document is known at once, and not by a walk over every later line.
{ line[NR] = $0; lastat[$0] = NR; t = $0; sub(/^\t+/, "", t); lastoff[t] = NR }
END {
  SQ = "\047"; d = 0; q[0] = ""; nh = 0; joined = 0
  for (ln = 1; ln <= NR; ln++) {
    s = line[ln]; n = length(s)
    scanned += n
    if (scanned > 100000) exit 3
    if (!joined) p = ""
    joined = 0
    for (i = 1; i <= n; i++) {
      c = substr(s, i, 1); nx = substr(s, i + 1, 1)
      if (q[d] == SQ) { if (c == SQ) closeq(); else addq(c) }
      else if (q[d] == "A") {
        if (c == "\\") { addq(substr(s, i, 2)); i++ }
        else if (c == SQ) closeq()
        else addq(c)
      }
      else if (q[d] == "\"") {
        if (c == "\\") { addq(substr(s, i, 2)); i++ }
        else if (c == "\"") closeq()
        else if (c == "$" && nx == "(") { push(0); i++; c = "(" }
        else { if (c == "`") blind[d] = 1; addq(c) }
      }
      else if (c == "$" && nx == SQ && p != "$") { openq("A", "$" SQ); i++; c = SQ }
      else if (c == SQ || c == "\"") openq(c, c)
      else if (c == "\\" && i == n) { joined = 1; break }
      else if (c == "\\") {
        raw[d] = raw[d] substr(s, i, 2); bare[d] = bare[d] ((nx == " " || nx == "\t") ? "_" : substr(s, i, 2)); i++
      }
      else if (c == "#" && (p == "" || p == " " || p == "\t" || p == ";" || p == "&" || p == "|" || p == "(")) break
      else if (c == "$" && nx == "{") { br[d]++; add("${"); i++; c = "{" }
      else if (c == "}" && br[d] > 0) { br[d]--; add(c) }
      else if (c == "(" && (br[d] == 0 || p == "$")) push(p == "(")
      else if (c == ")" && d > 0 && br[d] == 0) pop()
      else if (c == "<" && nx == "<") { heredoc(substr(s, i + 2, 200)); add("<<"); i++ }
      else if (c == "&" && (p == ">" || p == "<" || nx == ">")) add(c)
      else if (c == "|" && p == ">") add(c)
      else if (c == ";" && p == ";" && cases[d] == 0 && !sums[d]) exit 3
      else if (c == ";" || c == "&" || c == "|") emit()
      else { if (c == "`") blind[d] = 1; add(c) }
      p = c
    }
    if (q[d] != "") addq(" ")
    else if (joined) add(" ")
    else {
      emit()
      # The lines of a here-document are no command of this line. They are one part, which no GET excuses.
      for (k = 1; k <= nh; k++) {
        last = 0
        if (tabs[k] ? !(word[k] in lastoff) || lastoff[word[k]] <= ln : !(word[k] in lastat) || lastat[word[k]] <= ln) continue
        for (j = ln + 1; j <= NR && !last; j++) {
          t = line[j]
          if (tabs[k]) sub(/^\t+/, "", t)
          if (t == word[k]) last = j
        }
        if (!last) continue
        for (j = ln + 1; j < last; j++) printf "%s ", line[j]
        if (last > ln + 1) printf "\n\n"
        ln = last
      }
      nh = 0
    }
  }
  if (d > 0 || q[0] != "") exit 3
  # A last line that ended in a backslash is still held, and is a part like any other.
  emit()
}' 2>/dev/null) || parts=$(printf '%s' "$cmd" | tr '\n' ' ')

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
getflag="(^|[[:space:]])(-i*X|--method)[[:space:]=]*[\"']?GET[\"']?([[:space:]]|\$)"
anygraphql=0
while IFS= read -r part; do
  # A part is two lines. The second can be empty and the last, and the read then finds no line.
  IFS= read -r bare || true
  # A part with no gh and no api behind it holds no call. This is asked here, with no program started, so
  # that a command of thousands of lines is still judged in time.
  case "$part" in *gh*api*) ;; *) continue ;; esac
  has "$part" "${api}([[:space:]]|\$)" || continue
  # A method that writes, given outright. Its value can follow the flag at once, as in -XDELETE, and can
  # be in quotes. It is looked for in the part as it was written and as the program gets it, where the
  # quotes of a text such as $'DELETE' are off.
  if hasi "$part"$'\n'"$bare" "(^|[[:space:]])(-i*X|--method)[[:space:]=]*[\"']?(POST|PUT|PATCH|DELETE)[\"']?([[:space:]]|\$)"; then
    deny "A gadfly agent never writes to GitHub: gh api with the method POST, PUT, PATCH or DELETE is denied."
  fi
  calls=$(count "$part" "${api}([[:space:]]|\$)")
  graphql=$(count "$part" "$graphqlcall")
  if [ "$graphql" -gt 0 ]; then
    anygraphql=1
    # A query from a file, which this script cannot read.
    if has "$part" "(^|[[:space:]])(--input([[:space:]=]|\$)|(-i*[fF]|--field|--raw-field)[[:space:]=]*[\"']?query=@)"; then
      deny "A gadfly agent never writes to GitHub: a GraphQL query from a file is denied, because a mutation in a file cannot be checked here. Pass the query in the command, with -f query=."
    fi
  fi
  # A body field on another endpoint makes gh api send a POST, unless the method is given as GET, which
  # sends the fields as query parameters. The field can follow -f and -F at once, as a name and an equals
  # sign: -fbody=hi.
  #
  # A GET excuses the fields of a part that the split read, and that holds one call outside its quotes with
  # the GET as a word of that call. Both are looked for in the part's second line. So the words -X GET inside
  # a field's text excuse nothing, and neither does the GET of another program or of another call in a part
  # that the split could not cut, whose second line is empty: the lines of a here-document, a part with a
  # backtick, and the whole command after a quote that never closed.
  excused=0
  if [ "$(count "$bare" "${api}([[:space:]]|\$)")" -eq 1 ] && hasi "$bare" "$getflag"; then
    excused=1
  fi
  if [ "$calls" -gt "$graphql" ] && [ "$excused" -eq 0 ] &&
    has "$part" "(^|[[:space:]])((-i*[fF]|--field|--raw-field|--input)([[:space:]=]|\$)|-i*[fF][^[:space:]=]+=)"; then
    if hasi "$part" "$getflag"; then
      deny "A gadfly agent never writes to GitHub: gh api with -f, -F, --field, --raw-field or --input sends a POST, and the GET beside it could not be read as this call's own. Run the read as a command of its own: one gh api call with -X GET, and no backtick, here-document or second gh api call beside it."
    fi
    deny "A gadfly agent never writes to GitHub: gh api with -f, -F, --field, --raw-field or --input sends a POST. Use a plain GET, or pass -X GET to send the fields as query parameters."
  fi
done <<PARTS
$parts
PARTS

# A mutation is looked for in the whole command, because the query can stand in a variable that another
# part of the line sets.
if [ "$anygraphql" -eq 1 ] && has "$cmd" '(^|[^[:alnum:]_])mutation([^[:alnum:]_]|$)'; then
  deny "A gadfly agent never writes to GitHub: a GraphQL mutation is denied."
fi

# git push, with any global options between git and push.
if has "$cmd" "${start}git${gitflags}[[:space:]]+push([[:space:]]|\$)"; then
  deny "A gadfly agent never pushes: git push is denied. Nothing that an agent does in a review's tree is meant to leave the machine."
fi

if has "$cmd" "${start}loupe[[:space:]]+(publish|review)([[:space:]]|\$)"; then
  deny "loupe publish and loupe review are for the person alone, and a gadfly agent files nothing into loupe: the skill does, from the main session."
fi

exit 0
