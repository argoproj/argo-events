#!/usr/bin/env bash
# Print one side of a broad backport split.
#
# include: subject type is fix, or the scope is deps
# exclude: every other commit on head that is not already patch-equivalent on base
#
# A commit that touches pkg/apis/events/v1alpha1/*_types.go is always excluded.
# That includes comment-only edits. It is a guard against picking an API change.
#
# Subjects that do not follow those two shapes stay excluded for review.
#
# Usage: hack/release/filter-backport-commits.sh include|exclude [base [head]]
# Default base is the highest origin/release-<major>.<minor> branch.
# Default head is origin/master.
# Output is oldest first: "<full-sha> <subject>"

set -eu -o pipefail

if [[ $# -lt 1 || $# -gt 3 ]]; then
  echo "Usage: $0 include|exclude [base [head]]" >&2
  exit 1
fi

case "$1" in
  include|--include) side=include ;;
  exclude|--exclude) side=exclude ;;
  *)
    echo "Usage: $0 include|exclude [base [head]]" >&2
    exit 1
    ;;
esac

head="${3:-origin/master}"
if [[ -n "${2:-}" ]]; then
  base="$2"
else
  # "1 9 origin/release-1.9" sorts numerically, so 1.10 comes after 1.9.
  base="$(
    git for-each-ref --format='%(refname:short)' 'refs/remotes/origin/release-*' |
      sed -n 's|^origin/release-\([0-9][0-9]*\)\.\([0-9][0-9]*\)$|\1 \2 &|p' |
      sort -k1,1n -k2,2n |
      awk 'END { print $3 }'
  )"
  if [[ -z "$base" ]]; then
    echo "No origin/release-<major>.<minor> branch found" >&2
    exit 1
  fi
  echo "Using ${base}" >&2
fi

is_included() {
  local subject="$1"
  [[ "$subject" == fix:* || "$subject" == fix\(* || "$subject" == *"(deps)"* ]]
}

touches_api_types() {
  # Read the whole list. With grep -q, an early match can close the pipe, and
  # pipefail would then report failure for a commit that does touch the types.
  git diff-tree --no-commit-id --name-only -r "$1" |
    grep '^pkg/apis/events/v1alpha1/[^/]*_types\.go$' >/dev/null
}

git log --cherry-pick --right-only --reverse --no-merges \
  --format='%H%x09%s' "${base}...${head}" |
  while IFS=$'\t' read -r sha subject; do
    if is_included "$subject" && ! touches_api_types "$sha"; then
      commit_side=include
    else
      commit_side=exclude
    fi
    if [[ "$commit_side" == "$side" ]]; then
      printf '%s %s\n' "$sha" "$subject"
    fi
  done
