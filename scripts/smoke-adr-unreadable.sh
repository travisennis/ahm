#!/usr/bin/env bash
# Exercise every mutating ADR command against an unreadable record.
#
# The script builds the current checkout unless AHM_BIN names an executable,
# then runs commands in a temporary project with isolated AHM_HOME and HOME.
# It requires a non-root POSIX user because chmod 000 must block file reads.
#
# Usage:
#   scripts/smoke-adr-unreadable.sh
#   AHM_BIN=./bin/ahm scripts/smoke-adr-unreadable.sh
#   AHM_SMOKE_KEEP=1 scripts/smoke-adr-unreadable.sh
set -euo pipefail
export LC_ALL=C

script_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH='' cd -- "$script_dir/.." && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/ahm-adr-unreadable.XXXXXX")
work=$(CDPATH='' cd -- "$work" && pwd -P)
project=$work/project
store=$work/store
user_home=$work/user-home
ahm_bin=${AHM_BIN:-}
case_code=0

cleanup() {
	status=$?
	trap - EXIT
	if [[ ${AHM_SMOKE_KEEP:-0} == 1 ]]; then
		printf 'kept fixture: %s\n' "$work" >&2
	else
		chmod -R u+rwX "$work" 2>/dev/null || true
		rm -rf "$work"
	fi
	exit "$status"
}
trap cleanup EXIT

die() {
	printf 'smoke-adr-unreadable: %s\n' "$*" >&2
	exit 1
}

run() {
	if "$@" >"$work/stdout" 2>"$work/stderr"; then
		case_code=0
	else
		case_code=$?
	fi
}

show_case() {
	label=$1
	printf 'FAIL: %s\n' "$label" >&2
	printf 'exit: %s\nstdout:\n' "$case_code" >&2
	sed 's/^/  /' "$work/stdout" >&2
	printf 'stderr:\n' >&2
	sed 's/^/  /' "$work/stderr" >&2
	exit 1
}

run_ok() {
	label=$1
	shift
	run "$@"
	if [[ $case_code -ne 0 ]]; then
		show_case "$label"
	fi
	printf 'ok: %s\n' "$label"
}

assert_output() {
	label=$1
	for stream in stdout stderr; do
		if ! cmp -s "$work/expected-$stream" "$work/$stream"; then
			printf 'FAIL: %s %s mismatch\nexpected %s:\n' "$label" "$stream" "$stream" >&2
			sed 's/^/  /' "$work/expected-$stream" >&2
			show_case "$label"
		fi
	done
}

assert_fatal_case() {
	label=$1
	shift
	run "$@"
	if [[ $case_code -ne 1 ]]; then
		show_case "$label"
	fi
	printf '' >"$work/expected-stdout"
	printf '%s\n' "error: reading docs/adr/003-unreadable-decision.md: open $project/docs/adr/003-unreadable-decision.md: permission denied" >"$work/expected-stderr"
	assert_output "$label"
	printf 'ok: %s\n' "$label"
}

digest() {
	cksum "$1" | awk '{ print $1 ":" $2 }'
}

snapshot_adr_dir() {
	find "$1" -maxdepth 1 -exec ls -ld {} + | sort
}

if [[ $(id -u) -eq 0 ]]; then
	die 'run as a non-root user; root bypasses chmod 000'
fi
case $(uname -s) in
MINGW* | MSYS* | CYGWIN*)
	die 'file permissions do not make a record unreadable on Windows'
	;;
esac

if [[ -z $ahm_bin ]]; then
	command -v go >/dev/null 2>&1 || die 'missing required command: go'
	ahm_bin=$work/ahm
	(
		cd "$repo_root"
		go build -trimpath -o "$ahm_bin" ./cmd/ahm
	)
