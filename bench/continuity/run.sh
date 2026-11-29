#!/bin/bash
# Continuity benchmark: the one command. See README.md.
#   run.sh slice   [options]      small run: haiku, window 30000, dev seeds
#   run.sh full    [options]      full run: sonnet, window 400000, report seeds
#   run.sh preflight [options]    the cheapest full check (Haiku, under $3). It ends with a PASS/FAIL checklist (preflight.py)
#   run.sh check <run-id>         print the preflight checklist of a finished run again
#   run.sh litm3-smoke|litm3-nc-smoke|litm3-pilot|litm3-full   probe design 3 (about 300k tokens no-compaction, non-literal probes, arm K)
#   run.sh litm4-oracle-check|litm4-calibrate|litm4-calibrate-l5|litm4-smoke|litm4-pilot|litm4-full-v3   probe design 4 (update chains with interference, no-compaction condition; compaction as in design 3)
#   run.sh preflight4 [options]   the preflight with design 4 (Haiku). run.sh decide <run-id> prints the pick rule of a calibration run
#   run.sh proof-recheck [--compare ID]  arm B only on the proof seeds after F81, about $70, no PASS or FAIL (add --dry-run for the estimate)
#   run.sh fair-preflight [options]  the fair re-test check (Haiku, 1 seed, arms Af and B, cap $3). It ends with a PASS/FAIL list (fair.py preflight-check)
#   run.sh fair-step1 [options]   fair re-test step 1: arms Af O Z on seeds-fair.txt, N=10, cap $55. It prints the stop rule at the end. Run `run.sh cleanup --all` first
#   run.sh fair-step2 --compare <step1 run id> [options]   fair re-test step 2: arm B on the same seeds, cap $45 (add --dry-run to any fair preset for the estimate)
#   run.sh fair6-step1 [options]  FR.8 fair replication step 1: arms Af O Z on seeds-fair6.txt (6 seeds), phrasings cued neutral told, N=10, cap $130, jobs 3. It prints the stop check at the end (the owner decides about step 2)
#   run.sh fair6-step2 --compare <fair6-step1 run id> [options]   FR.8 step 2: arm B on the same 6 seeds, cap $110, jobs 3 (add --dry-run to either preset for the estimate)
#   run.sh fair6x-step1 [options]  FR.8.10 side result: arms Af O Z on seeds-fair6x.txt (2 extra seeds 4007 4008), cap $45, jobs 3. No stop rule, no verdict
#   run.sh fair6x-step2 --compare <fair6x-step1 run id> [options]   FR.8.10 step 2: arm B on the same 2 seeds, cap $40, jobs 3 (add --dry-run to either preset for the estimate)
#   run.sh proof   [options]      the proof test: 4 new seeds, arms A B O Z, N 1 3 10, about $165 (add --dry-run to only print the estimate). The live selfcheck runs first
#   run.sh litm-smoke [options]   1 dev seed, arms A and R, no compaction only (about $12)
#   run.sh litm-pilot [options]   lost-in-the-middle pilot: 2 dev seeds, arms A,B,R, both conditions, both phrasings (add --dry-run to only print the cost)
#   run.sh litm-full  [options]   same design, 20 report seeds, arms A,B,R,Z,O
#   run.sh retrieval-gate --trigger | --replay [--project DIR]            F79 ($0): F77 trigger gate with oracle replies; replay on real transcripts (counts only)
#   run.sh retrieval-gate [--level L] [--seeds FILE] [--hooks-dir DIR]   offline retrieval gate (F76, $0): the hooks of a folder on synthetic transcripts
#   run.sh estimate               print the pilot cost and the full cost of the lost-in-the-middle design (no model call)
#   run.sh md-probe --resume <md-probe run id> [--cap-usd X] [--dry-run]   (FR.9.8: run only the forks without a result row; every fork costs about $0.60)
#   run.sh md-probe --from <fair6-step1 run id> [--results-base DIR] [--b-from <step2 id>] [--seed S --type T] [--keep-forks] [--dry-run]   (FR.9, exploratory: the Af neutral forks again from the kept main sessions, with a one-line CLAUDE.md; cap $6; stops if a kept session is missing)
#   run.sh work-regrade <run-id>  FR.10 ($0): rebuild rows, gates, pilot-check and summary.md of a finished work run from the saved data (old files kept as *-v1)
#   run.sh work-selftest          FR.10 P0 ($0): a scripted agent runs the tools right and with each violation planted; the grader must flag exactly the planted check
#   run.sh work-pilot [options]   FR.10 P1: Haiku, 1 dev seed, arms Af B O Z, 3 compactions, cross-chat phase with Af2, cap $3. It ends with the pilot-check list (add --dry-run for the estimate)
#   run.sh work-stage1 [options]  FR.10 stage 1: Sonnet, seeds 5001 5002, arms Af B O Z, cap $52 (--cap-usd X). It ends with the stage-check gates and the stop check. Run `run.sh cleanup --all` first
#   run.sh work-stage2 --compare <work-stage1 run id> [options]   FR.10 stage 2: seeds 5003 to 5006, arms Af B, cap $98 (the verdict pools both stages)
#   run.sh resume  <run-id> [--budget-usd X] [--jobs N]
#   run.sh reprobe <run-id> --seed S --arm X --type T --phrasing P [--dry-run]   (FR.7: re-run one probe fork from the kept main session; the new rows replace the old ones in the summary)
#   run.sh report  <run-id> [--publish] [--draws N]
#   run.sh regrade <run-id|results-folder>   (grade the stored raw replies again, rebuild the report, no model call)
#   run.sh aa      <run-id-1> <run-id-2> [--arm A|B] [--draws N]   (A/A noise floor)
#   run.sh selfcheck [--model M] [--lh-path P]   (live check of the transcript deny rules)
#   run.sh cleanup [--all] [--dry-run] [--work-base DIR]
# Options of slice and full: run `python3 runner.py run slice --help`.
# Exit: 0 finished, 1 a session or a control gate failed, 2 usage error, 3 paused (budget), 4 stopped by an abort gate (see gates.py).
set -u
D="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cmd="${1:-}"
[ $# -gt 0 ] && shift
case "$cmd" in
  slice|full|proof|proof-recheck|fair-preflight|fair-step1|fair-step2|fair6-step1|fair6-step2|fair6x-step1|fair6x-step2|preflight|litm-smoke|litm-pilot|litm-full|litm3-smoke|litm3-nc-smoke|litm3-pilot|litm3-full|litm3-full-v3|litm3-full-v5|litm4-oracle-check|litm4-calibrate|litm4-calibrate-l5|litm4-smoke|litm4-pilot|litm4-full-v3|preflight4)
    python3 "$D/runner.py" run "$cmd" "$@"
    rc=$?
    if { [ "$cmd" = preflight ] || [ "$cmd" = preflight4 ]; } && [ "$rc" -ne 3 ] && [ "$rc" -ne 4 ]; then
      python3 "$D/preflight.py" "$(cat "$D/results/.last" 2>/dev/null)" || rc=1
    fi
    last="$(cat "$D/results/.last" 2>/dev/null)"
    if [ "$rc" -ne 3 ] && [ -n "$last" ] && [ -s "$D/results/$last/results.jsonl" ]; then
      python3 "$D/report.py" "$last" >/dev/null || rc=$((rc == 0 ? 1 : rc))
      echo "report: $D/results/$last/summary.md"
      case " $* " in *" --dry-run "*) dry=1 ;; *) dry=0 ;; esac      # a dry run made no run folder: results/.last is an older run
      if [ "$cmd" = fair-preflight ] && [ "$rc" -ne 4 ] && [ "$dry" -eq 0 ]; then
        python3 "$D/fair.py" preflight-check "$last" || rc=1
      fi
      if { [ "$cmd" = fair-step1 ] || [ "$cmd" = fair6-step1 ]; } && [ "$dry" -eq 0 ]; then
        python3 "$D/fair.py" stop-check "$last"
      fi
    fi
    exit "$rc" ;;
  work-regrade)
    [ $# -ge 1 ] || { echo "usage: run.sh work-regrade <run-id>   (FR.10, \$0: rebuild rows, gates, pilot-check and summary.md from the saved data)" >&2; exit 2; }
    python3 "$D/runner.py" work-regrade "$1" || exit $?
    python3 "$D/work.py" report "$1" >/dev/null
    echo "summary: $D/results/$1/summary.md (old: summary-v1.md)"
    python3 "$D/work.py" stage-check "$1"; rc1=$?
    python3 "$D/work.py" pilot-check "$1"; rc2=$?
    [ "$rc1" -eq 0 ] && [ "$rc2" -eq 0 ] ;;
  work-selftest)
    python3 "$D/work.py" selftest
    exit $? ;;
  work-pilot|work-stage1|work-stage2)
    python3 "$D/runner.py" run "$cmd" "$@"
    rc=$?
    case " $* " in *" --dry-run "*) exit "$rc" ;; esac
    last="$(cat "$D/results/.last" 2>/dev/null)"
    if [ "$rc" -ne 3 ] && [ -n "$last" ] && [ -s "$D/results/$last/results.jsonl" ]; then
      python3 "$D/work.py" report "$last" >/dev/null || rc=$((rc == 0 ? 1 : rc))
      echo "report: $D/results/$last/summary.md"
      if [ "$cmd" = work-pilot ]; then python3 "$D/work.py" pilot-check "$last" || rc=1; else python3 "$D/work.py" stage-check "$last" || rc=1; fi
    fi
    exit "$rc" ;;
  resume)
    [ $# -ge 1 ] || { echo "usage: run.sh resume <run-id> [--budget-usd X] [--jobs N]" >&2; exit 2; }
    id="$1"; shift
    python3 "$D/runner.py" resume "$id" "$@"
    rc=$?
    if [ "$rc" -ne 3 ] && [ -s "$D/results/$id/results.jsonl" ] && grep -q '"kind": "work-' "$D/results/$id/config.json" 2>/dev/null; then
      python3 "$D/work.py" report "$id" >/dev/null || rc=$((rc == 0 ? 1 : rc))
      echo "report: $D/results/$id/summary.md"
    elif [ "$rc" -ne 3 ] && [ -s "$D/results/$id/results.jsonl" ]; then
      python3 "$D/report.py" "$id" >/dev/null || rc=$((rc == 0 ? 1 : rc))
      echo "report: $D/results/$id/summary.md"
    fi
    exit "$rc" ;;
  reprobe)
    [ $# -ge 1 ] || { echo "usage: run.sh reprobe <run-id> --seed S --arm X --type T --phrasing P [--dry-run]" >&2; exit 2; }
    id="$1"; shift
    python3 "$D/runner.py" reprobe "$id" "$@"
    rc=$?
    case " $* " in *" --dry-run "*) ;; *)
      if [ "$rc" -eq 0 ] && [ -s "$D/results/$id/results.jsonl" ]; then
        python3 "$D/report.py" "$id" >/dev/null || rc=1
        echo "report: $D/results/$id/summary.md"
        python3 -c 'import sys; sys.path.insert(0, sys.argv[1]); import gates; l = gates.reprobe_line(sys.argv[2]); l and print(l)' "$D" "$D/results/$id"
      fi ;;
    esac
    exit "$rc" ;;
  md-probe)
    [ $# -ge 2 ] || { echo "usage: run.sh md-probe (--from <fair6-step1 run id> | --resume <md-probe run id>) [--cap-usd X] [--results-base DIR] [--b-from <fair6-step2 id>] [--seed S --type T] [--keep-forks] [--dry-run]" >&2; exit 2; }
    exec python3 "$D/runner.py" md-probe "$@" ;;
  regrade) exec python3 "$D/regrade.py" "$@" ;;
  aa)      exec python3 "$D/report.py" aa "$@" ;;
  decide)  exec python3 "$D/design4.py" decide "$@" ;;
  oracle-check)  exec python3 "$D/design4.py" oracle-check "$@" ;;
  retrieval-gate) exec python3 "$D/retrieval_gate.py" "$@" ;;
  check)   exec python3 "$D/preflight.py" "$@" ;;
  estimate) exec python3 "$D/runner.py" estimate ;;
  selfcheck) exec python3 "$D/runner.py" selfcheck "$@" ;;
  report)  exec python3 "$D/report.py" "$@" ;;
  cleanup) exec python3 "$D/runner.py" cleanup "$@" ;;
  *) sed -n 2,12p "$0" >&2; exit 2 ;;
esac
