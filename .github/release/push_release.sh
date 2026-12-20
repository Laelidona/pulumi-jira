#!/usr/bin/env bash
# Commit the prepared changelog, tag it, and push to origin/main.
# A rejected push whose parent is already on origin/main means a newer
# commit landed during CI. Leave that release to the newer pipeline.
set -euo pipefail

: "${RELEASE_TAG:?}"
: "${RELEASE_VERSION:?}"
: "${GITHUB_OUTPUT:?}"

if [[ -n "${VERSION_FILES:-}" ]]; then
  # shellcheck disable=SC2086
  git add -- CHANGELOG.md ${VERSION_FILES}
else
  git add -- CHANGELOG.md
fi

# [skip ci]: pushes made with the release bot App token trigger workflows;
# the release commit (and its tag) must not start another pipeline.
git commit -m "chore(release): prepare release ${RELEASE_TAG} [skip ci]"
git tag -a "${RELEASE_TAG}" -m "Release version ${RELEASE_VERSION}"

if git push origin HEAD:main; then
  git push origin "${RELEASE_TAG}"
  echo "released=true" >> "${GITHUB_OUTPUT}"
  exit 0
fi

git fetch origin main
parent_on_main=0
head_on_main=0
if git merge-base --is-ancestor "HEAD^" origin/main; then
  parent_on_main=1
fi
if git merge-base --is-ancestor HEAD origin/main; then
  head_on_main=1
fi

# Commit reached the remote even though this client saw a push error.
if [[ "${head_on_main}" -eq 1 ]]; then
  git push origin "${RELEASE_TAG}"
  echo "released=true" >> "${GITHUB_OUTPUT}"
  exit 0
fi

# Strictly behind: parent is on main, this release commit is not.
if [[ "${parent_on_main}" -eq 1 ]]; then
  echo "released=false" >> "${GITHUB_OUTPUT}"
  echo "main advanced past this commit; a newer pipeline will cut the release"
  exit 0
fi

echo "released=false" >> "${GITHUB_OUTPUT}"
exit 1
