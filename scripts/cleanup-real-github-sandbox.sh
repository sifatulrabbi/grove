#!/bin/sh
set -eu

if [ "$#" -ne 1 ] || [ -z "${GH_TOKEN:-}" ] || [ -z "${GROVE_GITHUB_SANDBOX_OWNER_ALLOWLIST:-}" ] || [ -z "${GH_BIN:-}" ]; then
  printf 'usage: GH_TOKEN=... GROVE_GITHUB_SANDBOX_OWNER_ALLOWLIST=... GH_BIN=/absolute/path/to/gh %s /path/to/grove-real-github-cleanup/OWNER--REPOSITORY.txt\n' "$0" >&2
  exit 2
fi
case "$GH_BIN" in
  /usr/bin/gh|/bin/gh|/usr/local/bin/gh|/opt/homebrew/bin/gh) ;;
  *) printf 'refusing untrusted gh binary: %s\n' "$GH_BIN" >&2; exit 2 ;;
esac

manifest=$1
manifest_dir=$(CDPATH= cd -- "$(dirname "$manifest")" && pwd -P)
case "$(basename "$manifest_dir")" in
  grove-real-github-cleanup) ;;
  *) printf 'refusing manifest outside grove-real-github-cleanup: %s\n' "$manifest" >&2; exit 2 ;;
esac
case "$(basename "$manifest")" in
  *--grove-real-sbx-*.txt) ;;
  *) printf 'refusing non-sandbox cleanup manifest: %s\n' "$manifest" >&2; exit 2 ;;
esac
[ -f "$manifest" ] || { printf 'manifest does not exist: %s\n' "$manifest" >&2; exit 2; }
target=$(sed -n '1p' "$manifest")
marker=$(sed -n '2p' "$manifest")
owner=${target%%/*}
repo=${target#*/}
case "$target" in
  */*) ;;
  *) printf 'refusing target without OWNER/REPOSITORY: %s\n' "$target" >&2; exit 2 ;;
esac
case "$repo" in
  grove-real-sbx-*) ;;
  *) printf 'refusing non-sandbox repository: %s\n' "$target" >&2; exit 2 ;;
esac
case ",$GROVE_GITHUB_SANDBOX_OWNER_ALLOWLIST," in
  *,"$owner",*) ;;
  *) printf 'refusing owner outside allowlist: %s\n' "$owner" >&2; exit 2 ;;
esac
case "$owner" in
  ''|*[!A-Za-z0-9-]*) printf 'refusing unsafe owner: %s\n' "$owner" >&2; exit 2 ;;
esac
expected_marker="GROVE_REAL_GITHUB_MARKER=$repo"
if [ "$marker" != "$expected_marker" ]; then
  printf 'refusing ownership marker not bound to repository: %s\n' "$marker" >&2
  exit 2
fi
export GH_HOST=github.com
export GH_CONFIG_DIR="$(dirname "$manifest_dir")/grove-real-github-cleanup-gh"

set +e
response=$("$GH_BIN" api --include "repos/$target" 2>&1)
status=$?
set -e
if [ "$status" -ne 0 ]; then
  if printf '%s\n' "$response" | grep -Eq '^HTTP/[^ ]+[[:space:]]+404\b'; then
    rm -f "$manifest"
    exit 0
  fi
  printf 'refusing deletion because repository existence was ambiguous:\n%s\n' "$response" >&2
  exit 1
fi
set +e
encoded=$("$GH_BIN" api "repos/$target/contents/README.md" --jq .content 2>&1)
status=$?
decoded=$(printf '%s' "$encoded" | tr -d '\n' | base64 -D 2>/dev/null)
if [ "$?" -ne 0 ]; then
  decoded=$(printf '%s' "$encoded" | tr -d '\n' | base64 -d 2>/dev/null)
fi
set -e
if [ "$status" -ne 0 ] || ! printf '%s\n' "$decoded" | grep -Fqx "$marker"; then
  printf 'refusing deletion because ownership marker could not be verified\n' >&2
  exit 1
fi
"$GH_BIN" repo delete "$target" --yes
rm -f "$manifest"
