#!/usr/bin/env bash
# Builds pa from this repo, checks it, puts it at ~/.local/bin/pa and keeps the
# version before it as pa.before (LLD 1.1, 15.2 step 1). It takes no argument.
set -euo pipefail

fail() {
	printf 'place.sh: %s\n' "$1" >&2
	exit 1
}

[ "$#" -eq 0 ] || fail "usage: place.sh (no argument)"
[ -n "${HOME:-}" ] || fail "HOME is not set"
repo=$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
dir=$HOME/.local/bin
target=$dir/pa
before=$dir/pa.before

for f in "$target" "$before"; do
	if [ -L "$f" ] || { [ -e "$f" ] && [ ! -f "$f" ]; }; then
		fail "$f is a link or not a regular file"
	fi
done

# The temp folder is next to the target, so each mv below is a rename.
mkdir -p "$dir"
tmp=$(mktemp -d "$dir/.place.XXXXXX")
trap 'rm -rf -- "$tmp"' EXIT

out=$(cd "$repo" && CGO_ENABLED=0 go build -o "$tmp/pa" ./cmd/pa 2>&1) ||
	fail "build failed: ${out##*$'\n'}"

# "migrate status" makes a new store, changes nothing else and exits 0.
mkdir "$tmp/home"
out=$(cd "$tmp/home" && HOME=$tmp/home PA_HOME=$tmp/home/pa PA_CLAUDE_HOME=$tmp/home/claude \
	PA_NO_LAUNCHD=1 PA_NO_SPAWN=1 "$tmp/pa" migrate status 2>&1) ||
	fail "check of the built program failed: ${out##*$'\n'}"

# The same bytes again must not replace pa.before, else the way back is lost.
if [ -f "$target" ] && cmp -s "$tmp/pa" "$target"; then
	echo "$target is in place already; nothing changed"
	exit 0
fi

chmod 0755 "$tmp/pa"
sum=$(shasum -a 256 "$tmp/pa")
had_before=
if [ -f "$target" ]; then
	# A copy and a rename, so that pa is never missing.
	cp -p "$target" "$tmp/before"
	mv -f "$tmp/before" "$before"
	had_before=1
elif [ -f "$before" ]; then
	had_before=1
fi
mv -f "$tmp/pa" "$target"

echo "placed: $target"
echo "sha256: ${sum%% *}"
if [ -n "$had_before" ]; then
	echo "version before: $before"
	printf 'put it back: mv -f %q %q\n' "$before" "$target"
else
	echo "version before: none"
fi
