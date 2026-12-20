#!/usr/bin/env bash
# Two local clones share a bare remote. One advances main; the other must
# skip. A third clone at the tip must push the tag.
set -euo pipefail

root="$(cd "$(dirname "$0")" && pwd)"
script="${root}/push_release.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "${tmp}"' EXIT

git_identity() {
  git -C "$1" config user.email "push-release@example.com"
  git -C "$1" config user.name "push-release"
  # Ignore workstation commit hooks; CI runners have none.
  git -C "$1" config core.hooksPath /dev/null
}

init_remote() {
  local remote="$1"
  local seed="$2"
  git init --bare -b main "${remote}" >/dev/null
  git clone "${remote}" "${seed}" >/dev/null
  git_identity "${seed}"
  printf '# Changelog\n\n## [Unreleased]\n' > "${seed}/CHANGELOG.md"
  git -C "${seed}" add CHANGELOG.md
  git -C "${seed}" commit -m "init" >/dev/null
  git -C "${seed}" push -u origin main >/dev/null
}

assert_eq() {
  local got="$1"
  local want="$2"
  local label="$3"
  if [[ "${got}" != "${want}" ]]; then
    echo "${label}: got '${got}', want '${want}'" >&2
    exit 1
  fi
}

# --- stale cut: main moved, this clone must not fail and must not tag ---
stale_remote="${tmp}/stale.git"
stale_old="${tmp}/stale-old"
stale_new="${tmp}/stale-new"
init_remote "${stale_remote}" "${stale_old}"
git clone "${stale_remote}" "${stale_new}" >/dev/null
git_identity "${stale_new}"
printf '\n- newer\n' >> "${stale_new}/CHANGELOG.md"
git -C "${stale_new}" add CHANGELOG.md
git -C "${stale_new}" commit -m "newer" >/dev/null
git -C "${stale_new}" push origin HEAD:main >/dev/null

printf '\n- stale\n' >> "${stale_old}/CHANGELOG.md"
stale_out="${tmp}/stale.out"
(
  cd "${stale_old}"
  GITHUB_OUTPUT="${stale_out}" \
    RELEASE_TAG="v1.2.3" \
    RELEASE_VERSION="1.2.3" \
    VERSION_FILES="" \
    bash "${script}"
)
assert_eq "$(cat "${stale_out}")" "released=false" "stale output"
if git -C "${stale_old}" ls-remote --tags origin | grep -q 'v1.2.3'; then
  echo "stale cut pushed a tag" >&2
  exit 1
fi

# --- tip cut: tag lands ---
tip_remote="${tmp}/tip.git"
tip="${tmp}/tip"
init_remote "${tip_remote}" "${tip}"
printf '\n- ship\n' >> "${tip}/CHANGELOG.md"
tip_out="${tmp}/tip.out"
(
  cd "${tip}"
  GITHUB_OUTPUT="${tip_out}" \
    RELEASE_TAG="v1.2.4" \
    RELEASE_VERSION="1.2.4" \
    VERSION_FILES="" \
    bash "${script}"
)
assert_eq "$(cat "${tip_out}")" "released=true" "tip output"
git -C "${tip}" ls-remote --tags origin | grep -q 'v1.2.4$'
git -C "${tip}" fetch origin main >/dev/null
git -C "${tip}" merge-base --is-ancestor HEAD origin/main
assert_eq "$(git -C "${tip}" log -1 --format=%s)" "chore(release): prepare release v1.2.4 [skip ci]" "release commit skips CI"

echo "push-release ok"
