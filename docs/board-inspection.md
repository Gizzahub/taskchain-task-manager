# 보드 조사와 진단

저장소 루트에서 실행한다. 스킬과 Agent Mesh 없이도 사용할 수 있다.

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
