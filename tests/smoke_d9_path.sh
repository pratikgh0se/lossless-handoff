#!/usr/bin/env bash
# Gate of zenkai work smoke-flake, step 1 (frozen). It proves facts about 2 check lines of
# tests/smoke.sh. Each check line is found by its fail text:
#   check 272:   || fail "invalid SUPERSEDE line was applied"                 (reads $LF)
#   check F90.1: || fail "F90.1: a malformed line is injected in part $n"     (reads $o, $T, $n)
#   A. Check 272 passes on a ledger where only the # header line holds D9, and fails when
#      another ledger line holds D9: a `- D9 [...]` entry, the raw line `SUPERSEDE D9 BY D3`,
#      or an entry that is `SUPERSEDED by D9`.
#      Check F90.1 passes when D9, D10 or D11 is only in the temp folder path $T, also when
#      $T holds a glob character, and fails when the injected text $o holds a malformed D9,
#      D10 or D11 line, also when $T holds D9.
#   B. All other lines of tests/smoke.sh are unchanged, byte for byte, and the 2 check lines
#      are at their place.
#   C. `bash tests/smoke.sh` passes when `mktemp -d` returns a path that holds D9.
# It writes only in its own temporary folder. tests/smoke.sh sets its own temporary HOME.
set -uo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SMOKE="$ROOT/tests/smoke.sh"
MARK1='invalid SUPERSEDE line was applied'
MARK2='F90.1: a malformed line is injected in part'
# sha256 of tests/smoke.sh with each line that holds $MARK1 or $MARK2 replaced by a fixed line
REST_SHA="baeb75caa831da3f0f04b7aaf78fcb0d5e43f800e499f06f7273120f1913832c"
REAL_MKTEMP="$(command -v mktemp)" || { echo "FAIL: no mktemp on PATH" >&2; exit 1; }
W="$("$REAL_MKTEMP" -d)" || exit 1
trap 'python3 -c "import shutil,sys; shutil.rmtree(sys.argv[1], ignore_errors=True)" "$W"' EXIT
bad=0
rc=0
no() { echo "FAIL: $*" >&2; bad=1; }
ok() { echo "ok: $*"; }

# make_check <mark> <file>: write a script that runs the one line of tests/smoke.sh that holds
# <mark>, with the shell options of tests/smoke.sh. The script exits 0 if the check passed,
# 7 if the check called fail, and with another code if the line broke.
make_check() {
  local c
  c="$(grep -c -F -- "$1" "$SMOKE")"
  [ "$c" = "1" ] || { no "A: tests/smoke.sh must hold exactly 1 line with '$1' (found $c)"; return 1; }
  {
    printf '%s\n' 'set -euo pipefail' 'fail() { exit 7; }'
    grep -F -- "$1" "$SMOKE"
    printf '%s\n' 'exit 0'
  } > "$2"
}
# expect <pass|fail> <id> <text>: read $rc, the exit code of a check script
expect() {
  local want=7 word="fails"
  if [ "$1" = "pass" ]; then want=0; word="passes"; fi
  if [ "$rc" -eq "$want" ]; then ok "$2: the check $word: $3"
  elif [ "$rc" -eq 0 ]; then no "$2: the check passes, but it must fail: $3"
  elif [ "$rc" -eq 7 ]; then no "$2: the check fails, but it must pass: $3"
  else no "$2: the check line broke (exit $rc, not 0 and not a call of fail): $3"; fi
}

