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

deny() {
  jq -nc --arg reason "$1" '{hookSpecificOutput: {hookEventName: "PreToolUse", permissionDecision: "deny", permissionDecisionReason: $reason}}'
  exit 0
}

# A command counts where its name stands at the start of the line, or after a space, `;`, `&`, `|` or `(`, so
# a compound command is covered.
start='(^|[[:space:];&|(])'

# The verbs of `gh pr` that write.
if printf '%s' "$cmd" | grep -qE "${start}gh[[:space:]]+pr[[:space:]]+(review|comment|merge|edit|close|ready|reopen|create|checkout|update-branch|lock|unlock)([[:space:]]|\$)"; then
  deny "A gadfly agent never writes to GitHub: gh pr review, comment, merge, edit, close, ready, reopen, create, checkout, update-branch, lock and unlock are denied. Report the finding. The skill files it, and the person publishes."
fi

# The verbs of the other gh groups that write.
if printf '%s' "$cmd" | grep -qE "${start}gh[[:space:]]+(issue[[:space:]]+(comment|create|close|edit|delete|reopen|lock|unlock|pin|unpin|transfer|develop)|release[[:space:]]+(create|delete|edit|upload|delete-asset)|workflow[[:space:]]+(run|enable|disable)|run[[:space:]]+(rerun|cancel|delete)|repo[[:space:]]+(create|delete|edit|rename|archive|unarchive|fork|sync)|label[[:space:]]+(create|edit|delete|clone)|secret[[:space:]]+(set|delete)|variable[[:space:]]+(set|delete)|gist[[:space:]]+(create|edit|delete))([[:space:]]|\$)"; then
  deny "A gadfly agent never writes to GitHub: the verbs of gh issue, release, workflow, run, repo, label, secret, variable and gist that write are denied."
fi

if printf '%s' "$cmd" | grep -qE "${start}gh[[:space:]]+api([[:space:]]|\$)"; then
  # A method that writes, given outright.
  if printf '%s' "$cmd" | grep -qiE '(^|[[:space:]])(-X|--method)[[:space:]=]+(POST|PUT|PATCH|DELETE)([[:space:]]|$)'; then
    deny "A gadfly agent never writes to GitHub: gh api with the method POST, PUT, PATCH or DELETE is denied."
  fi
  if printf '%s' "$cmd" | grep -qE 'gh[[:space:]]+api[[:space:]]+graphql'; then
    # A mutation in the command, or one in a file that this script cannot read.
    if printf '%s' "$cmd" | grep -qE '(^|[^[:alnum:]_])mutation([^[:alnum:]_]|$)'; then
      deny "A gadfly agent never writes to GitHub: a GraphQL mutation is denied."
    fi
    if printf '%s' "$cmd" | grep -qE '(^|[[:space:]])--input([[:space:]=]|$)'; then
      deny "A gadfly agent never writes to GitHub: gh api graphql --input is denied, because a mutation in a file cannot be checked here. Pass the query in the command, with -f query=."
    fi
  # A body field on a REST endpoint makes gh api send a POST, unless the method is given as GET, which sends
  # the fields as query parameters.
  elif printf '%s' "$cmd" | grep -qE '(^|[[:space:]])(-f|-F|--field|--raw-field|--input)([[:space:]=]|$)' &&
    ! printf '%s' "$cmd" | grep -qiE '(^|[[:space:]])(-X|--method)[[:space:]=]+GET([[:space:]]|$)'; then
    deny "A gadfly agent never writes to GitHub: gh api with -f, -F, --field, --raw-field or --input sends a POST. Use a plain GET, or pass -X GET to send the fields as query parameters."
  fi
fi

# git push, with any global options between git and push.
if printf '%s' "$cmd" | grep -qE "${start}git[[:space:]]+((-[Cc][[:space:]]+[^[:space:]]+|--(git-dir|work-tree|namespace|exec-path)[[:space:]]+[^[:space:]]+|-[A-Za-z]+|--[a-z-]+(=[^[:space:]]+)?)[[:space:]]+)*push([[:space:]]|\$)"; then
  deny "A gadfly agent never pushes: git push is denied. Nothing that an agent does in a review's tree is meant to leave the machine."
fi

if printf '%s' "$cmd" | grep -qE "${start}loupe[[:space:]]+(publish|review)([[:space:]]|\$)"; then
  deny "loupe publish and loupe review are for the person alone, and a gadfly agent files nothing into loupe: the skill does, from the main session."
fi

exit 0
