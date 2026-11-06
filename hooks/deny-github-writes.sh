#!/usr/bin/env bash
# PreToolUse guard: inside a gadfly reviewer, verifier or codebase-reviewer,
# deny any Bash call that writes to GitHub, pushes, or publishes to loupe. The
# main thread is exempt, because the human publishes from there.
set -euo pipefail

# When the guard cannot run it allows the call and says so, so a silent pass
# never looks like an enforced one.
# stderr from a hook that exits 0 is shown only in verbose mode, so the notice
# also goes out as a systemMessage, which the user sees. printf builds the JSON
# because jq may be the thing that is missing.
notice() {
  printf 'deny-github-writes: %s\n' "$1" >&2
  printf '{"systemMessage":"deny-github-writes: %s"}\n' "$(printf '%s' "$1" | sed 's/[\\"]/\\&/g')"
}

if ! command -v jq >/dev/null 2>&1; then
  notice "jq is missing, so the write guard is disabled for this call"
  exit 0
fi

input=$(cat)
if ! agent=$(printf '%s' "$input" | jq -r '.agent_type // ""' 2>/dev/null); then
  notice "hook input is not JSON, so the write guard is disabled for this call"
  exit 0
fi
# Claude Code sets agent_type only inside a subagent call, so the main thread
# arrives without it and is allowed.
[ -n "$agent" ] || exit 0

# agent_type is namespaced by the plugin name, so the name is read from the
# manifest under CLAUDE_PLUGIN_ROOT rather than hardcoded, and a rename keeps
# the guard.
manifest="${CLAUDE_PLUGIN_ROOT:-}/.claude-plugin/plugin.json"
if ! plugin=$(jq -r '.name // empty' "$manifest" 2>/dev/null) || [ -z "$plugin" ]; then
  notice "cannot read the plugin name from $manifest, so the write guard is disabled for this call"
  exit 0
fi
case "$agent" in
  "$plugin:reviewer"|"$plugin:verifier"|"$plugin:codebase-reviewer") ;;
  *) exit 0 ;;
esac

cmd=$(printf '%s' "$input" | jq -r '.tool_input.command // ""')
[ -n "$cmd" ] || exit 0

# This is a guard for agents that follow their contract, not a sandbox. The
# command is split into simple commands and each one is judged by its command
# word, so a search term such as `git grep eval` is not mistaken for a command.
# Quotes and backslashes are dropped first ('g''h' and g\h are gh to the shell),
# which also exposes the commands inside an sh -c string.

deny() {
  jq -nc --arg reason "$1" '{hookSpecificOutput: {hookEventName: "PreToolUse", permissionDecision: "deny", permissionDecisionReason: $reason}}'
  exit 0
}

lower() { printf '%s' "$1" | tr '[:upper:]' '[:lower:]'; }

# shellcheck disable=SC2016 # the $( and backticks are literal text to match
raw=$(printf '%s' "$cmd" | tr -d "'\"\\\\" \
  | sed -E 's#\$\((which|command -v|type -p) +([^)]+)\)#\2#g; s#`(which|command -v|type -p) +([^`]+)`#\2#g')

mentions_tool=false
if printf '%s' "$raw" | grep -qE '(^|[^[:alnum:]_.-])(gh|git|loupe)([^[:alnum:]_-]|$)'; then
  mentions_tool=true
fi

# Reading the token in any form is denied: a review agent needs none of its own.
if printf '%s' "$raw" | grep -qE '\$\{?(GH|GITHUB)_(ENTERPRISE_)?TOKEN|\.config/gh(/|[[:space:]]|$)|hosts\.yml|/proc/[^[:space:]]*/environ'; then
  deny "gadfly agents never write to GitHub: reading the GitHub token or the gh config folder is denied."
fi

is_tool() {
  case "$1" in gh|git|loupe|sh|bash|zsh|dash|ksh) return 0 ;; *) return 1 ;; esac
}

