# Git 이력에서 ID 예약 가져오기

`import-ids`는 로컬 Git ref에서 도달 가능한 카드 이력을 읽어 삭제된 카드의 ID도
예약한다. 카드를 복사하거나 Git 상태를 변경하지 않는다.

```sh
# source-repo와 tasks는 예시다. 실제 저장소 루트와 저장소 상대 보드 경로를 지정한다.
./build/taskchain-task-manager import-ids --repo ./source-repo --board tasks --preview --json
./build/taskchain-task-manager import-ids --repo ./source-repo --board tasks --dir ./tasks --adopt --json
```

먼저 preview의 `history.refs`, `history.ids`와 수집 범위를 확인한다. 적용은 이력을 다시
읽으므로 preview와 같은 snapshot을 고정하는 승인 절차는 아니다. `--adopt`는 기존 보드에
ID 원장이 없을 때 필요하다. 이미 초기화된 대상에는 생략한다. 반복 적용은 합집합이며
기존 예약을 지우지 않는다. stdout 전송 실패 뒤에도 예약됐을 수 있어 같은 명령을 재시도한다.

## 기존 카드 ID 이관 계획

```sh
./build/taskchain-task-manager import-ids --repo ./source-repo --board tasks --preview --plan-ref refs/heads/main --json
```

`--plan-ref`에는 스캔한 로컬 ref의 전체 이름을 지정한다. `migration.ref`가 가리키는 Git 객체의
카드만 읽는다. 작업 트리 변경은 포함되지 않는다. 이 옵션은 `--preview`에서만 쓸 수 있다.
원본 파일, Git 참조, 예약 원장을 변경하지 않는다.

- `migration.cards`는 보관된 카드를 제외한 카드 수다. `changes`는 기존 ID 순으로 정렬한
  파일 경로와 변경 전후 ID다. 정규 ID는 유지한다. 기존 ID가 없는 카드, 중복 ID,
  지원하지 않는 구역, 잘못된 참조 형식이나 번호 공간 부족은 오류다.
- 새 ID의 종류는 issue, plan, backlog 구역에서 각각 ISSUE, PLAN, BACKLOG로 정하고
  나머지 작업 구역과 manual에서는 TASK로 정한다. 과거 이력과 선택한 카드 및 관계에서
  관측한 가장 큰 정규 번호 다음부터 999까지 배정한다. 보관된 카드의 번호도 재사용하지 않는다.
- `references`에는 `depends-on`, `blocks`, `blocked-on`, `parent`, `children`, `related`,
  `deferred-until`, `discovered-in`, `promoted-to`의
  출발점과 도착점을 변환 전후로 기록한다. 중복 참조도 각각 보존한다.
  `targetKind`는 외부 조건(`external:`)과 연기 날짜(ISO 날짜 또는 RFC3339)를 각각
  `external`, `date`로 보존한 뒤 활성 카드(`active`), 해당 시점의 보관 카드(`archive`),
  스캔한 모든 ref 이력의 헤더 ID(`history`) 순으로 대조한다. `active`만 `internal: true`이며
  대상 ID 변경 후보가 된다. 과거 헤더를 읽을 수 없으면 선언 근거로 쓰지 않는다.
  나머지는 ADR/REQ/CAP/SCENARIO 형식(`document`), 공백이 포함된 발견 경위(`context`),
  미확인(`unresolved`)으로 표시한다. 형식 분류는 문서의 실재나 의존성 해소를 입증하지 않는다.

### 기존 ID 조회와 CE 예약 대조

`--preview --plan-ref`에서 `--ce-reservations`를 지정하면 원본 Git 공통 디렉터리의
`ce/card-id-reservations/highest.json`과 `issuance.log`에서 가장 높은 번호를 읽는다.
이 값은 `migration.reservationFloor`로 표시하며, 이력·활성 카드·관계와 비교해
가장 큰 번호 다음부터 배정한다. 파일이 없거나 잘못된 경우 중단한다. 이 옵션을
생략하면 CE 예약을 읽지 않는다. 조회는 잠금을 획득하지 않으며 동시 발급을 막지 않는다.

`migration.identities`는 모든 활성 카드의 경로, 기존 이름(`legacy`, 있는 경우),
현재 ID(`current`), 후보 ID(`planned`)를 제공한다. 같은 명령에 `--lookup OLD-A`를
추가하면 어느 이름으로든 해당 카드 한 건을 `lookup`에 반환한다. 미등록 이름은 오류다.
전환한 카드는 정규 `id`와 함께 이전 비정규 ID를 단일 문자열 `legacy-id`로 보존한다.
공백이나 구두점이 포함된 이름도 문자열 그대로 대조한다. 앞뒤 공백과 빈 이름,
`external:`로 시작하는 외부 조건, 정규 ID는 별칭으로 쓸 수 없다. 활성 카드나
보관 카드의 ID와 충돌하거나 중복된 별칭은 거부한다. 전환 전 후보는 스냅샷에서만 유효하다.
이 조회는 미리보기 범위에 한정되며 다른 명령의 ID 해석을 변경하지 않는다.

