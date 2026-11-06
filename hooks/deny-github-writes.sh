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

# The patterns below match bare words, so two normalized views are built.
# Both drop quotes and backslashes ('g''h' and g\h are gh to the shell).
# `cmd` also folds a $(which gh) lookup or any path prefix to the command name,
# and the command-name rules read it. `raw` keeps paths, and the rules on option
# values (--input=/tmp/q, query=@./q, -XPOST) read it, so neither fold can hide
# text from the other kind of rule.
tools='gh|git|loupe|(ba|z|da|k)?sh|xargs|parallel|find|env'
raw=$(printf '%s' "$cmd" | tr -d "'\"\\\\")
cmd=$(printf '%s' "$raw" | sed -E \
  -e "s#\\\$\\((which|command -v) +($tools)\\)#\\2#g" \
  -e "s#(^|[[:space:];&|(])[^[:space:];&|()]*/($tools)([[:space:]]|\$)#\\1\\2\\4#g")

deny() {
  jq -nc --arg reason "$1" '{hookSpecificOutput: {hookEventName: "PreToolUse", permissionDecision: "deny", permissionDecisionReason: $reason}}'
  exit 0
}

# This is a guard for agents that follow their contract, not a sandbox: a
# command built at run time cannot be read here, so indirection around these
# tools is denied rather than parsed.
if printf '%s' "$cmd" | grep -qE '(^|[^[:alnum:]_])(gh|git|loupe)([^[:alnum:]_]|$)' \
  && printf '%s' "$cmd" | grep -qE '(^|[[:space:];&|(])(eval|source|(ba|z|da|k)?sh([[:space:]]+-[^[:space:]]+)*[[:space:]]+-[[:alpha:]]*c)([[:space:]]|$)|(xargs|-exec|-execdir|parallel)[^;&|]*(^|[^[:alnum:]_])(gh|git|loupe)([^[:alnum:]_]|$)'; then
  deny "gadfly agents never write to GitHub: eval, source, sh -c, xargs, find -exec and parallel around gh, git or loupe are denied, because the command they run cannot be checked. Run the command directly."
fi

# A review agent needs no credentials of its own: reading the token in any
# form, or defining an alias that could hide a write, is denied.
if printf '%s' "$cmd" | grep -qiE '(^|[[:space:];&|(])gh[[:space:]]+(auth|alias)([[:space:]]|$)|hosts\.yml|(GH|GITHUB)_(ENTERPRISE_)?TOKEN'; then
  deny "gadfly agents never write to GitHub: gh auth, gh alias, the gh hosts file and the GitHub token variables are denied."
fi

# `gh pr <verb>` that writes, anywhere in the command line (compound commands included).
if printf '%s' "$cmd" | grep -qE '(^|[[:space:];&|(])gh[[:space:]]+pr[[:space:]]+(review|comment|merge|edit|close|ready|reopen|create|checkout|update-branch|lock|unlock)([[:space:]]|$)'; then
  deny "gadfly agents never write to GitHub: gh pr review/comment/merge/edit/close/ready/reopen/create/checkout/update-branch/lock/unlock is denied. Report the finding; the orchestrator files it and the human publishes."
fi

# Writes through the other gh subcommands.
if printf '%s' "$cmd" | grep -qE '(^|[[:space:];&|(])gh[[:space:]]+(issue[[:space:]]+(comment|create|close|edit|delete|reopen|lock|unlock|pin|unpin|transfer|develop)|release[[:space:]]+(create|delete|edit|upload|delete-asset)|workflow[[:space:]]+(run|enable|disable)|run[[:space:]]+(rerun|cancel|delete)|repo[[:space:]]+(create|delete|edit|rename|archive|unarchive|fork|sync)|label[[:space:]]+(create|edit|delete|clone)|secret[[:space:]]+(set|delete)|variable[[:space:]]+(set|delete)|gist[[:space:]]+(create|edit|delete))([[:space:]]|$)'; then
  deny "gadfly agents never write to GitHub: the write verbs of gh issue, release, workflow, run, repo, label, secret, variable and gist are denied."
fi

if printf '%s' "$cmd" | grep -qE '(^|[[:space:];&|(])gh[[:space:]]+api([[:space:]]|$)'; then
  # -XPOST attaches the value, so the method is read with and without a space.
  if printf '%s' "$raw" | grep -oiE '(^|[[:space:]])(-X|--method)[[:space:]=]*[^[:space:]]+' \
    | sed -E 's/^[[:space:]]*(-X|--method)[[:space:]=]*//' | grep -qviE '^["'\'']?GET["'\'']?$'; then
    deny "gadfly agents never write to GitHub: gh api with any method other than GET is denied."
  fi
  if printf '%s' "$cmd" | grep -qE 'gh[[:space:]]+api[[:space:]]+graphql'; then
    if printf '%s' "$raw" | grep -qE '(^|[^[:alnum:]_])mutation([^[:alnum:]_]|$)'; then
      deny "gadfly agents never write to GitHub: a GraphQL mutation is denied."
    fi
    if printf '%s' "$raw" | grep -qE '(^|[[:space:]])--input([[:space:]=]|$)|=@'; then
      deny "gadfly agents never write to GitHub: gh api graphql --input and field=@file are denied, because a mutation in a file cannot be checked here. Pass the query inline with -f query=."
    fi
  # Body fields on a REST endpoint switch gh api to POST, unless the method is
  # an explicit GET, which sends them as query parameters instead.
  elif printf '%s' "$raw" | grep -qE '(^|[[:space:]])(-f|-F|--field|--raw-field|--input)([[:space:]=]|$)' \
    && ! printf '%s' "$raw" | grep -qiE '(^|[[:space:]])(-X|--method)[[:space:]=]+GET([[:space:]]|$)'; then
    deny "gadfly agents never write to GitHub: gh api with -f, -F, --field, --raw-field or --input sends a POST. Use a plain GET, or pass -X GET for query parameters."
  fi
fi

# git push, with any global options between git and push.
if printf '%s' "$cmd" | grep -qE '(^|[[:space:];&|(])git[[:space:]]+((-[Cc][[:space:]]+[^[:space:]]+|--(git-dir|work-tree|namespace|exec-path)[[:space:]]+[^[:space:]]+|-[A-Za-z]+|--[a-z-]+(=[^[:space:]]+)?)[[:space:]]+)*push([[:space:]]|$)'; then
  deny "gadfly agents never push: git push is denied. Nothing you do in a review tree is meant to leave the machine."
fi
# Git reads config keys case-insensitively, so alias definitions are matched with -i.
if printf '%s' "$cmd" | grep -qiE '(^|[[:space:];&|(])git[[:space:]]+([^;&|]*[[:space:]])?(send-pack|http-push|--config-env|-c[[:space:]]*alias\.|config[[:space:]][^;&|]*alias\.)|GIT_CONFIG_(KEY|VALUE|COUNT|PARAMETERS)'; then
  deny "gadfly agents never push: git send-pack, git http-push, git alias definitions, --config-env and GIT_CONFIG_* variables are denied."
fi

if printf '%s' "$cmd" | grep -qE '(^|[[:space:];&|(])loupe[[:space:]]+(publish|review)([[:space:]]|$)'; then
  deny "loupe publish and loupe review are human-only, and a gadfly agent files nothing into loupe itself: the orchestrator does, from the main thread."
fi

exit 0