check_gh() {
  # -R and --repo take a value and may come before the subcommand.
  while [ "${#w[@]}" -gt 1 ]; do
    case "${w[1]}" in
      -R|--repo) w=("${w[0]}" "${w[@]:3}") ;;
      -*) w=("${w[0]}" "${w[@]:2}") ;;
      *) break ;;
    esac
  done
  local sub="${w[1]:-}" verb
  # Flags may also sit between the command group and its verb (gh pr -R o/r merge).
  while [ "$sub" != api ] && [ "${#w[@]}" -gt 2 ]; do
    case "${w[2]}" in
      -R|--repo) w=("${w[@]:0:2}" "${w[@]:4}") ;;
      -*) w=("${w[@]:0:2}" "${w[@]:3}") ;;
      *) break ;;
    esac
  done
  verb="${w[2]:-}"
  if [ "$sub" = label ] && [ "$verb" = clone ]; then
    deny "gadfly agents never write to GitHub: gh label clone is denied."
  fi
  case "$sub" in
    auth|alias)
      deny "gadfly agents never write to GitHub: gh auth and gh alias are denied." ;;
    pr)
      case "$verb" in review|comment|merge|edit|close|ready|reopen|create|checkout|update-branch|lock|unlock)
        deny "gadfly agents never write to GitHub: gh pr $verb is denied. Report the finding; the orchestrator files it and the human publishes." ;;
      esac ;;
    issue|release|workflow|run|repo|label|secret|variable|gist|project|cache|ruleset)
      case "$verb" in comment|create|close|edit|delete|reopen|lock|unlock|pin|unpin|transfer|develop|upload|delete-asset|run|enable|disable|rerun|cancel|rename|archive|unarchive|fork|sync|set|item-add|item-edit|item-delete|link|unlink)
        deny "gadfly agents never write to GitHub: gh $sub $verb is denied." ;;
      esac ;;
    api) check_gh_api ;;
  esac
  return 0
}

check_gh_api() {
  local i word method="" fields=false graphql=false file_input=false mutation=false
  for ((i = 2; i < ${#w[@]}; i++)); do
    word="${w[i]}"
    case "$word" in
      graphql) graphql=true ;;
      --method=*) method="${word#--method=}" ;;
      --method) method="${w[i+1]:-}"; i=$((i + 1)) ;;
      --input|--input=*) fields=true; file_input=true ;;
      --field|--field=*|--raw-field|--raw-field=*) fields=true ;;
      --*) ;;
      -*)
        # A short-flag cluster: -X takes the rest as its value (-XPOST, -iXPOST),
        # and f or F before it marks a body field (-f, -Fkey=v, -if).
        local flags="${word#-}" head
        head="${flags%%X*}"
        case "$head" in *f*|*F*) fields=true ;; esac
        if [ "$head" != "$flags" ]; then
          method="${flags#*X}"
          if [ -z "$method" ]; then method="${w[i+1]:-}"; i=$((i + 1)); fi
        fi ;;
    esac
    case "$word" in *=@*) file_input=true ;; esac
    case "$word" in *mutation*) mutation=true ;; esac
  done
  if [ -n "$method" ] && [ "$(lower "$method")" != "get" ]; then
    deny "gadfly agents never write to GitHub: gh api with any method other than GET is denied."
  fi
  if $graphql; then
    if $mutation; then
      deny "gadfly agents never write to GitHub: a GraphQL mutation is denied."
    fi
    if $file_input; then
      deny "gadfly agents never write to GitHub: gh api graphql --input and field=@file are denied, because a mutation in a file cannot be checked here. Pass the query inline with -f query=."
    fi
  elif $fields && [ "$(lower "$method")" != "get" ]; then
    deny "gadfly agents never write to GitHub: gh api with -f, -F, --field, --raw-field or --input sends a POST. Use a plain GET, or pass -X GET for query parameters."
  fi
  return 0
}