# --- A. the 2 check lines, run on fixtures ------------------------------------------------
if make_check "$MARK1" "$W/check1.sh"; then
  run1() { LF="$1" bash "$W/check1.sh" >/dev/null 2>&1; rc=$?; }

  printf '%s\n' \
    '# Project decisions: /tmp/tmp.aBD9xYz123/proj' \
    '- D1 [2026-10-20] Use tabs' \
    '- D2 [2026-10-20] SUPERSEDED by D3: Push to main directly' \
    '- D3 [2026-10-21] Push to main only after CI passes' > "$W/header.md"
  printf '%s\n' \
    '# Project decisions: /tmp/tmp.aBcdefYz123/proj' \
    '- D1 [2026-10-20] Use tabs' \
    '- D2 [2026-10-20] SUPERSEDED by D3: Push to main directly' \
    '- D3 [2026-10-21] Push to main only after CI passes' \
    '- D9 [2026-10-21] SUPERSEDED by D3: an entry that the invalid line made' > "$W/entry_end.md"
  printf '%s\n' \
    '# Project decisions: /tmp/tmp.aBD9xYz123/proj' \
    '- D1 [2026-10-20] Use tabs' \
    '- D9 [2026-10-21] Use spaces' \
    '- D3 [2026-10-21] Push to main only after CI passes' > "$W/entry_mid.md"
  # the next 2 ledgers have a header path with no D9: only the body can fail the check
  printf '%s\n' \
    '# Project decisions: /tmp/tmp.aBcdefYz123/proj' \
    '- D1 [2026-10-20] Use tabs' \
    '- D2 [2026-10-20] SUPERSEDED by D3: Push to main directly' \
    '- D3 [2026-10-21] Push to main only after CI passes' \
    'SUPERSEDE D9 BY D3: unknown old id is ignored' > "$W/raw_line.md"
  printf '%s\n' \
    '# Project decisions: /tmp/tmp.aBcdefYz123/proj' \
    '- D1 [2026-10-20] Use tabs' \
    '- D2 [2026-10-20] SUPERSEDED by D9: Push to main directly' \
    '- D3 [2026-10-21] Push to main only after CI passes' > "$W/by_d9.md"

  run1 "$W/header.md";    expect pass A1 "check 272, only the ledger header path holds D9"
  run1 "$W/entry_end.md"; expect fail A2 "check 272, the last ledger line is a D9 entry"
  run1 "$W/entry_mid.md"; expect fail A3 "check 272, a D9 entry is between other entries"
  run1 "$W/raw_line.md";  expect fail A4 "check 272, the raw line SUPERSEDE D9 BY D3 is in the ledger"
  run1 "$W/by_d9.md";     expect fail A5 "check 272, an entry is SUPERSEDED by D9"
fi

if make_check "$MARK2" "$W/check2.sh"; then
  # run2 <T> <o>: the check line reads $o (the injected text), $T (the temp folder) and $n
  run2() { T="$1" o="$2" n=2 bash "$W/check2.sh" >/dev/null 2>&1; rc=$?; }
  # inj <T> <entry lines>: the JSON line that the hook prints, as tests/smoke.sh reads it into $o
  inj() {
    printf '%s%s%s%s%s' \
      '{"hookSpecificOutput": {"hookEventName": "SessionStart", "additionalContext": "Project decisions for this repo (part 1 of the ledger; full ledger: ' \
      "$1" \
      '/home/.local/state/claude-handoffs/projects/p90-0a1b2c3d/decisions.md). Standing unless the user says otherwise:\n- D1 [2026-11-20] [rule] Rule alpha stays | why: a\n- D3 [2026-11-20] [decision] Gamma has no why part\n- D2 [2026-11-20] Untagged beta text | why: b' \
      "$2" \
      '"}}'
  }
  T_D9='/tmp/w/tmp.aBD9xYz.q1W2e3'
  T_D10='/tmp/tmp.xD10yD11z99'
  T_CLEAN='/tmp/tmp.aBcdefYz123'
  # a glob character in the path: bash must read $T as plain text, or the path stays in the text
  T_GLOB='/tmp/w[1]/tmp.aBD9xYz.q1W2e3'
  BAD9='\n- D9 [2026-11-14] RETIRED [2026-11-25] (ended): [rule] x | why: y'
  BAD10='\n- D10 [2026-11-14] DONE: x'
  BAD11='\nD11 no dash'

  run2 "$T_D9" "$(inj "$T_D9" '')";             expect pass A6 "check F90.1, D9 is only in the temp path"
  run2 "$T_D10" "$(inj "$T_D10" '')";           expect pass A7 "check F90.1, D10 and D11 are only in the temp path"
  run2 "$T_D9" "$(inj "/private$T_D9" '')";     expect pass A8 "check F90.1, D9 is only in the temp path, after a /private prefix"
  run2 "$T_D9" "";                              expect pass A9 "check F90.1, the injected text is empty"
  run2 "$T_GLOB" "$(inj "$T_GLOB" '')";         expect pass A10 "check F90.1, D9 is only in the temp path and the path holds the glob characters [1]"
  run2 "$T_CLEAN" "$(inj "$T_CLEAN" "$BAD9")";  expect fail A11 "check F90.1, a malformed D9 line is injected"
  run2 "$T_CLEAN" "$(inj "$T_CLEAN" "$BAD10")"; expect fail A12 "check F90.1, a malformed D10 line is injected"
  run2 "$T_CLEAN" "$(inj "$T_CLEAN" "$BAD11")"; expect fail A13 "check F90.1, a malformed D11 line is injected"
  run2 "$T_D9" "$(inj "$T_D9" "$BAD9")";        expect fail A14 "check F90.1, a malformed D9 line is injected and the temp path holds D9"
  run2 "$T_D9" "$(inj "$T_D9" "$BAD10")";       expect fail A15 "check F90.1, a malformed D10 line is injected and the temp path holds D9"
  run2 "$T_D9" "$(inj "$T_D9" "$BAD11")";       expect fail A16 "check F90.1, a malformed D11 line is injected and the temp path holds D9"
  run2 "$T_D10" "$(printf '%s\n' "full ledger: $T_D10/home/decisions.md" '- D1 [2026-11-20] [rule] Rule alpha stays | why: a' 'D11 no dash')"
  expect fail A17 "check F90.1, a malformed D11 line is the last of 3 lines and the temp path holds D10 and D11"