### 일괄 전환용 Git 패치

`--preview --plan-ref`에 `--ce-reservations --patch`를 함께 지정하면
`migration.patch`에 되돌릴 수 있는 unified diff를 포함한다. 변경이 없으면
필드가 생략된다. 패치는 카드 헤더의 ID와 활성 참조를 치환하고, 이전 ID를
`legacy-id`에 기록한다. 본문, 과거 증거, 보관 카드는 쓰지 않는다. 번호로 시작하는
카드 파일명과 정규 ID가 다르면 파일명도 변경하며 `identities[].plannedPath`에
대상 경로를 표시한다. 바뀐 파일명에 대한 문서 링크는 별도로 점검한다.
패치 작성 범위는 TASK·PLAN·ISSUE·BACKLOG 세 자리 번호까지다. 활성 카드의
FEEDBACK ID나 네 자리 번호, 미확인 참조, 지원하지 않는 경로나 값 표현,
대상 경로 충돌은 오류로 처리한다.
헤더까지 출력하므로 결과를 공개 로그에 남기지 않는다.

적용 전 깨끗한 전용 작업 트리의 HEAD가 `migration.ref.oid`와 같은지 확인한다.
저장한 JSON에서 `migration.patch`를 줄바꿈 추가 없이 추출해 `git apply --index --check`로
검사한다. 발급 도구에서 같은 HEAD에 대해 `changes[].to` 전체를 한 번에 예약한다.
거절되면 적용을 중단한다. 예약 후 보관한 동일 패치로 `git apply --index`를 실행한다.
검증 실패 시 추가 편집 전에 동일한 패치에 `git apply --reverse --index`를 적용하고
인덱스와 작업 트리를 기준 커밋에 대조한다. 발급 번호는 복구 후에도 재사용하지 않는다.
이 옵션은 패치만 생성한다. Git 쓰기, 발급, 일반 명령의 별칭 지원은 포함하지 않는다.

계획은 번호 예약이나 적용 승인이 아니다. 대상 원장의 미사용 예약, 본문, 다른 파일과
저장소의 참조는 조회하지 않는다. 실제 전환 전에 원장과 이력의 변경 여부, 외부 참조,
기존 ID로 조회할 방법을 확인한다.

## 수집 범위

- 로컬 branch, remote-tracking ref, tag, 기타 `refs/` 전체를 읽는다. fetch하지 않는다.
- merge 양쪽과 삭제 전 이력을 포함한다. ref가 가리키지 않는 detached HEAD, reflog,
  unreachable 객체, 미수신 remote 이력, 커밋되지 않은 삭제 이력은 포함하지 않는다.
- 파일명이 아니라 내용의 줄 시작 `id:`를 읽는다. TASK/PLAN/ISSUE/BACKLOG의 숫자
  identity를 정규화하며 본문·코드 블록의 후보도 보수적으로 예약한다.
- 보드 아래 Markdown 파일과 archive/_archive를 포함한다. README/INDEX/TEMPLATE 파일,
  보드 아래 `.ce`/`evidence` 경로는 제외한다. 후보 symlink는 오류다.
- 현재 보드 디렉터리가 삭제돼 있어도 과거 이력을 읽는다. `--board`는 glob이 아닌
  정규화된 저장소 상대 경로다. 저장소 전체를 뜻하는 `.`은 허용하지 않는다.

## 실패와 안전 경계

shallow 저장소, replace refs, grafts, partial/promisor 설정이 있는 저장소, 지원하지 않는
Git 환경 override, commit으로 해석할 수 없는 ref는 거부한다. promisor 설정은 `false`라도
존재하면 거부한다. 전체 로컬 이력을 가진 별도 저장소에서 검토 후 실행한다.
pager·서명 검증·fsmonitor·lazy fetch는 비활성화한다. 설치된 Git이 필요한 옵션을
지원하지 않으면 실패하며 네트워크 조회로 우회하지 않는다.

조회 제한은 2분, ref 4,096개, tree 8,192개, blob/ID 각각 65,536개다.
blob 하나는 16 MiB, Git 호출별 stdout과 전체 blob 응답은 64 MiB, stderr는 8 KiB로
제한한다. 초과·객체 누락·손상·조회 중 ref 변경이면 부분 결과를 대상에 적용하지 않는다.
성공한 조회만 보드 잠금 아래 기존 예약과 합친다.

마지막 ref 비교는 조회 snapshot 확인이지 Git 전체 잠금이 아니다. 조회 뒤 새 커밋이나
다른 clone의 예약까지 보호하지 않는다. 이관 중에는 원본 쓰기를 중단하고 필요한 ref를
사전에 확보한다. 이 기능만으로 CE 전체 dialect 호환이나 공유 worktree 예약이 완성되지는 않는다.