check_http() {
  local k word flags method_write=false body=false
  printf '%s' "$raw" | grep -qiE '(api|uploads)\.github\.com|github\.com/api|/graphql' || return 0
  # HTTPie and xh read a body from stdin or from request items and then
  # default to POST, which a word scan cannot rule out. Review agents have
  # gh api for reads, so these clients are denied against the GitHub API.
  case "${w[0]##*/}" in http|https|xh)
    deny "gadfly agents never write to GitHub: http, https and xh against the GitHub API are denied. Use gh api." ;;
  esac
  for ((k = 1; k < ${#w[@]}; k++)); do
    word="${w[k]}"
    case "$word" in
      # wget accepts any unambiguous prefix of a long option, so prefixes match.
      --request|--meth|--metho|--method) [ "$(lower "${w[k+1]:-}")" != get ] && method_write=true ;;
      --request=*|--meth*=*) [ "$(lower "${word#*=}")" != get ] && method_write=true ;;
      --data*|--form*|--upload*|--json*|--post-*|--body*) body=true ;;
      # wget -e runs a wgetrc command such as method=POST, so it is denied here.
      --exe*) [ "${w[0]##*/}" = wget ] && body=true ;;
      --*) ;;
      # wget's short options (-T timeout, -d debug, -nd) are not curl's, and its
      # body options are all long, so short clusters are read for curl only.
      -*)
        if [ "${w[0]##*/}" != curl ]; then
          case "$word" in -*e*) [ "${w[0]##*/}" = wget ] && body=true ;; esac
          continue
        fi
        # A short-flag cluster: X takes the rest as the method, and d, F or T
        # sends a body (-XPOST, -sd x, -Fa=b).
        flags="${word#-}"
        case "${flags%%X*}" in *d*|*F*|*T*) body=true ;; esac
        if [ "${flags%%X*}" != "$flags" ]; then
          word="${flags#*X}"
          [ -z "$word" ] && word="${w[k+1]:-}"
          [ "$(lower "$word")" != get ] && method_write=true
        fi ;;
    esac
  done
  # curl -G would turn -d fields into a query, but telling its -G from a value
  # needs a full option parser, so any body is denied: use gh api -X GET.
  if $method_write || $body; then
    deny "gadfly agents never write to GitHub: a write request to the GitHub API is denied."
  fi
  return 0
}

check_git() {
  local i=1 word value sub
  # Global options come before the subcommand. -c and --config-env can define
  # an alias that hides a push, and git reads config keys case-insensitively.
  while [ "$i" -lt "${#w[@]}" ]; do
    word="${w[i]}"
    case "$word" in
      -C|-c|--git-dir|--work-tree|--namespace|--exec-path|--super-prefix|--config-env)
        value="${w[i+1]:-}"; i=$((i + 2)) ;;
      --config-env=*|--git-dir=*|--work-tree=*|--namespace=*|--exec-path=*|--super-prefix=*)
        value="$word"; i=$((i + 1)) ;;
      -c*) value="${word#-c}"; i=$((i + 1)) ;;
      -*) value=""; i=$((i + 1)) ;;
      *) break ;;
    esac
    case "$word" in --config-env*) deny "gadfly agents never push: git --config-env is denied." ;; esac
    case "$(lower "$value")" in alias.*) deny "gadfly agents never push: git -c alias definitions are denied." ;; esac
  done
  sub="${w[i]:-}"
  case "$sub" in
    push|send-pack|http-push|credential)
      deny "gadfly agents never push: git $sub is denied. Nothing you do in a review tree is meant to leave the machine." ;;
    config)
      local j has_alias=false reading=false
      for ((j = i + 1; j < ${#w[@]}; j++)); do
        case "$(lower "${w[j]}")" in
          alias.*) has_alias=true ;;
          --get|--get-all|--get-regexp|--list|-l|get) reading=true ;;
        esac
      done
      if $has_alias && ! $reading; then
        deny "gadfly agents never push: writing a git alias is denied."
      fi ;;
  esac
  return 0
}

