#!/usr/bin/env bash
# Cherry-pick a reviewed list of commits onto a branch from the latest release branch.
# The list is one "<sha> <subject>" per line, oldest first. That is the output of
# hack/release/filter-backport-commits.sh include, after review.
#
# Each commit is picked with -x, so the new commit records the original SHA.
# The script picks until the list is done or a conflict stops it.
#
# On a conflict it exits 2 and leaves the cherry-pick in progress. Resolve the
# conflicted files and stage only those files by path (git add <path>...). Do not
# stage with git add -A or git add ., which also stage unrelated changes. Then
# run this script again. It continues the current pick, adds Co-authored-by for
# the current git user, and then moves on. Clean picks do not get that trailer.
#
# If the resolution leaves nothing to commit (the branch already has the change
# or something newer), the script skips that pick and records it in
# <git-dir>/backport-skipped-<branch>. Skipped commits are not picked again.
#
# Exit 0 when every included commit is present on the branch.
# Exit 2 when paused for conflict resolution.
# Exit 1 on any other failure.
#
# Usage: hack/release/cherry-pick-backport.sh [include-file [base]]
# Default include file: hack/release/include.txt (not tracked by git)
# Default base: highest origin/release-<major>.<minor>
# Branch: cherry-pick/<next patch>, for example cherry-pick/v1.9.12.
# Override with BRANCH=

set -eu -o pipefail

if [[ $# -gt 2 ]]; then
  echo "Usage: $0 [include-file [base]]" >&2
  exit 1
fi
include_file="${1:-$(dirname "$0")/include.txt}"

if [[ ! -f "$include_file" ]]; then
  echo "Include file not found: ${include_file}" >&2
  exit 1
fi

if [[ -n "${2:-}" ]]; then
  base="$2"
else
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
fi

next_version="$(
  git tag --merged "$base" --list 'v[0-9]*' |
    sed -n 's/^v\([0-9][0-9]*\)\.\([0-9][0-9]*\)\.\([0-9][0-9]*\)$/\1 \2 \3/p' |
    sort -k1,1n -k2,2n -k3,3n |
    awk 'END { if (NR) print "v"$1"."$2"."($3 + 1) }'
)"
if [[ -z "$next_version" ]]; then
  echo "No stable vX.Y.Z tag merged into ${base}" >&2
  exit 1
fi
branch="${BRANCH:-cherry-pick/${next_version}}"
skipped_file="$(git rev-parse --absolute-git-dir)/backport-skipped-${branch//\//-}"

pause_for_conflicts() {
  local sha="$1"
  local subject="$2"
  local conflicts="$3"
  echo "Paused on ${sha} ${subject}" >&2
  echo "Conflicted files:" >&2
  printf '%s\n' "$conflicts" >&2
  echo "Resolve each conflicted file, then stage only the files you resolved:" >&2
  echo "  git add <path>..." >&2
  echo "Do not use git add -A or git add ., which stage unrelated changes." >&2
  echo "Then run this script again." >&2
  exit 2
}

conflicted_files() {
  git diff --name-only --diff-filter=U
}

tracked_changes() {
  git status --porcelain | grep -v '^??' || true
}

add_conflict_coauthor() {
  local ident name email trailer msgfile
  ident="$(git var GIT_AUTHOR_IDENT)"
  if [[ ! "$ident" =~ ^(.+)[[:space:]]\<([^[:space:]>]+)\>[[:space:]][0-9]+ ]]; then
    echo "Cannot determine the current git author for Co-authored-by." >&2
    exit 1
  fi
  name="${BASH_REMATCH[1]}"
  email="${BASH_REMATCH[2]}"
  trailer="Co-authored-by: ${name} <${email}>"
  msgfile="$(git rev-parse --git-path MERGE_MSG)"
  if [[ ! -f "$msgfile" ]]; then
    echo "Cherry-pick message not found." >&2
    exit 1
  fi
  if grep -qxF "$trailer" "$msgfile"; then
    return 0
  fi
  printf '\n%s\n' "$trailer" >>"$msgfile"
  echo "Conflict resolution will add ${trailer}" >&2
}

continue_current_pick() {
  local sha subject conflicts
  if ! git rev-parse --verify -q CHERRY_PICK_HEAD >/dev/null; then
    return 0
  fi
  sha="$(git rev-parse CHERRY_PICK_HEAD)"
  subject="$(git log -1 --format=%s "$sha")"
  conflicts="$(conflicted_files)"
  if [[ -n "$conflicts" ]]; then
    pause_for_conflicts "$sha" "$subject" "$conflicts"
  fi
  if git diff --cached --quiet; then
    echo "Resolution left no changes, skipping ${sha} ${subject}" >&2
    git cherry-pick --skip
    printf '%s %s\n' "$sha" "$subject" >>"$skipped_file"
    return 0
  fi
  add_conflict_coauthor
  GIT_EDITOR=true git cherry-pick --continue
}

ensure_branch() {
  local current
  current="$(git branch --show-current)"
  if [[ "$current" == "$branch" ]]; then
    return 0
  fi
  if [[ -n "$(tracked_changes)" ]]; then
    echo "Tracked changes are present. Finish them before switching to ${branch}." >&2
    exit 1
  fi
  if git show-ref --verify --quiet "refs/heads/${branch}"; then
    git switch "$branch"
  else
    git switch --no-track --create "$branch" "$base"
    echo "Created ${branch} from ${base} for ${next_version}" >&2
  fi
}

applied_file="$(mktemp)"
trap 'rm -f "$applied_file"' EXIT

ensure_branch
continue_current_pick

git log --format=%B "${base}..HEAD" |
  sed -n 's/^(cherry picked from commit \([0-9a-f][0-9a-f]*\)).*/\1/p' >"$applied_file"
if [[ -f "$skipped_file" ]]; then
  cut -d' ' -f1 "$skipped_file" >>"$applied_file"
fi

total="$(grep -c . "$include_file" || true)"
n=0
# "|| [[ -n $sha ]]" keeps a final line that has no trailing newline.
while read -r sha subject || [[ -n "$sha" ]]; do
  [[ -z "$sha" || "$sha" == \#* ]] && continue
  n=$((n + 1))
  if ! full="$(git rev-parse --verify "${sha}^{commit}" 2>/dev/null)"; then
    echo "Not a commit: ${sha} ${subject}" >&2
    exit 1
  fi
  if grep -qxF "$full" "$applied_file"; then
    echo "[${n}/${total}] already picked ${full} ${subject}"
    continue
  fi

  before="$(git rev-parse HEAD)"
  set +e
  GIT_EDITOR=true git cherry-pick -x -s --empty=drop "$full"
  status=$?
  set -e
  if [[ "$status" -ne 0 ]]; then
    conflicts="$(conflicted_files)"
    if [[ -n "$conflicts" ]]; then
      pause_for_conflicts "$full" "$subject" "$conflicts"
    fi
    echo "Cherry-pick failed for ${full} ${subject}" >&2
    exit 1
  fi

  if [[ "$(git rev-parse HEAD)" == "$before" ]]; then
    echo "[${n}/${total}] skipped empty ${full} ${subject}"
  else
    echo "[${n}/${total}] picked ${full} ${subject}"
  fi
  printf '%s\n' "$full" >>"$applied_file"
done <"$include_file"

echo "Cherry-pick branch ${branch} has every commit from ${include_file}."