else
	if [[ $ahm_bin != */* ]]; then
		ahm_bin=$(command -v -- "$ahm_bin" || true)
		[[ -n $ahm_bin ]] || die "AHM_BIN is not on PATH or executable: ${AHM_BIN}"
	elif [[ $ahm_bin != /* ]]; then
		ahm_bin=$PWD/$ahm_bin
	fi
	[[ -x $ahm_bin ]] || die "AHM_BIN is not executable: $ahm_bin"
fi

mkdir -p "$project" "$store" "$user_home"
export AHM_HOME=$store
export HOME=$user_home

run_ok 'init isolated project' "$ahm_bin" --root "$project" init
[[ -f $store/registry.json ]] || die 'init did not write the isolated store registry'

mkdir -p "$project/docs/adr"
printf '%s\n' '---' 'status: accepted' 'date: 2026-06-01' '---' '# Old Decision' '' 'Body.' >"$project/docs/adr/001-old-decision.md"
printf '%s\n' '---' 'status: accepted' 'date: 2026-06-02' '---' '# New Decision' '' 'Body.' >"$project/docs/adr/002-new-decision.md"
printf '%s\n' '---' 'status: accepted' 'date: 2026-06-03' '---' '# Unreadable Decision' '' 'Body.' >"$project/docs/adr/003-unreadable-decision.md"
unreadable=$project/docs/adr/003-unreadable-decision.md
before_001=$(digest "$project/docs/adr/001-old-decision.md")
before_002=$(digest "$project/docs/adr/002-new-decision.md")
before_003=$(digest "$unreadable")
before_config=$(digest "$project/.ahm/config.json")
chmod 000 "$unreadable"
if [[ -r $unreadable ]]; then
	die "chmod 000 did not make the record unreadable: $unreadable"
fi
before_listing=$(snapshot_adr_dir "$project/docs/adr")

assert_fatal_case 'adr accept 003' "$ahm_bin" --root "$project" adr accept 003
assert_fatal_case 'adr reject 003' "$ahm_bin" --root "$project" adr reject 003
assert_fatal_case 'adr deprecate 003' "$ahm_bin" --root "$project" adr deprecate 003
assert_fatal_case 'adr propose 003' "$ahm_bin" --root "$project" adr propose 003
assert_fatal_case 'adr supersede 003 --by 002' "$ahm_bin" --root "$project" adr supersede 003 --by 002
assert_fatal_case 'adr supersede 001 --by 003' "$ahm_bin" --root "$project" adr supersede 001 --by 003

if [[ $(snapshot_adr_dir "$project/docs/adr") != "$before_listing" ]]; then
	die 'a fatal mutation changed docs/adr'
fi
if [[ $(digest "$project/.ahm/config.json") != "$before_config" ]]; then
	die 'a fatal mutation changed .ahm/config.json'
fi
if [[ $(digest "$project/docs/adr/001-old-decision.md") != "$before_001" ]] ||
	[[ $(digest "$project/docs/adr/002-new-decision.md") != "$before_002" ]]; then
	die 'a fatal mutation changed a readable ADR record'
fi
chmod 600 "$unreadable"
after_003=$(digest "$unreadable")
chmod 000 "$unreadable"
if [[ $after_003 != "$before_003" ]]; then
	die 'a fatal mutation changed the unreadable ADR record'
fi

run "$ahm_bin" --root "$project" adr create 'Smoke Decision'
label='adr create Smoke Decision'
if [[ $case_code -ne 0 ]]; then
	show_case "$label"
fi
printf '004\n' >"$work/expected-stdout"
printf '%s\n' "warning: reading docs/adr/003-unreadable-decision.md: open $project/docs/adr/003-unreadable-decision.md: permission denied" >"$work/expected-stderr"
assert_output "$label"
[[ -f $project/docs/adr/004-smoke-decision.md ]] || die 'adr create did not write ADR 004'
grep -q '^status: proposed$' "$project/docs/adr/004-smoke-decision.md" ||
	die 'adr create wrote an unexpected status'
index=$project/docs/adr/index.md
[[ -f $index ]] || die 'adr create did not regenerate docs/adr/index.md'
grep -Fq '[ADR-004](004-smoke-decision.md) | Smoke Decision | proposed |' "$index" ||
	die 'generated ADR index does not list ADR 004'
if grep -Fq '003-unreadable-decision.md' "$index"; then
	die 'generated ADR index lists the unreadable record'
fi
printf 'ok: %s\n' "$label"

printf 'ok: every mutating ADR command reported the unreadable record\n'
