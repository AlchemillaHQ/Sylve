#!/bin/sh
# SPDX-License-Identifier: BSD-2-Clause
#
# Copyright (c) 2027 The FreeBSD Foundation.
#
# This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
# of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
# under sponsorship from the FreeBSD Foundation.

set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
CORPUS=internal/db/models/cluster/testdata/fsm-corpus
MANIFEST=internal/db/models/cluster/fsm_corpus_manifest_test.go
FORMAT=internal/services/cluster/raftdir/raftdir.go

cd "$ROOT"

base=${1:-${FSM_CORPUS_BASE:-}}
case "$base" in
"" | 0000000000000000000000000000000000000000)
	base=HEAD
	;;
esac

if ! git cat-file -e "$base^{commit}" 2>/dev/null; then
	git fetch --quiet --no-tags --depth=1 origin "$base"
fi

if git diff "$base" -- "$FORMAT" | grep -q '^[-+]const Format = '; then
	printf 'check-fsm-corpus: raftdir.Format changed since %s, so frozen segments may be retired\n' "$base"
	exit 0
fi

changed=$(git diff --no-renames --name-status --diff-filter=DMT "$base" -- "$CORPUS")
removed=$(git diff --no-renames -U0 "$base" -- "$MANIFEST" | grep '^-[^-]' || true)

if [ -z "$changed" ] && [ -z "$removed" ]; then
	exit 0
fi

printf 'check-fsm-corpus: frozen FSM corpus segments changed since %s\n' "$base" >&2
if [ -n "$changed" ]; then
	printf '%s\n' "$changed" >&2
fi
if [ -n "$removed" ]; then
	printf 'manifest lines removed or edited:\n%s\n' "$removed" >&2
fi
printf '%s\n' "check-fsm-corpus: a shipped segment must never change, so add a new one instead; only a raftdir.Format bump may retire segments" >&2
exit 1
