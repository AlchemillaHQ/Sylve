#!/bin/sh
# SPDX-License-Identifier: BSD-2-Clause
#
# Copyright (c) 2027 The FreeBSD Foundation.
#
# This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
# of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
# under sponsorship from the FreeBSD Foundation.

# Fails when the translation catalogs in web/src/locales don't match the
# interface text. Production builds never extract messages, so text missing
# from the catalogs renders empty. This runs the same extraction as
# `npx wuchale --clean` and puts the catalogs back exactly as it found them.

set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
LOCALES=src/locales

cd "$ROOT/web"

if [ ! -x node_modules/.bin/wuchale ]; then
	printf '%s\n' "check-locales: wuchale is not installed; run 'npm ci --prefix web' first" >&2
	exit 2
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

cp -Rp "$LOCALES" "$work/before"
rm -rf "$work/before/.wuchale"

restore() {
	(cd "$LOCALES" && find . -path ./.wuchale -prune -o -type f -print) |
		while IFS= read -r file; do
			[ -e "$work/before/$file" ] || rm -f "$LOCALES/$file"
		done
	cp -Rp "$work/before/." "$LOCALES/"
}

trap 'restore; exit 130' INT
trap 'restore; exit 143' TERM

# An empty key keeps wuchale's default AI translator (Gemini) off: the check
# only extracts and must never send interface text anywhere.
status=0
GEMINI_API_KEY= node_modules/.bin/wuchale --clean --log-level warn >"$work/log" 2>&1 || status=$?

if [ "$status" -ne 0 ]; then
	restore
	cat "$work/log" >&2
	printf '%s\n' "check-locales: extraction failed" >&2
	exit 1
fi

if diff -rq -x .wuchale "$work/before" "$LOCALES" >/dev/null; then
	printf '%s\n' "check-locales: catalogs are up to date"
	exit 0
fi

{
	printf '%s\n\n' "check-locales: extraction would change web/src/locales. Regenerate the catalogs and commit them:"
	printf '\t%s\n\n' 'cd web && npx wuchale && npx wuchale --clean'
	diff -ru -x .wuchale "$work/before" "$LOCALES" | head -n 200 || true
} >&2
restore
exit 1
