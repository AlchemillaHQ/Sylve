#!/bin/sh
# SPDX-License-Identifier: BSD-2-Clause
#
# Copyright (c) 2026 The FreeBSD Foundation.
#
# This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
# of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
# under sponsorship from the FreeBSD Foundation.

set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
DEPTH=${DEPTH:-}
ALL=${ALL:-}

usage() {
	printf '%s\n' "usage: $0 [--depth N] [--all]" >&2
	exit 2
}

while [ $# -gt 0 ]; do
	case $1 in
	--depth)
		[ $# -ge 2 ] || usage
		DEPTH=$2
		shift 2
		;;
	--depth=*)
		DEPTH=${1#--depth=}
		shift
		;;
	--all)
		ALL=1
		shift
		;;
	*)
		usage
		;;
	esac
done

case $DEPTH in
*[!0-9]* | 0*)
	printf '%s\n' "quality-fix: depth must be a positive number, got '$DEPTH'" >&2
	exit 2
	;;
esac

cd "$ROOT"

if [ -n "$ALL" ]; then
	git ls-files -z --cached --others --exclude-standard -- '*.go' |
		xargs -0 sh -c 'for file do [ -f "$file" ] && printf "./%s\000" "$file"; done' sh |
		xargs -0 gofmt -w
	npm run lint:fix --prefix web
	exit 0
fi

commit_files() {
	git rev-parse --verify --quiet "HEAD~$1^{commit}" >/dev/null || {
		printf '%s\n' "quality-fix: there are not $1 commits before HEAD" >&2
		exit 2
	}
	git diff --name-only --diff-filter=ACMR "HEAD~$1" HEAD
}

select_files() {
	printf '%s\n' "$1" | sort -u | while IFS= read -r file; do
		case $file in
		*.go | web/*.svelte | web/*.ts | web/*.js | web/*.mjs | web/*.cjs | web/*.json | \
			web/*.css | web/*.html | web/*.md | web/*.yaml | web/*.yml)
			if [ -f "$file" ]; then
				printf '%s\n' "$file"
			fi
			;;
		esac
	done
}

uncommitted=$({
	git diff --name-only --diff-filter=ACMR HEAD
	git ls-files --others --exclude-standard
})
files=$(select_files "$uncommitted")
scope="uncommitted changes"
if [ -n "$DEPTH" ]; then
	committed=$(commit_files "$DEPTH")
	files=$(select_files "$(printf '%s\n%s\n' "$uncommitted" "$committed")")
	scope="the last $DEPTH commits and uncommitted changes"
elif [ -z "$files" ]; then
	committed=$(commit_files 1)
	files=$(select_files "$committed")
	scope="the last commit"
fi

go_files=$(printf '%s\n' "$files" | grep -E '\.go$' || true)
web_files=$(printf '%s\n' "$files" | sed -n 's#^web/##p')
lint_files=$(printf '%s\n' "$web_files" | grep -E '\.(svelte|ts|js|mjs|cjs)$' || true)

count() {
	printf '%s' "$1" | grep -c . || true
}
printf 'quality-fix: %s (%s Go, %s web files)\n' "$scope" "$(count "$go_files")" "$(count "$web_files")"

run_on() {
	dir=$1
	list=$2
	shift 2
	[ -n "$list" ] || return 0
	(cd "$dir" && printf '%s\n' "$list" | sed 's#^#./#' | tr '\n' '\0' | xargs -0 "$@")
}

run_on . "$go_files" gofmt -w
run_on web "$web_files" npx prettier --write --ignore-unknown
run_on web "$lint_files" npx eslint --fix --no-warn-ignored