# Each simple command gets its own line: ; & | ( ) and backticks end one.
# shellcheck disable=SC2020 # each of the six characters maps to a newline
segments=$(printf '%s\n' "$raw" | tr ';&|()`' '\n\n\n\n\n\n')
while IFS= read -r seg; do
  read -ra w <<< "$seg" || true
  # A word that starts with # begins a comment, which the shell never runs.
  for ((k = 0; k < ${#w[@]}; k++)); do
    case "${w[k]}" in '#'*) w=("${w[@]:0:k}"); break ;; esac
  done
  [ "${#w[@]}" -gt 0 ] || continue
  words=("${w[@]}")

  # Drop the words that run the next one: variable assignments, env and its
  # options, and wrappers such as command, exec, time and nohup. An env with no
  # command left prints the environment, token included.
  ran_env=false
  while [ "${#w[@]}" -gt 0 ]; do
    case "${w[0]}" in
      GIT_CONFIG_KEY*|GIT_CONFIG_VALUE*|GIT_CONFIG_COUNT=*|GIT_CONFIG_PARAMETERS=*)
        deny "gadfly agents never push: GIT_CONFIG_* variables are denied, because they can define an alias that hides a push." ;;
      env) ran_env=true; w=("${w[@]:1}") ;;
      timeout)
        # timeout takes a duration before the command, and -s and -k take values.
        w=("${w[@]:1}")
        while [ "${#w[@]}" -gt 0 ]; do
          case "${w[0]}" in -s|-k) w=("${w[@]:2}") ;; -*) w=("${w[@]:1}") ;; *) break ;; esac
        done
        [ "${#w[@]}" -gt 0 ] && w=("${w[@]:1}") ;;
      -u|-g|-n|-C|-S|-o|-e|-i|-p|-c)
        # Option values for sudo, nice, env, stdbuf and ionice.
        w=("${w[@]:2}") ;;
      [A-Za-z_]*=*|command|builtin|exec|time|nohup|nice|sudo|doas|stdbuf|setsid|ionice|chrt|unbuffer|caffeinate|watch|flock|'{'|'!'|if|then|else|elif|while|until|do|-*)
        w=("${w[@]:1}") ;;
      *) break ;;
    esac
  done
  if [ "${#w[@]}" -eq 0 ] && $ran_env; then
    deny "gadfly agents never write to GitHub: env with no command is denied, because it prints the GitHub token."
  fi

  name="${w[0]:-}"
  name="${name##*/}"
  [ "${#w[@]}" -eq 0 ] || w[0]="$name"
  case "$name" in
    gh) check_gh ;;
    git) check_git ;;
    loupe)
      case "${w[1]:-}" in publish|review)
        deny "loupe publish and loupe review are human-only, and a gadfly agent files nothing into loupe itself: the orchestrator does, from the main thread." ;;
      esac ;;
    eval|source|.)
      if $mentions_tool; then
        deny "gadfly agents never write to GitHub: $name around gh, git or loupe is denied, because the command it runs cannot be checked. Run the command directly."
      fi ;;
    sh|bash|zsh|dash|ksh)
      for ((k = 1; k < ${#w[@]}; k++)); do
        case "${w[k]}" in
          -*c*)
            if $mentions_tool; then
              deny "gadfly agents never write to GitHub: $name -c around gh, git or loupe is denied. Run the command directly."
            fi ;;
          -*) ;;
          *) break ;;
        esac
      done ;;
    xargs|parallel)
      for ((k = 1; k < ${#w[@]}; k++)); do
        case "${w[k]}" in
          -I|-n|-P|-L|-d|-E|-s|-a|-j) k=$((k + 1)) ;;
          -*) ;;
          *)
            if is_tool "${w[k]##*/}"; then
              deny "gadfly agents never write to GitHub: $name running ${w[k]##*/} is denied, because the command it runs cannot be checked."
            fi
            break ;;
        esac
      done ;;
    find)
      for ((k = 1; k < ${#w[@]} - 1; k++)); do
        case "${w[k]}" in -exec|-execdir|-ok|-okdir)
          if is_tool "${w[k+1]##*/}"; then
            deny "gadfly agents never write to GitHub: find ${w[k]} running ${w[k+1]##*/} is denied."
          fi ;;
        esac
      done ;;
    printenv)
      deny "gadfly agents never write to GitHub: printenv is denied, because it prints the GitHub token." ;;
    export|declare|typeset|set)
      case "${w[1]:-}" in ''|-p|-x|-px|-xp)
        deny "gadfly agents never write to GitHub: $name ${w[1]:-} is denied, because it prints the environment, token included." ;;
      esac ;;
    \$*)
      if $mentions_tool; then
        deny "gadfly agents never write to GitHub: a command named by a variable cannot be checked when the line uses gh, git or loupe."
      fi ;;
    curl|wget|http|https|xh) check_http ;;
  esac

  # Backstop for wrappers and runners this file does not know (watch, script,
  # an xargs or find -exec sub-command): every gh, git or loupe word in the
  # simple command is judged as if it began the command. A search for the literal text "git push"
  # is denied too. Write the pattern so the words are not adjacent, such as
  # git\s+push.
  for ((p = 0; p < ${#words[@]}; p++)); do
    case "${words[p]##*/}" in
      gh) w=("${words[@]:p}"); w[0]=gh; check_gh ;;
      git) w=("${words[@]:p}"); w[0]=git; check_git ;;
      loupe)
        case "${words[p+1]:-}" in publish|review)
          deny "loupe publish and loupe review are human-only, and a gadfly agent files nothing into loupe itself: the orchestrator does, from the main thread." ;;
        esac ;;
      curl|wget|http|https|xh) w=("${words[@]:p}"); check_http ;;
      printenv) deny "gadfly agents never write to GitHub: printenv is denied, because it prints the GitHub token." ;;
    esac
  done
done <<< "$segments"

exit 0
