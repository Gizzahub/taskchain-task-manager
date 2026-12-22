#!/usr/bin/env bash
# Run from the repository root. Only temporary client directories are used.
set -euo pipefail
: "${SKILL_BASE:?set SKILL_BASE to a trusted previous tag or commit}"
base=$(git rev-parse --verify --end-of-options "${SKILL_BASE}^{commit}")
target=$(git rev-parse --verify HEAD)
[[ "$base" != "$target" ]] || { echo 'choose a distinct baseline' >&2; exit 1; }
status=$(git status --porcelain)
[[ -z "$status" ]] || { echo 'a clean candidate checkout is required' >&2; exit 1; }
mkdir -p build
work=$(mktemp -d "$PWD/build/skill-release.XXXXXXXX")
trap 'rm -r -- "$work"' EXIT
mkdir "$work"/{home,base,target,fresh,upgrade,previous,bin}
ln -s "$(command -v git)" "$work/bin/git"
GOWORK=off go build -trimpath -buildvcs=false -mod=readonly -o "$work/installer" ./cmd/skill-bundle

# Compare against independent Git exports, including dotfiles and extra paths.
git archive "$base" skills | tar -xf - -C "$work/base"
git archive "$target" skills | tar -xf - -C "$work/target"
for skill in workspace lifecycle discovery planning autonomous intake; do
    test -s "$work/target/skills/task-manager-$skill/SKILL.md" || {
        echo "missing required skill: $skill" >&2
        exit 1
    }
done
printf 'base=%s\ncandidate=%s\nskillsTree=%s\n' "$base" "$target" "$(git rev-parse "$target:skills")"

install_bundle() {
    env -i HOME="$work/home" PATH="$work/bin" "$work/installer" -dir "$work/$1" "${@:2}"
}
verify_bundle() {
    diff -r "$work/$2/skills" "$work/$1"
}
install_bundle fresh -to "$target"
diff -r "$work/previous" "$work/fresh"
install_bundle fresh -to "$target" -apply
verify_bundle fresh target
install_bundle fresh -to "$target" -apply
verify_bundle fresh target

# Preserve the previous root even if a downgrade would drop a whole bundle.
for root in previous upgrade; do
    install_bundle "$root" -to "$base" -apply
    verify_bundle "$root" base
done
install_bundle upgrade -from "$base" -to "$target" -apply
verify_bundle upgrade target

base_names=$(cd "$work/base/skills" && printf '%s\n' task-manager-*)
target_names=$(cd "$work/target/skills" && printf '%s\n' task-manager-*)
if [[ "$base_names" == "$target_names" ]]; then
    install_bundle upgrade -from "$target" -to "$base" -apply
    verify_bundle upgrade base
    install_bundle upgrade -from "$base" -to "$target" -apply
    verify_bundle upgrade target
    echo 'rollback=in-place'
else
    if install_bundle upgrade -from "$target" -to "$base" -apply >"$work/refusal" 2>&1; then
        echo 'unexpected removal of an installed bundle' >&2
        exit 1
    fi
    cat "$work/refusal"
    grep -q 'refuse implicit removal' "$work/refusal"
    verify_bundle upgrade target
    echo 'rollback=preserved-root (client switch not exercised)'
fi
verify_bundle previous base

# A client edit must prevent the entire update, including unrelated bundles.
printf 'local edit\n' > "$work/previous/task-manager-workspace/.local"
if install_bundle previous -from "$base" -to "$target" -apply >"$work/drift" 2>&1; then
    echo 'unexpected overwrite of a local edit' >&2
    exit 1
fi
cat "$work/drift"
grep -q 'preserve local changes' "$work/drift"
printf 'local edit\n' | cmp - "$work/previous/task-manager-workspace/.local"
unlink "$work/previous/task-manager-workspace/.local"
verify_bundle previous base
echo 'skill release verification passed'
