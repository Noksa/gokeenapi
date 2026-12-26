#!/usr/bin/env bash

set -euo pipefail

repo="repos/${GITHUB_REPOSITORY:?}"
tag="${GITHUB_REF_NAME:?}"
commit="$(git rev-parse HEAD)"

validate_draft() {
  jq -er --arg tag "$tag" --arg commit "$commit" '
    if .tag_name != $tag or .draft != true then
      error("Expected a draft release for " + $tag)
    elif .target_commitish != $commit then
      error("Draft must target the exact tagged commit " + $commit)
    elif ((.body // "") | test("\\S") | not) then
      error("Draft release notes are required")
    else
      .id
    end
  '
}

if [[ "${1:-}" == check ]]; then
  gh api "$repo/releases" --paginate |
    jq -esc --arg tag "$tag" '
      [.[][] | select(.tag_name == $tag)] |
      if length == 1 then .[0] else error("Expected one release draft for " + $tag) end
    ' | validate_draft
  exit
fi

release_id="${1:?Pass check or the verified draft release ID}"
release="$(gh api "$repo/releases/$release_id")"
[[ "$(validate_draft <<< "$release")" == "$release_id" ]]

shopt -s nullglob
archives=(generated/*.tar.gz)
if (( ${#archives[@]} != 6 )); then
  printf 'Expected six release archives, found %s\n' "${#archives[@]}" >&2
  exit 1
fi

for archive in "${archives[@]}"; do
  name="${archive##*/}"
  asset_id="$(jq -r --arg name "$name" '.assets[] | select(.name == $name) | .id' <<< "$release")"
  if [[ -n "$asset_id" ]]; then
    gh api "$repo/releases/assets/$asset_id" --method DELETE --silent
  fi
  encoded_name="$(jq -nr --arg name "$name" '$name | @uri')"
  upload_url="https://uploads.github.com/$repo/releases/$release_id/assets?name=$encoded_name"
  gh api "$upload_url" --method POST -H 'Content-Type: application/gzip' --input "$archive" --silent
done

prerelease=false
if [[ "${tag#v}" =~ -(alpha|beta|rc) ]]; then
  prerelease=true
fi
# Include the tag name so the release update keeps the draft associated with it.
gh api "$repo/releases/$release_id" --method PATCH \
  -f "tag_name=$tag" -F draft=false -F "prerelease=$prerelease" --jq .html_url
