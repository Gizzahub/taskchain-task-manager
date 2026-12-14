#!/usr/bin/env bash
# Only draft and publish use the network. Never run a downloaded file.
set -euo pipefail
repo=Gizzahub/taskchain-task-manager
tag=${RELEASE_TAG:?set RELEASE_TAG}
fail() { echo "release: $*" >&2; exit 1; }
[[ $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ && $tag != v0.1.0 ]] || fail 'expected a new stable vX.Y.Z tag'
contract="docs/releases/$tag.json"
work=build/release-signing
names=(taskchain-task-manager-darwin-arm64 taskchain-task-manager-linux-amd64 taskchain-task-manager-linux-arm64)
files=("${names[@]}" SHA256SUMS provenance.json)

validate_contract() {
    jq -es --arg tag "$tag" --arg repo "github.com/$repo" '
      length == 1 and (.[0] |
      (keys == ["artifacts","goVersion","releaseTag","repository","schemaVersion","skillsTree","sourceCommit","sourceTree"]) and
      .schemaVersion == 2 and .releaseTag == $tag and .repository == $repo and
      (.goVersion | test("^go[0-9]+[.][0-9]+[.][0-9]+$")) and
      ([.sourceCommit,.sourceTree,.skillsTree] | all(test("^[0-9a-f]{40}$"))) and
      ([.artifacts[].name] == ["taskchain-task-manager-darwin-arm64","taskchain-task-manager-linux-amd64","taskchain-task-manager-linux-arm64"]) and
      (.artifacts | all(keys == ["bytes","name","sha256"] and
          (.bytes | type == "number" and . > 0 and floor == .) and
          (.sha256 | test("^[0-9a-f]{64}$")))))' "$1" >/dev/null
    commit=$(jq -r .sourceCommit "$1")
    tree=$(jq -r .sourceTree "$1")
    [[ $(git rev-parse "$commit^{tree}") == "$tree" ]]
    [[ $(git rev-parse "$commit:skills") == "$(jq -r .skillsTree "$1")" ]]
}

verify_bytes() {
    local dir=$1 expected=$2 name hash size
    cmp "$expected" "$dir/provenance.json"
    jq -r '.artifacts[] | "\(.sha256)  \(.name)"' "$expected" | cmp - "$dir/SHA256SUMS"
    for name in "${names[@]}"; do
        hash=$(jq -r --arg n "$name" '.artifacts[] | select(.name==$n) | .sha256' "$expected")
        size=$(jq -r --arg n "$name" '.artifacts[] | select(.name==$n) | .bytes' "$expected")
        [[ $(wc -c < "$dir/$name") -eq $size ]] || fail "size mismatch: $name"
        printf '%s  %s\n' "$hash" "$dir/$name" | shasum -a 256 -c -
    done
}

prepare() {
    local out="build/public-$tag" src=build/release
    [[ ! -e $out ]] || fail "output exists: $out"
    make RELEASE_DIR="$src" release-candidate-verify
    mkdir "$out"
    jq --arg tag "$tag" --arg skills "$(git rev-parse HEAD:skills)" '
      {schemaVersion:2, releaseTag:$tag, repository, sourceCommit:.source.commit,
       sourceTree:.source.tree, skillsTree:$skills, goVersion:(.toolchain.goVersion | split(" ")[2]),
       artifacts:[.artifacts[] | {name,sha256,bytes}]}' "$src/provenance.json" >"$out/provenance.json"
    validate_contract "$out/provenance.json"
    [[ $commit == "$(git rev-parse HEAD)" ]]
    [[ ! -e $contract ]] || fail "contract already exists: $contract"
    cp "$src/SHA256SUMS" "$src"/taskchain-task-manager-* "$out/"
    verify_bytes "$out" "$out/provenance.json"
    echo "Review $out/provenance.json for $contract"
}

check_tag() {
    local remote
    [[ $(git rev-parse "refs/tags/$tag^{commit}") == "$commit" ]]
    remote=$(gh api "repos/$repo/git/ref/tags/$tag" --jq '.object')
    if [[ $(jq -r .type <<<"$remote") == tag ]]; then
        remote=$(gh api "repos/$repo/git/tags/$(jq -r .sha <<<"$remote")" --jq '.object')
    fi
    jq -e --arg commit "$commit" '.type=="commit" and .sha==$commit' <<<"$remote" >/dev/null
    [[ $(gh api "repos/$repo/git/commits/$commit" --jq '.tree.sha') == "$tree" ]]
}

