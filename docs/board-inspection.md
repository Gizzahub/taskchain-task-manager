# 보드 조사와 진단

저장소 루트에서 실행한다. 스킬과 Agent Mesh 없이도 사용할 수 있다.

설치본의 동작이 문서와 다르면 먼저 `taskchain-task-manager version --json`으로
실행 중인 바이너리를 확인한다. 보드 밖에서도 쓸 수 있다. 사람이 읽을 때는
`taskchain-task-manager --version`을 쓴다.

- `version`은 Go 모듈 버전이다. `(devel)`은 릴리스 번호가 아니다.
- `revision`은 빌드에 기록된 커밋이다. 검사한 커밋 전체와 비교한다.
- `modified`가 `true`이면 빌드 당시 로컬 변경이 있었다. 알 수 없는 정보는
  JSON에서 `null`이다. 커밋이 같아도 수정 여부가 불명확하면 동일한 소스로 단정하지 않는다.

이 정보만으로 검사 통과나 보드 채택을 판단할 수 없다.

## 보드 후보와 진단

```sh
taskchain-task-manager task discover --tracker unknown --json
taskchain-task-manager task discover --tracker local --json
taskchain-task-manager task diagnose --tracker local --json
```

첫 명령으로 후보 경로를 확인하고 프로젝트가 선택한 관리 도구와 작성 주체를 확인한다.
아래 두 명령은 로컬 보드 사용이 확인된 경우에만 실행한다. 여러 저장소는 각각 판정한다.

| 선택 | 읽는 범위 |
|---|---|
| `unknown` (기본) | 최상위 경로 이름만 확인한다. `tasks`가 있어도 채택을 추정하지 않는다. |
| `external` | 소유 도구의 절차로 넘긴다. 로컬 보드나 외부 API를 읽지 않는다. |
| `none` | 대화에만 보고한다. 보드를 만들지 않는다. |
| `local` | 기존 `TASKS_DIR`(기본 `tasks`)에서 보관 카드를 포함해 조회한다. |

선택 우선순위는 명령행, 해당 실행에 지정한 `TASKCHAIN_TRACKER`, 기본값 순이다.
[task-discover](../agent-mesh-flows/task-discover.yaml)와
[task-diagnose](../agent-mesh-flows/task-diagnose.yaml)는 같은 CLI를 실행하는 선택적
워크플로우다. 실행 작업 디렉터리와 환경의 선택값, PATH의 제품 바이너리를 먼저 확인한다.
실행기 자체의 작업 기록과 보드 접근은 별개다.

두 명령은 JSON 버전 1을 출력한다. `coverage: not-scanned`이면 빈 목록으로 보드 상태를
판단할 수 없다. `local`에서는 카드 경로, ID, 상태, 보관 및 사람 담당 여부를 출력한다.
진단은 `findings`에 경로, 코드, 근거, 권장 조치를 더한다. ID와 출처 키 중복, 보드에서
찾지 못한 의존성, 차단 카드의 완료된 의존성, 사람 담당과 실행 등급의 혼재, 사람 확인만
남은 경우, 일부만 충족한 기준, 반복 검증 명령을 확인한다. 종료 0은 조회 성공이다.
읽기 실패는 1, 잘못된 옵션은 2다. 결과는 잠금 없는 관측이며 변경 중인 보드에서는
동일 시점의 결과를 보장하지 않는다. 원본 기준을 함께 기록하고 적용 직전에 다시 확인한다.

[감사 절차](../skills/task-manager-intake/references/audit.md)로 구현 근거와 남은 일의
담당자를 확인한다. 진단은 카드 안의 명령을 실행하거나 완료를 판정하지 않는다.

## 진단 결과를 대조할 때

현재 카드 수를 비교할 때는 `cards`에서 `archived`가 참인 항목을 분리하고, 같은 기준 시점의
보드 목록과 `path`를 대조한다. 예를 들어 보드가 인계 문서로 지정한 파일에
`invalid-frontmatter`가 표시되면 그 경로를 집계 범위 차이로 기록한다. 식별자가 없다는
이유만으로 파일을 제외하면 실제 카드 오류도 가려진다.

`dependency-not-seen`은 조회 범위에서 선행 카드를 찾지 못했다는 뜻이다.
등록 전에 원래 보드의 종결 기록과 다른 카드로의 이관 여부를 확인한다.
선행 카드가 종결됐더라도 실행에 필요한 검증 근거는 따로 확인한다.

## 등록 전 조회

```sh
taskchain-task-manager task list --origin-key editor/save --json
taskchain-task-manager task report-route --json
```

