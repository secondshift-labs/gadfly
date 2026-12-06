#!/usr/bin/env bash
# A PreToolUse hook on the Bash tool, for Claude Code. When the setting
# hooks.prNudge is true, the first `gh pr create` (or its alias `gh pr new`)
# from a branch is blocked once, with a message asking for a
# gadfly-review-local pass first; the next one passes. Branches already asked
# are listed in the repo's git dir, in `gadfly-pr-nudged` (git rev-parse
# --git-path), one name per line.
#
# The setting is off by default. It is read with `gadfly settings` only after
# a `gh pr create` is found, so every other Bash call starts no gadfly. A
# setting that cannot be read leaves the call allowed, with a notice.
#
# Only a `gh pr create` in command position counts: at the start of the
# command or a line, or after &&, ||, ;, |, ( or $(, past any VAR=value
# prefixes and the wrappers command, exec, nohup, builtin, env and timeout.
# Heredoc bodies, quoted and backticked text, arithmetic and comments are
# dropped first, so a command that only writes or searches for the phrase
# passes. A $(...) inside double quotes runs, so it is read as commands. The branch is the one the PR is opened from: --head/-H when given,
# then the <name> of a `git checkout -b|-B <name>` or `git switch -c|-C <name>`
# before it (the hook runs before the command, so HEAD is still the parent),
# otherwise HEAD of the directory the command is in after the `cd <path>` steps
# that run before it, resolved against the hook input's cwd. When the hook
# cannot run or cannot resolve the directory or branch (any other checkout or
# switch, one in a subshell that closed earlier, a cd after a new branch, a
# pushd or popd), it says so on stderr and allows the call.
set -euo pipefail

notice() { printf 'gadfly-pr-nudge: %s\n' "$1" >&2; }

if ! command -v jq >/dev/null 2>&1; then
  notice "jq is missing, so the pre-PR review nudge is off"
  exit 0
fi

input=$(cat)
if ! cmd=$(jq -r '.tool_input.command // empty' <<<"$input" 2>/dev/null); then
  notice "hook input is not JSON, so the pre-PR review nudge is off for this call"
  exit 0
fi
[ -n "$cmd" ] || exit 0