fi

# --- B. all other lines of tests/smoke.sh are unchanged, the 2 check lines are at their place
got="$(python3 - "$SMOKE" "$MARK1" "$MARK2" <<'PY'
import hashlib, sys
m1, m2 = sys.argv[2].encode(), sys.argv[3].encode()
out = []
for line in open(sys.argv[1], "rb").read().splitlines(True):
    if m1 in line:
        line = b"@@ check 272 @@\n"
    elif m2 in line:
        line = b"@@ check F90.1 @@\n"
    out.append(line)
print(hashlib.sha256(b"".join(out)).hexdigest())
PY
)"
if [ "$got" = "$REST_SHA" ]; then ok "B: all other lines of tests/smoke.sh are unchanged and the 2 check lines are at their place"
else no "B: a line of tests/smoke.sh other than the 2 check lines changed, or a check line moved (sha256 $got)"; fi

# --- C. the full smoke test with a temp path that holds D9 --------------------------------
# Shim: `mktemp -d` gives a folder whose path holds D9. Every other call goes to the real mktemp.
# The path tmp.aBD9xYz.XXXXXX fails both check lines as they were before this work.
mkdir -p "$W/bin" "$W/tmp"
# shellcheck disable=SC2016  # the shim text must keep its $ signs
printf '%s\n' \
  '#!/bin/sh' \
  'if [ "$#" -eq 1 ] && [ "$1" = "-d" ]; then' \
  '  d="$("$SHIM_REAL_MKTEMP" -d "$SHIM_BASE/tmp/tmp.aBD9xYz.XXXXXX")" || exit 1' \
  '  echo "$d" >> "$SHIM_BASE/shim.calls"' \
  '  echo "$d"' \
  '  exit 0' \
  'fi' \
  'exec "$SHIM_REAL_MKTEMP" "$@"' > "$W/bin/mktemp"
chmod +x "$W/bin/mktemp"
SHIM_REAL_MKTEMP="$REAL_MKTEMP" SHIM_BASE="$W" PATH="$W/bin:$PATH" bash "$SMOKE" >"$W/smoke.out" 2>&1
rc=$?
if [ "$rc" -ne 0 ]; then
  no "C: bash tests/smoke.sh exits $rc when the temp folder path holds D9; its last lines:"
  tail -n 5 "$W/smoke.out" | cut -c1-300 >&2
elif ! grep -q "D9" "$W/shim.calls" 2>/dev/null; then
  no "C: tests/smoke.sh did not get its temp folder from 'mktemp -d', so the run did not test a D9 path"
else
  ok "C: bash tests/smoke.sh passes when the temp folder path holds D9 ($(grep -c '^ok: ' "$W/smoke.out") ok lines)"
fi

[ "$bad" -eq 0 ] || { echo "smoke_d9_path: FAIL" >&2; exit 1; }
echo "smoke_d9_path: PASS"