첫 명령은 보관 영역을 포함한 모든 일치를 경로순으로 반환한다. 등록이 허용된 경우에만
`task new`에 같은 키를 전달한다. 같은 종류의 한 건이면 기존 카드를 반환하며 JSON의
`existing`이 참이다. 다른 종류 또는 여러 건이면 등록을 거절한다. 동시 작성 사이의
고유성은 보장하지 않는다. 키는 영문자나 숫자로 시작하는 1~200자의 영문자, 숫자,
`._:/@-` 조합이다.

두 번째 명령은 현재 디렉터리의 `ce-tasks.yaml`에서 `issue-reporting` 선언을 읽는다.
`schema-version`은 정수 1이고 `route`는 `board`, `none`, `github`, `gitlab` 중 하나다.
외부 경로만 HTTPS 프로젝트 주소인 `tracker`가 필요하다. 미선언은 `undeclared`로
보고한다. 이 경로는 발견한 문제를 보고할 곳만 지정한다. 외부 등록은 개별 승인이 필요하다.

## 개선안 검토

```sh
taskchain-task-manager task improve-guided --interactive
taskchain-task-manager task improve --tracker local --writer taskchain-task-manager --json
```

안내 모드에서 프로젝트가 실제 사용하는 관리 도구와 작성 주체를 선택한다. 빈 입력은
취소다. 이미 선언된 선택은 다시 묻지 않는다. 명령행, 실행 환경의 `TASKCHAIN_TRACKER`와
`TASKCHAIN_WRITER`, 기본값 `unknown` 순으로 적용한다. 작성 주체는 제품을 직접 쓰면
`taskchain-task-manager`, 다른 작성기를 쓰면 `other`다. 외부 도구와 보드 없는 프로젝트는
로컬 카드를 읽지 않는다. 초기화가 별도로 승인되면 기존 `init`으로 선택한 디렉터리를
준비하고 다시 조사한다.

[task-improve](../agent-mesh-flows/task-improve.yaml)와
[task-improve-guided](../agent-mesh-flows/task-improve-guided.yaml)는 대상 저장소에서
해당 실행의 환경 설정으로 동작한다. 두 워크플로우는 일괄 실행해도 조회만 한다.
안내 결과의 `plan`과 일반 결과는 같은 `task-improve/1` 형식이다.

- `items`는 카드별 근거와 조치다. `owner-review`는 담당자 판단에 맡긴다.
- 제품 작성기가 선택된 경우 진행 중이며 미완료 기준이 모두 사람 확인인 독립 구현
  카드에 검토 전환을 제안한다. 사람 전용 카드, 의존성이나 다른 진단이 있는 카드,
  충돌 경로는 자동 적용 후보에서 제외한다. 구현 완료 여부는 별도로 확인한다.
- `batch`는 한 장씩 분리한 [묶음안](batch-check.md)이며 `check`는 같은 스냅샷의 구조
  검사 결과다. 적용할 항목이 없으면 두 필드를 생략한다. 검사를 통과해야 항목에
  `review`가 표시된다. 원본과 변경 후 해시, 대상 경로, 정책과 승인용 `digest`를 확인한다.

### 선택한 카드 한 장 적용

별도 승인을 받은 점유자만 `task improve --apply`에 `--tracker local`과
`--writer taskchain-task-manager`를 명시한다. `--id`에는 승인한 카드 ID,
`--approve`에는 해당 `review.digest`, `--owner`에는 기존 점유자,
`--request-id`에는 새 소문자 16진수 32자 요청 ID를 넣는다. `--token-stdin`으로
점유 토큰 한 개를 비공개 표준 입력으로 보내고 입력을 닫는다.
점유자 이름이 하이픈으로 시작하면 적용과 복구에서 모두 `--owner=-name` 형식을 쓴다. 토큰을 인수나 보고서에
기록하지 않는다. 승인값은 변경 범위를 고정한다. 권한은 호스트와 기존 점유에서 확인한다.

현재 작업 공간에서 제안을 재계산하고 작성기 잠금 안에서 원본, 경로와 정책을 다시
대조한다. 기존 전환 절차로 `doing`에서 `review`로 옮기며 확인란을 보존한다.
이미 적용한 항목은 다시 제안하지 않는다. 거절 또는 결과 전달 실패(종료 3) 시 원래 요청
기록부터 확인한다. 기록된 요청은 제품 최상위 `recover`에 기존 보드의 `--dir`,
같은 `--id`, `--owner`, `--request-id`와 `--from doing --to review --json --token-stdin`을
지정한다. 원래 점유 토큰은 같은 비공개 표준 입력으로만 전달한다. `--token`과 함께 쓸 수 없다.
새 요청으로 재시도하지 않는다.