# Prints nothing unless a `gh pr create` sits in command position. Then it
# prints "match", one line per step in effect before it, in order, and
# "head<TAB>branch" per --head/-H. A step is "cd<TAB>path" (an empty path means
# the cd could not be read), "new<TAB>git checkout -b<TAB>name" for a branch
# made by checkout -b/-B or switch -c/-C, "nohead<TAB>git checkout" for any
# other checkout or switch, or "nodir<TAB>pushd" for pushd and popd. A cd,
# pushd or popd inside a subshell that closed earlier is dropped. A checkout
# or switch there still moved HEAD, in a directory this pass no longer knows,
# so the subshell leaves one "nohead" step behind.
#
# The command is split into a character array once: substr() and growing a
# string are linear in the whole input in some awks, which made a long heredoc
# quadratic. Words keep their first 4096 characters, plenty for a path, a
# branch or a command name.
# shellcheck disable=SC2016 # an awk program, not shell
plan_awk='
function flush() {
  if (inword) { nt++; ty[nt] = (cont ? "c" : (quoted ? "q" : "w")); va[nt] = word; de[nt] = depth }
  word = ""; wl = 0; inword = 0; quoted = 0; cont = 0
}
function add(s) { if (wl < 4096) { word = word s; wl++ } inword = 1 }
function emit(o) { flush(); nt++; ty[nt] = "op"; va[nt] = o; de[nt] = depth }
function ch(k) { return (k <= n) ? C[k] : "" }
{ L[NR] = $0 }
END {
  n = 0
  for (r = 1; r <= NR; r++) {
    m = split(L[r], T, "")
    for (k = 1; k <= m; k++) C[++n] = T[k]
    if (r < NR) C[++n] = "\n"
  }
  i = 1
  while (i <= n) {
    c = C[i]
    # Inside double quotes everything is text except a $( command
    # substitution, which runs: it is lexed as commands, and the quote
    # resumes at its closing parenthesis (dqat marks that depth).
    if (dq) {
      if (c == "\"") { dq = 0; i++; continue }
      if (c == "\\") { add(c); add(ch(i + 1)); i += 2; continue }
      if (c == "$" && ch(i + 1) == "(" && ch(i + 2) != "(") {
        emit("$(w"); depth++; ga[depth] = 1; dqat[depth] = 1; dq = 0; i += 2; continue
      }
      add(c); quoted = 1; i++; continue
    }
    if (c == "\\") {
      if (ch(i + 1) != "\n") add(ch(i + 1))
      i += 2; continue
    }
    if (c == "\"") { dq = 1; inword = 1; quoted = 1; i++; continue }
    if (c == "\047" || c == "`") {
      j = i + 1
      while (j <= n && C[j] != c) {
        if (c == "`" && C[j] == "\\") { add(C[j]); j++ }
        add(ch(j)); j++
      }
      inword = 1; quoted = 1
      i = j + 1; continue
    }
    # Arithmetic, $((...)) or ((...)), is opaque: a << in it is a shift.
    if ((c == "$" && ch(i + 1) == "(" && ch(i + 2) == "(") || (c == "(" && ch(i + 1) == "(")) {
      j = (c == "$") ? i + 3 : i + 2; p = 2
      while (j <= n && p > 0) { if (C[j] == "(") p++; else if (C[j] == ")") p--; j++ }
      add("0"); i = j; continue
    }
    if (c == "#" && !inword) { while (i <= n && C[i] != "\n") i++; continue }
    if (c == " " || c == "\t") { flush(); i++; continue }
    if (c == "\n") {
      emit("nl"); i++
      for (h = 1; h <= np; h++) {
        dl = length(delim[h]); found = 0
        while (i <= n && !found) {
          j = i; while (j <= n && C[j] != "\n") j++
          s = i
          if (strip[h]) while (s < j && C[s] == "\t") s++
          if (j - s == dl) {
            line = ""
            for (k = s; k < j; k++) line = line C[k]
            found = (line == delim[h])
          }
          i = j + 1
        }
      }
      np = 0; continue
    }
    if (c == "<" && ch(i + 1) == "<" && ch(i + 2) == "<") { add("<<<"); i += 3; continue }
    if (c == "<" && ch(i + 1) == "<") {
      flush(); k = i + 2; np++; strip[np] = 0; delim[np] = ""
      if (ch(k) == "-") { strip[np] = 1; k++ }
      while (ch(k) == " " || ch(k) == "\t") k++
      while (k <= n && ch(k) !~ /[ \t\n;&|()<>]/) {
        if (ch(k) != "\047" && ch(k) != "\"" && ch(k) != "\\") delim[np] = delim[np] ch(k)
        k++
      }
      i = k; continue
    }
    if (c == "&") {
      if (ch(i + 1) == "&") { emit("&&"); i += 2; continue }
      if (word ~ /[<>]$/) { add(c); i++; continue }
      emit("&"); i++; continue
    }
    if (c == "|") { if (ch(i + 1) == "|") { emit("||"); i += 2 } else { emit("|"); i++ }; continue }
    if (c == ";") { emit(";"); i++; continue }
    if (c == "(") { emit("("); depth++; i++; continue }
    # A $( glued to a word (GH_TOKEN=$(...), x$(...)) is part of that word:
    # "$(w" and ")w" mark it, and text glued after it continues the word.
    if (c == "$" && ch(i + 1) == "(") {
      att = inword; emit(att ? "$(w" : "$("); depth++; ga[depth] = att; i += 2; continue
    }
    if (c == ")") {
      back = dqat[depth]; att = ga[depth]; dqat[depth] = 0; ga[depth] = 0
      if (depth > 0) depth--
      emit(att ? ")w" : ")"); i++
      if (back) { dq = 1; inword = 1; quoted = 1 }
      if (att) cont = 1
      continue
    }
    add(c); i++
  }
  flush()

  # Match every group opener with its closer, so a scan can step over one.
  sp = 0
  for (t = 1; t <= nt; t++) {
    if (ty[t] != "op") continue
    if (va[t] == "(" || va[t] == "$(" || va[t] == "$(w") stk[++sp] = t
    else if ((va[t] == ")" || va[t] == ")w") && sp > 0) mt[stk[sp--]] = t
  }
  SEP = "^(nl|;|&&|[|][|]|[|]|&|[)]|[)]w)$"

  # start: the next word is in command position. A VAR=value prefix, a
  # keyword and a wrapper (command, exec, nohup, builtin, env, timeout, with
  # their options and the timeout duration) keep it. An attached $( group is
  # part of its word, so the outer command resumes as it was after the group.
  start = 1; gs = 0
  for (t = 1; t <= nt; t++) {
    if (ty[t] == "c") continue
    if (ty[t] == "op") {
      v = va[t]
      if (v == ")" || v == ")w") {
        moved = ""
        while (nc > 0 && cdd[nc] > de[t]) { if (gw[nc] != "") moved = gw[nc]; nc-- }
        if (moved != "") { nc++; kd[nc] = "nohead"; cdd[nc] = de[t]; gw[nc] = moved; cdp[nc] = moved }
        if (v == ")w" && gs > 0) {
          start = s_start[gs]; opts = s_opts[gs]; dur = s_dur[gs]; pend = s_pend[gs]; gs--
        } else start = 0
      } else if (v == "$(w") {
        gs++; s_start[gs] = start; s_opts[gs] = opts; s_dur[gs] = dur; s_pend[gs] = pend
        start = 1; opts = 0; dur = 0; pend = 0
      } else { start = 1; opts = 0; dur = 0; pend = 0 }
      continue
    }
    if (!start) continue
    w = va[t]
    if (pend) { pend = 0; continue }
    if (opts && w ~ /^-/) {
      if (w ~ /^(-u|-C|-S|-s|-k|--unset|--chdir|--split-string|--signal|--kill-after)$/) pend = 1
      continue
    }
    opts = 0
    if (dur) { dur = 0; continue }
    if (ty[t] == "w" && w ~ /^([{]|!|if|elif|then|else|while|until|do|time)$/) continue
    if (w ~ /^[A-Za-z_][A-Za-z0-9_]*=/) continue
    if (ty[t] == "w" && w ~ /^(command|exec|nohup|builtin|env)$/) { opts = 1; continue }
    if (ty[t] == "w" && w == "timeout") { opts = 1; dur = 1; continue }
    start = 0
    if (ty[t] == "w" && w == "cd") {
      # A target the hook cannot read without running something (a $( group,
      # extra words) is recorded empty, which makes the hook fail open.
      nc++; kd[nc] = "cd"; cdd[nc] = de[t]; gw[nc] = ""
      if (t == nt || (ty[t + 1] == "op" && va[t + 1] ~ SEP)) cdp[nc] = "~"
      else if (ty[t + 1] != "op" && (t + 1 == nt || (ty[t + 2] == "op" && va[t + 2] ~ SEP))) cdp[nc] = va[t + 1]
      else cdp[nc] = ""
      continue
    }
    if (ty[t] == "w" && (w == "pushd" || w == "popd")) {
      nc++; kd[nc] = "nodir"; cdd[nc] = de[t]; gw[nc] = ""; cdp[nc] = w
      continue
    }
    # git checkout and git switch move HEAD. Only -b/-B <name> and -c/-C <name>
    # with no git options in front name the branch; any other form is "nohead".
    if (ty[t] == "w" && w ~ /(^|\/)git$/) {
      a = t + 1; g = 0
      while (a <= nt && ty[a] == "w" && va[a] ~ /^-/) {
        if (va[a] ~ /^(-C|-c|--git-dir|--work-tree|--namespace|--config-env)$/) a++
        a++; g = 1
      }
      if (a <= nt && ty[a] == "w" && (va[a] == "checkout" || va[a] == "switch")) {
        nc++; kd[nc] = "nohead"; cdd[nc] = de[t]; gw[nc] = "git " va[a]; cdp[nc] = gw[nc]
        fl = (va[a] == "checkout") ? "^-[bB]$" : "^-[cC]$"
        for (f = a + 1; !g && f <= nt && ty[f] != "op"; f++) {
          if (ty[f] != "w" || va[f] !~ fl) continue
          b = (f < nt && ty[f + 1] != "op") ? va[f + 1] : ""
          if (f + 2 <= nt && (ty[f + 2] == "c" || va[f + 2] == "$(w")) b = ""
          kd[nc] = "new"; cdp[nc] = gw[nc] " " va[f] "\t" b
          break
        }
      }
      continue
    }
    if (ty[t] == "w" && w ~ /(^|\/)gh$/ && t + 2 <= nt && ty[t + 1] == "w" && va[t + 1] == "pr" \
        && ty[t + 2] == "w" && (va[t + 2] == "create" || va[t + 2] == "new")) {
      print "match"
      for (k = 1; k <= nc; k++) print kd[k] "\t" cdp[k]
      for (a = t + 3; a <= nt; a++) {
        if (ty[a] == "c") continue
        if (ty[a] == "op") {
          if ((va[a] == "$(" || va[a] == "$(w") && mt[a]) { a = mt[a]; continue }
          break
        }
        if (va[a] == "--head" || va[a] == "-H") {
          b = (a < nt && ty[a + 1] != "op") ? va[a + 1] : ""
          if (a + 2 <= nt && (ty[a + 2] == "c" || va[a + 2] == "$(w")) b = ""
          print "head\t" b; a++
        }
        else if (va[a] ~ /^--head=/) print "head\t" ((a < nt && (ty[a + 1] == "c" || va[a + 1] == "$(w")) ? "" : substr(va[a], 8))
        else if (ty[a] == "w" && va[a] ~ /^-H./) print "head\t" substr(va[a], 3)
      }
      exit
    }
  }
}'

if ! plan=$(awk "$plan_awk" <<<"$cmd" 2>/dev/null); then
  notice "cannot parse the command, so the pre-PR review nudge is off for this call"
  exit 0
fi
[ -n "$plan" ] || exit 0

# The nudge is on only when gadfly says so. A gadfly that is missing or that
# fails turns it off for this call; the notice names why.
if ! gadfly=$(command -v gadfly 2>/dev/null); then
  if [ -x "$HOME/.local/bin/gadfly" ]; then
    gadfly=$HOME/.local/bin/gadfly
  else
    notice "gadfly is not on PATH, so the pre-PR review nudge is off for this call"
    exit 0
  fi
fi
# stderr goes to a file of its own: gadfly can print a notice there, such as
# one about a newer release, and stdout has to stay one JSON object.
if ! err=$(mktemp "${TMPDIR:-/tmp}/gadfly-pr-nudge.XXXXXX" 2>/dev/null); then
  notice "cannot make a temporary file, so the pre-PR review nudge is off for this call"
  exit 0
fi
trap 'rm -f "$err"' EXIT
if ! settings=$("$gadfly" settings --format json 2>"$err"); then
  # gadfly puts a fix: line after its error: line, and the error says what failed.
  why=$(grep -m 1 '^error: ' "$err" 2>/dev/null || tail -n 1 "$err" 2>/dev/null || true)
  notice "gadfly settings failed (${why:-it gave no reason}), so the pre-PR review nudge is off for this call"
  exit 0
fi
if ! on=$(jq -r '."hooks.prNudge".value' <<<"$settings" 2>/dev/null); then
  notice "gadfly settings printed no JSON, so the pre-PR review nudge is off for this call"
  exit 0
fi
[ "$on" = true ] || exit 0

# The skill's name carries the plugin's, which is read from the manifest, so a
# plugin under another name names its own skill.
plugin=gadfly
manifest="${CLAUDE_PLUGIN_ROOT:-}/.claude-plugin/plugin.json"
if name=$(jq -r '.name // empty' "$manifest" 2>/dev/null) && [ -n "$name" ]; then
  plugin=$name
fi

dir=$(jq -r '.cwd // "."' <<<"$input")
# new is the branch a checkout -b or switch -c before gh pr create makes; why,
# when set, says why HEAD there cannot be known. --head wins over both.
head='' has_head=0 new='' why=''
while IFS= read -r line; do
  case $line in
    cd$'\t'*)
      p=${line#cd$'\t'}
      # The awk pass hands over a literal ~, so these patterns quote it on purpose.
      # shellcheck disable=SC2088
      case $p in
        '~') p=$HOME ;;
        '~/'*) p=$HOME/${p#'~/'} ;;
      esac
      case $p in
        '' | -* | '~'* | *'$'* | *'`'*)
          notice "cannot tell which directory the cd before gh pr create moves to, so the pre-PR review nudge is off for this call"
          exit 0
          ;;
        /*) dir=$p ;;
        *) dir=$dir/$p ;;
      esac
      # The cd may stay in the checkout that has the new branch, or leave it.
      [ -z "$new" ] || why="cannot tell which branch is checked out after the cd that follows $what"
      ;;
    new$'\t'*)
      line=${line#new$'\t'}
      what=${line%%$'\t'*} new=${line#*$'\t'} why=''
      case $new in
        '' | *'$'* | *'`'*) why="cannot tell which branch $what names" ;;
      esac
      ;;
    nohead$'\t'*)
      why="cannot tell which branch the ${line#nohead$'\t'} before gh pr create leaves checked out"
      ;;
    nodir$'\t'*)
      notice "cannot tell which directory the ${line#nodir$'\t'} before gh pr create moves to, so the pre-PR review nudge is off for this call"
      exit 0
      ;;
    head$'\t'*)
      head=${line#head$'\t'}
      has_head=1
      ;;
  esac
done <<<"$plan"

if ! cd "$dir" 2>/dev/null; then
  notice "cannot enter $dir, where gh pr create runs, so the pre-PR review nudge is off for this call"
  exit 0
fi
if [ "$has_head" = 1 ]; then
  # gh accepts <owner>:<branch>; git refuses ':' in a branch name, so the
  # branch is whatever follows the last colon.
  branch=${head##*:}
  case $branch in
    '' | *'$'* | *'`'*)
      notice "cannot tell which branch --head names, so the pre-PR review nudge is off for this call"
      exit 0
      ;;
  esac
elif [ -n "$why" ]; then
  notice "$why, so the pre-PR review nudge is off for this call"
  exit 0
elif [ -n "$new" ]; then
  branch=$new
elif ! branch=$(git rev-parse --abbrev-ref HEAD 2>/dev/null); then
  notice "$PWD is not a git checkout, so the pre-PR review nudge is off for this call"
  exit 0
fi
if ! marks=$(git rev-parse --git-path gadfly-pr-nudged 2>/dev/null); then
  notice "$PWD is not a git checkout, so the pre-PR review nudge is off for this call"
  exit 0
fi

grep -Fqx -- "$branch" "$marks" 2>/dev/null && exit 0
# The braces put the redirect's own error (a directory, no permission) under 2>/dev/null.
if ! { printf '%s\n' "$branch" >>"$marks"; } 2>/dev/null; then
  notice "cannot record $branch in $marks, so the pre-PR review nudge is off for this call"
  exit 0
fi
# The blocked call ran nothing, so a commit or checkout -b before gh pr create
# in it did not happen. The review runs in branch mode where the PR is opened
# from, after that work is committed, or it would read only the dirty tree.
# shellcheck disable=SC2016 # the backticks are literal text in the message
printf 'Before opening a PR from %s, review it. In %s, with %s checked out, commit any pending work, then run the %s:gadfly-review-local skill there with the argument `branch`, so that it reviews the whole branch and not only uncommitted changes. That skill reports and stops; do not stop with it. Fix every blocking or issue finding it reports without asking the user, except one you can show is wrong, which you name with the reason in the PR body. List its suggestions, and any item it leaves to human judgment, in the PR body without changing code for them. Commit the fixes, push the branch, then run gh pr create again. If that review already ran on this branch and its blocking and issue findings are fixed, run gh pr create again now. This check asks once per branch.\n' "$branch" "$PWD" "$branch" "$plugin" >&2
exit 2
