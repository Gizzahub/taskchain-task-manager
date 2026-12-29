# TaskChain Task Manager

사람과 코딩 에이전트가 같은 Git 저장소 안의 작업 상태를 안전하게 공유하도록
**소유권·중단 복구·실행 이력**을 제공하는 local-first task runtime입니다.
서버도 계정도 외부 에이전트 도구도 필요하지 않고, 보드는 `git diff`로 읽히는
마크다운 파일로 남습니다.

왜 이런 도구가 필요한지, 무엇을 보장하고 무엇을 보장하지 않는지는
[왜 이 도구인가](docs/why.md)를 보십시오.

현재는 초기 개발 단계이며 카드 codec과 **초기화·생성·목록·조회·의존성 기반 ready·실행 대상별 queue·구문 검증**을 제공합니다.
claim/release와 소유권 기반 상태 전이·재개를 지원합니다. Intent/Batch/Iteration 문서의 구문 검증과 불변 등록·조회를 제공합니다.
명시한 여러 저장소의 카드 또는 등록 context를 읽기 전용으로 조회할 수 있습니다.

## 통합 요청 접수와 조회

`task integration request --queue-root /absolute/shared/queue --repo /absolute/repo
--repo-id CANONICAL_ID --task TASK --idempotency-key KEY --json`은 현재 delivery 실행과
Git tip을 묶어 영속 요청을 접수합니다. 같은 coordinator root를 사용하는 요청은 자원별
접수 순서를 공유합니다. `task integration status --queue-root /absolute/shared/queue --json`으로
조회하고, 실행 전 취소는 `task integration cancel`을 사용합니다. 자세한 인자는 각 명령의
`--help`에서 확인합니다.

이 단계는 접수·조회·취소를 제공합니다. 실제 통합 실행기는 별도 구현 대상입니다.
coordinator의 대기 순서는 로컬 요청에서 측정하며, provider의 입장 순서와 대기 사유는
관측 자료가 없으면 `UNKNOWN`으로 표시합니다. 저장소 ID는 호출자가 확인한 정본 ID를
지정하며 catalog의 명령 문자열을 실행하지 않습니다.

## 빌드와 실행

Go 1.26.6 이상이 필요합니다.

