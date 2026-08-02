#!/bin/sh
set -eu

if [ "$#" -ne 1 ] || [ -z "${TMUX_BIN:-}" ]; then
  printf 'usage: TMUX_BIN=/absolute/path/to/tmux %s /private/tmp/grove-tmux-XXXXXX/s\n' "$0" >&2
  exit 2
fi
case "$TMUX_BIN" in
  /usr/bin/tmux|/bin/tmux|/usr/local/bin/tmux|/opt/homebrew/bin/tmux) ;;
  *) printf 'refusing untrusted tmux binary: %s\n' "$TMUX_BIN" >&2; exit 2 ;;
esac

socket=$1
case "$socket" in
  /private/tmp/grove-tmux-*/s|/tmp/grove-tmux-*/s) ;;
  *) printf 'refusing non-sandbox tmux socket: %s\n' "$socket" >&2; exit 2 ;;
esac
case "$(basename "$socket")" in
  s) ;;
  *) printf 'refusing unexpected tmux socket basename: %s\n' "$socket" >&2; exit 2 ;;
esac
parent=$(dirname "$socket")
case "$(basename "$parent")" in
  grove-tmux-*) ;;
  *) printf 'refusing unexpected tmux directory: %s\n' "$parent" >&2; exit 2 ;;
esac
if [ -e "$socket" ] && [ ! -S "$socket" ]; then
  printf 'refusing non-socket tmux target: %s\n' "$socket" >&2
  exit 2
fi
if [ -L "$socket" ]; then
  printf 'refusing symlink tmux socket: %s\n' "$socket" >&2
  exit 2
fi
if [ -e "$parent" ]; then
  resolved_parent=$(cd "$parent" && pwd -P)
  case "$resolved_parent" in
    /private/tmp/grove-tmux-*|/tmp/grove-tmux-*) ;;
    *) printf 'refusing symlinked tmux directory: %s\n' "$resolved_parent" >&2; exit 2 ;;
  esac
fi
owner_marker="$parent/grove-real-sandbox.owner"
if [ ! -f "$owner_marker" ] || [ "$(sed -n '1p' "$owner_marker")" != "$socket" ]; then
  printf 'refusing tmux socket without its Grove ownership marker: %s\n' "$socket" >&2
  exit 2
fi

set +e
output=$("$TMUX_BIN" -S "$socket" kill-server 2>&1)
status=$?
set -e
if [ "$status" -ne 0 ]; then
  case "$output" in
    *"no server running"*|*"failed to connect"*) ;;
    *) printf 'tmux cleanup failed: %s\n' "$output" >&2; exit 1 ;;
  esac
fi
rm -f "$socket" "$owner_marker"