lookup_draft() {
    local page count
    : >"$work/matches"
    for ((page=1; page<=100; page++)); do
        gh api "repos/$repo/releases?per_page=100&page=$page" >"$work/page"
        count=$(jq -er 'if type=="array" then length else error("expected releases") end' "$work/page")
        jq -c --arg tag "$tag" '.[] | select(.tag_name==$tag)' "$work/page" >>"$work/matches"
        if (( count < 100 )); then break; fi
    done
    (( page <= 100 )) || fail 'pagination limit exceeded'
    jq -es 'length==1 and .[0].draft==true and (.[0].id|type=="number")' "$work/matches" >/dev/null
    jq -r .id "$work/matches" >"$work/id"
}

check_release() {
    local phase=$1 dir=$2 draft=true id name
    id=$(cat "$work/id")
    [[ $id =~ ^[0-9]+$ ]]
    local required=("${files[@]}")
    if [[ $phase != initial ]]; then required+=(bundle.json); fi
    if [[ $phase == public ]]; then draft=false; fi
    check_tag
    gh api "repos/$repo/releases/$id" >"$work/current"
    jq -e --arg tag "$tag" --arg commit "$commit" --argjson id "$id" --argjson draft "$draft" '
      .id==$id and .tag_name==$tag and .target_commitish==$commit and .draft==$draft and
      .prerelease==false and (.assets|all(.state=="uploaded"))' "$work/current" >/dev/null
    printf '%s\n' "${required[@]}" | jq -Rs 'split("\n")[:-1]|sort' |
        jq -e --slurpfile now "$work/current" '. == ([$now[0].assets[].name]|sort)' >/dev/null
    jq -S '{name,body,assets:([.assets[]|select(.name!="bundle.json")|{name,id,size}]|sort_by(.name))}' "$work/current" >"$work/snapshot"
    if [[ ! -e $work/original ]]; then
        [[ $phase == initial && $mode == draft ]]
        jq -r '.name,.body' "$work/current" >"$work/text"
        if grep -Eiq '(/Users/|/home/|mydevbox|devenv|worktrees|release-session|\.codex|tasks/(todo|doing|review|blocked)|[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12})' "$work/text"; then
            fail 'non-public metadata'
        fi
        cp "$work/snapshot" "$work/original"
    fi
    cmp "$work/original" "$work/snapshot"
    mkdir "$dir"
    local patterns=()
    for name in "${required[@]}"; do patterns+=(--pattern "$name"); done
    gh release download "$tag" --repo "$repo" --dir "$dir" "${patterns[@]}"
    verify_bytes "$dir" "$contract"
    if [[ $phase != initial ]]; then cmp "$work/bundle.json" "$dir/bundle.json"; fi
}

verify_bundle() {
    local dir=$1 file
    for file in "${files[@]}"; do
        gh attestation verify "$dir/$file" --repo "$repo" --bundle "$work/bundle.json" \
          --predicate-type "https://github.com/$repo/verified-release/v2" \
          --cert-identity "https://github.com/$repo/.github/workflows/release.yml@refs/heads/master" \
          --cert-oidc-issuer https://token.actions.githubusercontent.com
    done
}

mode=${1:?expected prepare, draft or publish}
if [[ $mode == prepare ]]; then prepare; exit 0; fi
[[ $GITHUB_REPOSITORY == "$repo" && $GITHUB_REF == refs/heads/master && $GITHUB_EVENT_NAME == workflow_dispatch ]]
[[ $(git rev-parse HEAD) == "$GITHUB_SHA" ]]
validate_contract "$contract"
git merge-base --is-ancestor "$commit" HEAD
case $mode in
    draft)
        mkdir -p build
        mkdir "$work"
        lookup_draft
        check_release initial "$work/verified"
        ;;
    publish)
        [[ -n $ATTESTATION_ID && -s $BUNDLE ]]
        cp "$BUNDLE" "$work/bundle.json"
        verify_bundle "$work/verified"
        check_release initial "$work/before"
        gh release upload "$tag" "$work/bundle.json" --repo "$repo"
        check_release bundled "$work/after"
        verify_bundle "$work/after"
        check_tag
        gh api --method PATCH "repos/$repo/releases/$(cat "$work/id")" -F draft=false >"$work/published"
        check_release public "$work/public"
        verify_bundle "$work/public"
        ;;
    *) fail 'unknown mode' ;;
esac
