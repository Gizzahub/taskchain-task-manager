package releaseworkflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the actual shell checks without a token, a network client or a release.
func TestVersionedDraftChecks(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../scripts/release-draft.sh")
	if err != nil {
		t.Fatal(err)
	}
	lib, _, ok := strings.Cut(string(raw), "\nmode=")
	if !ok {
		t.Fatal("release functions not found")
	}
	for _, scenario := range []string{"valid", "duplicate", "published", "extra", "changed", "wrong-tag", "old-version", "invalid-version"} {
		t.Run(scenario, func(t *testing.T) {
			script := lib + "\n" + releaseFixture
			cmd := exec.Command("bash", "-c", script)
			cmd.Dir = t.TempDir()
			tag := "v1.2.3"
			switch scenario {
			case "old-version":
				tag = "v0.1.0"
			case "invalid-version":
				tag = "v1.2.3/other"
			}
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + cmd.Dir, "RELEASE_TAG=" + tag, "SCENARIO=" + scenario}
			out, err := cmd.CombinedOutput()
			if (err == nil) != (scenario == "valid") {
				t.Fatalf("unexpected result: %v\n%s", err, out)
			}
			if _, err := os.Stat(filepath.Join(cmd.Dir, "unexpected")); !os.IsNotExist(err) {
				t.Fatal("unexpected remote operation")
			}
		})
	}
}

const releaseFixture = `
mode=draft
work=fixture
mkdir "$work" source
commit=0123456789012345678901234567890123456789
tree=1234567890123456789012345678901234567890
contract=contract.json
echo '{"schemaVersion":2}' >"$contract"
cp "$contract" source/provenance.json
for name in "${names[@]}"; do
    printf data >"source/$name"
    hash=$(shasum -a 256 "source/$name" | cut -d' ' -f1)
    jq --arg n "$name" --arg h "$hash" '.artifacts += [{name:$n,sha256:$h,bytes:4}]' "$contract" >tmp
    mv tmp "$contract"
    printf '%s  %s\n' "$hash" "$name" >>source/SHA256SUMS
done
cp "$contract" source/provenance.json
printf '%s\n' "${files[@]}" | jq -Rs --arg tag "$tag" --arg c "$commit" '
  {tag_name:$tag,target_commitish:$c,id:42,draft:true,prerelease:false,name:"release",body:"notes",
   assets:(split("\n")[:-1]|map({name:.,state:"uploaded",size:4,id:1}))}' >release
case "$SCENARIO" in
  changed) printf edit >"source/${names[0]}" ;;
  extra) jq '.assets += [.assets[0]]' release >tmp; mv tmp release ;;
  published) jq '.draft=false' release >tmp; mv tmp release ;;
esac
git() { echo "$commit"; }
gh() {
    case "$1 $2" in
      "api repos/$repo/git/ref/tags/$tag")
        if [[ $SCENARIO == wrong-tag ]]; then echo '{"type":"commit","sha":"other"}'
        else printf '{"type":"commit","sha":"%s"}\n' "$commit"; fi ;;
      "api repos/$repo/git/commits/$commit") echo "$tree" ;;
      "api repos/$repo/releases?per_page=100&page=1")
        if [[ $SCENARIO == duplicate ]]; then jq -s . release release; else jq -s . release; fi ;;
      "api repos/$repo/releases/42") cat release ;;
      "release download") cp source/* "$7/" ;;
      *) touch unexpected; return 1 ;;
    esac
}
lookup_draft
check_release initial "$work/verified"
`