공개 릴리스는 `v0.1.0`(darwin/arm64)뿐이며 Linux 바이너리는 없습니다. Windows는 지원 대상이 아닙니다.
서명 검증과 설치는 [v0.1.0 서명, 설치, 검증](docs/release.md#v010-서명-설치-검증)을
따르세요. 후보를 만들고 검증하는 반복 절차, 플랫폼별 아티팩트 설치, 출처 manifest는
[릴리스 후보 절차](docs/release.md)를 따르세요. 첫 내부 후보의 고정 기록은
[릴리스 후보와 출처](docs/release-candidate.md)에 남아 있습니다.

```sh
make check
./build/taskchain-task-manager show examples/card.md --json
./build/taskchain-task-manager validate examples/card.md --json
./build/taskchain-task-manager init --dir ./tasks --json
./build/taskchain-task-manager create --dir ./tasks --title '첫 작업' --json
./build/taskchain-task-manager list --dir ./tasks --json
./build/taskchain-task-manager create --dir ./tasks --title '후속 작업' --depends-on TASK-1 --json
./build/taskchain-task-manager ready --dir ./tasks --json
./build/taskchain-task-manager queue --dir ./tasks --json
./build/taskchain-task-manager validate-context examples/context/intent.json --json
./build/taskchain-task-manager register-context examples/context/intent.json --dir ./tasks --json
./build/taskchain-task-manager show-context --dir ./tasks --kind intent --id INTENT-0123456789abcdef0123456789abcdef --revision 1 --json
./build/taskchain-task-manager query-workspace --manifest ./workspace.json --card-id TASK-1 --json
./build/taskchain-task-manager workspace-context --manifest ./workspace.json --card-id TASK-1 --card-id TASK-2 --json
```

`validate`는 YAML frontmatter의 구문·형식을 검사합니다. 완료 조건, 의존성,
실제 구현의 정확성이나 작업 완료 여부를 판정하는 명령은 아닙니다.
카드 내용의 명령을 실행하지 않습니다. `show`·`validate`는 읽기 전용이고,
`init`·`create`는 지정한 보드에 새 디렉터리·카드를 만듭니다.
`transition`은 소유권을 확인해 카드를 이동하고 `recover`는 기록된 미완료 전이를 재개합니다.

`validate-completion FILE --config RULES --json`은 카드 구조와 모든 완료 체크박스를
별도로 관측합니다. 실제 구현 완료·CE gate·증거·전이 권한을 인증하지 않습니다.
출력 필드와 지원 문법은 [완료 조건 관측](docs/completion-observation.md)을 따릅니다.

`validate-context`는 하나의 strict JSON Intent/Batch/Iteration 문서를 읽어 canonical bytes와
SHA-256 digest를 출력합니다. 보드 등록, TASK 존재 확인, 권한 부여, 실제 목표 달성
판정은 하지 않으며 입력 파일을 수정하지 않습니다. 문서 한도와 필드는
[Intent/Batch 문서 검증](docs/context-validation.md)을 따릅니다.

`register-context`는 검증된 문서를 보드의 불변 context registry에 등록하고,
`show-context`는 명시한 kind·ID·revision 하나를 조회합니다. 등록은 board-local이며
자동 latest/head, Git 이력, common worktree 공유, task 생성, 평가 실행을 제공하지
않습니다. 같은 canonical bytes 재시도는 unchanged이고 다른 bytes는 충돌입니다.
자세한 참조 검증과 재시도 경계는 [Intent/Batch context registry](docs/context-registry.md)를
참조하세요.

`link-evidence`와 `evidence-links`는 기존 TASK와 중단 영수증을 불변 메타데이터로
연결하고 조회합니다. 카드 상태·claim·review 판단을 바꾸지 않으며 원문 payload나
대화는 저장하지 않습니다. 계약과 예시는 [중단 증거 링크](docs/evidence-links.md)를
참조하세요.

`query-workspace`는 strict JSON manifest에 명시한 저장소만 읽습니다. 카드 ID 또는
등록 context의 정확한 revision을 조회하며 충돌은 명시한 저장소 이름으로 해소합니다.
입력·경로 경계와 결과 규칙은 [Workspace 조회](docs/workspace-query.md)를 따릅니다.
`workspace-context`는 여러 카드 ID의 모든 저장소별 결과를 한 번에 돌려주며 보드
lock 디렉터리를 만들지 않습니다. 입력 한도와 동시 변경 경계는
[Workspace 카드 묶음 조회](docs/workspace-context.md)를 따릅니다.

`task batch-check`는 카드 묶음안과 남은 기준의 재배정안을 현재 보드와 대조해 누락, 중복,
선행 순서, 저장소 혼합을 찾습니다. 묶음의 뜻은 판단하지 않습니다. 입력 형식은
[묶음안 검사](docs/batch-check.md)를 따릅니다.

에이전트가 정확히 하나의 writer-coordinated 조회와 bounded no-write snapshot 중 선택할 때는
[workspace integration skill](skills/task-manager-workspace/SKILL.md)을 사용하세요.
재현 가능한 manifest·합성 보드·출력은 번들 안의
[workspace fixture](skills/task-manager-workspace/assets/workspace/README.md)에 있습니다.
격리된 task 실행의 목적(delivery·experiment·review), 목적별 branch/worktree, 보존·폐기
경계는 [task lifecycle skill](skills/task-manager-lifecycle/SKILL.md)을 사용하세요.
이 저장소는 스킬 설치나 클라이언트 자동 탐색을 수행하지 않습니다. 사용자가 설정한
클라이언트 스킬 디렉터리에 번들 전체를 수동으로 복사하고 CLI를 `PATH`에 둡니다.
아래 명령은 저장소 루트에서 실행하며, 대상 번들 경로가 아직 없어야 합니다.

```sh
make build
export PATH="$PWD/build:$PATH"
client_skills_dir=${CLIENT_SKILLS_DIR:?set your configured client skill directory}
test -d "$client_skills_dir"
test ! -e "$client_skills_dir/task-manager-workspace"
cp -R skills/task-manager-workspace "$client_skills_dir/"
test ! -e "$client_skills_dir/task-manager-lifecycle"
cp -R skills/task-manager-lifecycle "$client_skills_dir/"
```

실제 작업에서는 caller가 제공한 workspace manifest를 사용합니다. 번들 안의
fixture는 합성 예시이며 설치된 스킬 디렉터리에서 직접 `git init`하지 않습니다.

유지형 Intent는 trigger와 유한 예산을 선언하고, Iteration은 기준별 관측·사용량·중단
사유를 기록합니다. 작업 없는 idle도 기록할 수 있습니다. 스케줄러나 실행기는 아니며
실제 예산 집행·증거 인증은 하지 않습니다. [유지형 관측 기록](docs/maintenance-iterations.md)을
참조하세요.

`create-bundle`은 정확한 등록 Intent에 연결된 여러 TASK와 Batch를 하나의 복구 가능한
요청으로 게시합니다. 명시적 프로토콜 채택·동일 요청 재개와 안전 경계는
[Task 일괄 생성](docs/task-bundles.md)을 따릅니다. LLM 계획 생성이나 실행 loop는 아닙니다.

`plan-progress`는 plan이 선언한 자식 카드를 보드의 완료 인덱스와 대조해 세어 줍니다.
이 수는 **읽을 때마다 파생**되며 카드에 다시 기록하지 않습니다 — 파일에 남겨야 하는
소비자가 그 쓰기와 성공 여부 보고를 소유합니다. 세는 일을 카드 이동에 묶으면
「옮겨졌는데 세어지지 않은」 상태가 생기므로 일부러 묶지 않았습니다. 미확정 전이가
남은 카드는 아직 속한 zone이 없어 거부합니다.

`activate-policy`는 검증된 정책을 local/shared 보드에 불변으로 채택합니다.
모든 writer 업그레이드·중지, 최초 shared 채택의 `--all-worktrees` 확인,
중단 재개·새 worktree join 절차는 [정책 활성화](docs/policy-activation.md)를 따릅니다.
기존 정책 변경은 이전 authority/digest를 확인하는 [정책 revision](docs/policy-revision.md)을 사용합니다.
기존 module 카드의 명시 채택과 module/category별 단일·일괄 생성은
[모듈 경로 채택](docs/module-adoption.md)을 따릅니다.

## 생성·목록의 안전 경계

- 기본 `create`는 `todo/TASK-N.md`에 새 카드를 만듭니다. 기존 파일을 덮어쓰지 않습니다.
- `--id`를 생략하면 해당 종류의 현재 카드·소유권/전이 이력·영구 ID 원장 최댓값 다음을 할당합니다.
  새로 생성하거나 명시적으로 예약한 ID는 카드 삭제 후에도 다시 쓰지 않습니다.
  기본 local 모드는 Git 이력을 자동 조회하지 않습니다. 공유 ID 모드는 생성 때 이력을 확인합니다.
  기존 보드와 과거 ID는 [ID 예약·채택](docs/ids.md)을 따릅니다.
- `list`는 알려진 workflow·종류·archive/_archive 디렉터리를 검사하고 경로순 결과를 반환합니다.
  ID 중복·잘못된 카드·symlink를 발견하면 조용히 건너뛰지 않고 실패합니다.
- TASK/PLAN/ISSUE/BACKLOG ID를 읽고 `create --kind`로 종류별 카드를 생성합니다.
  숫자 ID의 패딩은 표기 차이이며 원본은 보존합니다. 실행 lifecycle은 TASK만 지원합니다.
  새 카드 파일명은 `.md`를 포함해 255 bytes 이하여야 하며, 초과하면 ID 예약 전에 거부합니다.
  기존 도구의 모든 dialect·Git 예약 방식과 호환된다는 뜻은 아닙니다.
- board 명령은 `.task-manager.lock`을 사용합니다. 다른 프로세스의 잠금이 있으면
  즉시 실패하며 자동으로 강제 해제하지 않습니다. 중단 뒤 잠금이 남으면 실행 중인 작업이
  없는지 확인하고 복구를 판단해야 합니다. 잠금이 있다는 이유만으로 삭제하지 마세요.
- 생성은 같은 filesystem의 임시 파일을 완성하고 ID를 영구 예약한 뒤 hard link로 공개합니다.
  예약 이후 실패하면 번호가 소비될 수 있으며 자동 재사용하지 않습니다.
  hard link를 지원하지 않는 filesystem은 오류를 반환합니다. 전원 손실·네트워크 filesystem·
  잠금을 무시하는 외부 편집기까지의 일관성을 보장하지 않습니다.
- 생성 후 출력이나 정리 단계가 실패하면 카드가 이미 존재할 수 있습니다.
  재시도 전에 `list`와 대상 파일을 확인하세요. 실행 중에는 보드를 외부에서 편집하지 마세요.

## 의존성과 ready

`create --depends-on TASK-1 --depends-on TASK-2`처럼 선행 작업을 각각 지정합니다.
파일에는 `depends-on: [TASK-1, TASK-2]`로 저장됩니다. 기존 단일 문자열도 읽지만
숫자·객체·빈 문자열 항목은 오류입니다. 필드 없음/null/빈 목록은 의존성 없음입니다.

`ready`는 바로 아래 `todo/`의 pending 카드 중 남아 있는 선행 카드가 모두 바로 아래
`done/`에 있는 항목을 경로순으로 반환합니다. 없으면 `{"outputVersion":1,"entries":[]}`입니다.
우선순위 정렬은 아직 없습니다.
kind 디렉터리(plan/issue 등)·archive·중첩 카드의 상태 표기만으로 완료를 인정하지 않습니다.
기본 파일 보드에서 이미 사라진 선행 TASK는 작업을 막지 않습니다. `ready`와 `queue`는
해당 ID를 `nonBlockingMissingDependencies`로 구분하며 완료로 판정하지 않습니다.
남아 있는 미완료 선행 작업은 계속 차단합니다. 새로 만드는 참조와 보관 원장 검증은
엄격하게 유지합니다. `ready`와 `create`는 중복 의존성·자기참조·순환을 거부합니다.
별도의 순환이 있어도 일부 정상 후보만 반환하지 않습니다. `list`는 관계 오류를 진단하기
위해 읽을 수 있지만 카드 자체나 소유 원장이 잘못된 형식이면 실패합니다.
기존 도구의 전체 dialect·완료 증거 계약을 이 기능만으로 대체하지 마세요.

`tasks/decision/`은 읽기 전용 입력 종류입니다. 큐에 오르는 카드는 `tasks/decision`의
직접 자식뿐이며, 상태가 정확히 `Proposed`이고 `execution-mode: decision`,
`needs-human: true`이며 `allowed-paths`가 없는 경우만 사람용 `runnable`에 들어갑니다.
중첩된 분류 카드와 활성화된 모듈의 decision 카드는 읽기 전용 목록으로 남고
`queue`와 `ready`에 들어가지 않습니다. `Accepted`를 비롯한 다른 상태는 큐에 올리지 않고
done 의존성을 만족시키지 않습니다. 조건이 어긋난 `Proposed`는 구현 범위로
올리지 않고 큐 전체를 거부합니다. `decision` 아래의 `todo` 같은 이름은 상태가
아니며, 이 종류는 생성·전이·claim 자격을 추가하지 않습니다.

`queue --dir ./tasks --json`은 `ready`의 todo 준비 조건, 활성 P0 issue, 그리고
위 조건의 native decision `Proposed`를 대상으로 `runnable`과
`agentRunnable`을 반환하며 각 항목에 `needsHuman`을 표시합니다.
`needs-human: true`인 카드는 `runnable`에만 포함됩니다. 결과에는
`runnableCount`와 `agentRunnableCount`도 있습니다. 선언한
`needs-human` 값이 YAML boolean이 아니면 오류로 종료합니다. 선언이 없으면
`false`입니다. 이 검증은 공통 카드 파서에 적용되므로 잘못된 값은 `show`,
`list`, `ready`, `claim` 등 카드 읽기 명령도 실패시킵니다. `queue`는
읽기 전용이며 `ready`·claim의 작업 선택 의미는 유지됩니다.
`execution-mode`와 `allowed-paths`는 구현, 외부 조치, 사람의 결정을 별도
경로로 분류합니다. 큐 항목에는 `executionMode`와 `allowedPaths`가 추가되며
P0 issue도 분류합니다. 형식, 경로 검증, 사람 전용 처리 규칙은
[큐의 실행 경로 분류](docs/disposition-routing.md)를 따릅니다.

구현 카드의 `allowed-paths`가 없거나 빈 목록이면 `needsScope`에만 표시됩니다.
다른 카드의 실행은 계속할 수 있습니다. `needsScope`가 남아 있으면 자동 실행 대상이
0건이어도 전체 작업이 완료된 것은 아닙니다.

## 실행권 예약

```sh
# 실제 새 시도에는 새 32자리 lowercase hex token을 만들어 보관하세요.
./build/taskchain-task-manager claim --dir ./tasks --id TASK-1 --owner developer --token 0123456789abcdef0123456789abcdef --json
./build/taskchain-task-manager release --dir ./tasks --id TASK-1 --owner developer --token 0123456789abcdef0123456789abcdef --json
```

claim은 ready 작업을 예약하며 카드의 내용·경로·상태를 변경하지 않습니다. held인 작업은
ready에서 제외됩니다. release는 예약만 해제하며 작업 완료를 의미하지 않습니다.
owner는 명시적 로컬 식별자이고 token은 재시도 식별자이지 인증 수단이 아닙니다.
출력 실패 등으로 결과가 불분명하면 같은 id/owner/token으로 재시도하세요.
다른 소유자의 해제, token의 다른 작업 재사용, released token 재획득은 거부합니다.
동일 held claim 또는 동일 release 재시도는 같은 결과입니다. 자동 만료·강제 회수는 없습니다.
`claim --resume`은 명시적으로 선택한 unclaimed doing/review/blocked/done 카드를 예약합니다.
다른 held claim을 빼앗거나 kind/archive/nested 카드를 예약하지 않습니다.

보드의 `.task-manager-claims.json`에 예약과 해제 이력을 보존합니다. 삭제·수동 편집하면
중복 실행 방지와 재시도 기록을 잃습니다. 다른 clone·worktree 사이의 분산 잠금은 아닙니다.
원장은 1 MiB로 제한하며 신규 claim에는 향후 release 공간도 예약합니다. 자동 이력 삭제는
없습니다. 손상·미지원 버전·중복 키·symlink는 오류이며 list/create/ready도 이를 무시하지 않습니다.
staged write 뒤 rename으로 교체하며 전원 손실이나 잠금을 무시하는 편집기는 보장 범위 밖입니다.

## 출력 계약 (초기, 안정화 전)

- 성공: exit 0, stdout에 JSON 한 개. config 없는 `validate`는
  `{"outputVersion":1,"valid":true}`인 구문 검사입니다.
- `validate FILE --config RULES --json`은 명시적 단일 카드 규칙과 criteria를 검사합니다.
  규칙 위반은 exit 3과 JSON findings를 반환하며 전체 보드나 완료 증거의 검증이 아닙니다.
- 오류: exit 1, stderr에 원인. stdout이 계약상 비어 있는 것은 아닙니다 — 결과 JSON을
  encode하던 중 실패하는 경로가 있어, 부분적으로 쓰인 stdout이 남을 수 있습니다.
- 잘못된 명령/인자: exit 2, 어떤 도메인 동작도 실행되기 전에 발견된 usage/인자 형태·값
  문제입니다. `--help`는 exit 0.
- 검사가 실행되어 규칙 위반을 발견한 경우: exit 3, stdout에 유효한(파싱 가능한) 결과
  JSON 문서가 있습니다. **이 코드는 명령마다 다릅니다** — 문서를 먼저 내보내고 그
  문서를 판정하는 `validate`·`validate-completion`만 3을 반환합니다. `archive`의
  정책 거부, `validate-policy`·`validate-context`의 무효 문서는 Go 오류로 처리되어
  exit 1과 빈 stdout이 됩니다. 「3 = 규칙 위반」을 CLI 전체로 일반화하지 마십시오.
- `show`는 알려진 메타데이터의 view이며 전체 원본 문서가 아닙니다.
- `tasks/` 아래 workflow 경로의 상태가 frontmatter보다 우선합니다. 다른 경로에서는
  frontmatter 상태를 사용합니다. 원본 파일은 수정하지 않습니다.
- 잘못되거나 끝나지 않은 YAML은 오류입니다. 이를 조용히 무시하지 않습니다.

### 공개 표면은 stdout 바이트 스트림뿐입니다

이 저장소에는 `pkg/`가 없습니다. 결과 문서를 만드는 타입은 전부 `internal/` 아래이거나
`package main`이라, 다른 모듈에서 import할 수 **없습니다** — 문서가 약속을 미룬 것이 아니라
`internal/`이 Go 컴파일러가 외부 import를 거부하는 경로이기 때문입니다.

따라서 이 CLI가 소비자에게 지는 계약은 **명령이 stdout에 쓰는 바이트와 exit code뿐**입니다.
타입 이름·필드 순서·Go 구조체 모양은 계약이 아니며 예고 없이 바뀝니다. 소비자는 JSON을
파싱해서 쓰고, 안정적인 Go API가 필요하면 그 요구를 이슈로 남겨 주세요 — 지금은 그런
표면이 존재하지 않습니다.

JSON stdout 문서의 최상위 `outputVersion`이 출력 포맷 버전입니다. 현재 값은 `1`입니다.
`schemaVersion`과 `schema-version`은 입력·중첩·저장 문서의 각 schema를 나타내며
stdout 포맷의 호환 신호가 아닙니다. 각 문서 schema와 출력 버전은 독립적으로 변경됩니다.

내부 codec은 원본 byte를 보존하고 본문의 첫 Status 셀만 변경할 수 있습니다.
상태 patch는 소유권을 확인하는 `transition`에서 사용하며 안정적인 외부 Go API는 아닙니다.
알 수 없는 필드는 파생 view에서 생략되지만 원본 byte에는 보존됩니다.
명시적인 [Git 이력 ID 가져오기](docs/git-import.md)를 지원합니다.
Git branch/worktree 관리·범용 카드 편집·분산 잠금은 아직 지원하지 않습니다.

상태 전이, 멱등 요청, pending journal 복구와 지원 한계는 [상태 전이 사용법](docs/lifecycle.md)을 읽어 주세요.
이동 없이 본문 Status cell을 고치려면 [같은 경로 상태 보정](docs/status-repair.md)을 따릅니다.
명시 정책의 kind 경로 이동은 [relocate 사용법과 현재 범위](docs/relocation.md)를 참고하세요.
완료 의존성을 보존하는 보관과 supersede/force는 [archive 사용법](docs/archive.md)을 따릅니다.
보관 영역과 비카드 문서의 구분은 [카드 발견 규칙](docs/discovery.md)을 따릅니다.
[worktree 읽기 전용 진단](docs/worktree-inspection.md)으로 활성화 전 topology를 확인합니다.
같은 저장소의 worktree 간 ID 할당은 [공유 ID 채택·복구](docs/shared-ids.md)를 따릅니다.
설정 필드·검증 범위·입력 제한은 [단일 카드 규격 검증](docs/card-validation.md)을 따릅니다.
같은 규칙을 생성에도 적용하려면 [명시 규칙으로 카드 생성](docs/configured-create.md)을 사용합니다.
별도 보드 정책 문서는 [읽기 전용 정책 검증](docs/policy-validation.md)으로 확인할 수 있습니다. 검증은 정책 활성화가 아닙니다.

## 개발과 라이선스

`make check`는 포맷·vet·race 테스트·빌드를 실행합니다.

`internal/taskstore`는 `-race`로 15~22분이 걸립니다. `make check`는 `-timeout 40m`을
주므로 문제가 없지만, 이 패키지만 `go test ./internal/taskstore/`로 직접 돌리면 Go의
기본 타임아웃 10분에 걸려 **실패한 것처럼 죽습니다** — 이때 `--- FAIL` 줄은 하나도
나오지 않고 panic만 남아 회귀로 오독하기 쉽습니다. 직접 돌릴 때는 `-timeout 40m`을
함께 주세요.
테스트 데이터는 합성 예제입니다. 보안 문제는 공개 이슈에 비밀정보를 첨부하지 마세요.
MIT 라이선스이며 파생 코드의 원저작권 고지는 [LICENSE](LICENSE)에 보존합니다.
릴리스 바이너리는 `v0.1.0` darwin/arm64만 제공하며 설치 자동화는 없습니다.
