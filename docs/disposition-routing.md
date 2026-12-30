# 큐의 실행 경로 분류

## 새 작업 접수

제품 작성기로 등록할 때 [남은 행동 분류표](../skills/task-manager-intake/references/classification.md)를
따릅니다. 예를 들어 관측 도구를 구현하는 작업은 다음처럼 등록합니다.

```sh
taskchain-task-manager task new task --title "Build latency monitor" --next-action work --json
```

`--next-action work`는 구현·조사·수정에 사용합니다. `--agent human`과 함께 쓸 수 없습니다.
사람이 결과만 확인한다면 기존 작업의 완료 기준에 `verify: human`을 둡니다.
`monitor`, `drill`, `human`, `verification`, `decision`, `wait`는 카드 종류와 관계없이
ID 예약 전에 종료 코드 2로 거절하고 표준 오류로 담당 경로를 안내합니다.
외부 도구에 전송하거나 관측·훈련을 시작하지 않습니다. 분류값은 카드에 저장하지 않습니다.

스킬은 접수할 때 분류값을 전달합니다. 기존 CLI 호출에서 옵션을 생략하면 기존 동작을
유지합니다. 제목으로 분류하지 않으며 이 옵션은 다른 작성기나 기존 카드의 승격에 적용되지 않습니다.

## 준비된 카드의 실행 경로

`queue`는 준비된 작업 카드와 P0 issue를 읽어 실행 경로를 표시합니다. 카드를
이동·완료 처리하거나 카드 본문의 명령을 실행하지 않습니다. 반환된 경로와
`needsHuman`은 서로 다른 질문에 답합니다. 경로는 어떤 종류의 후속 처리인지,
`needsHuman`은 에이전트가 직접 실행할 수 있는지 나타냅니다.

| `execution-mode` | `needs-human` | `allowed-paths` | 큐에서의 의미 |
|---|---|---|---|
| `implementation` | `false` 또는 `true` | 비어 있지 않은 정확한 상대 경로 목록 | 범위가 선언된 구현. `true`이면 사람 전용 |
| `implementation` | `false` 또는 `true` | 생략 또는 빈 목록 | 실행 범위 확인이 필요한 카드. `needsScope`에만 표시 |
| `external` | `true` | 선언하지 않음 | 저장소 밖의 후속 조치를 사람에게 전달 |
| `decision` | `true` | 선언하지 않음 | 사람이 선택해야 하는 결정을 전달 |

`execution-mode`를 생략하면 `implementation`입니다. `needs-human: true`만으로
카드를 `external`이나 `decision`으로 추정하지 않습니다. 기존 보드에서 구현 카드에 `agent: human` 또는 `exec-tier: human`을 지정하면
`needs-human`이 없거나 false여도 사람 전용으로 취급합니다. 다른 담당자를
지정해도 `needs-human: true`를 해제하지 않습니다. 외부 조치와 결정에는 여전히
명시적인 `needs-human: true`가 필요합니다. 이 분류는 카드 원문을 바꾸지 않습니다.
`exec-tier: human`은 기존 카드의 읽기 호환 표기입니다. 새 카드에는 사람 담당을
`agent: human`으로 지정합니다. 완료 기준의 `verify: human`은 결과를 확인하는
사람을 가리키며 구현 담당자를 바꾸지 않습니다.

다음은 저장소 밖의
조치가 필요한 카드의 frontmatter 예입니다.

```yaml
---
id: TASK-17
title: 외부 서비스 확인
execution-mode: external
needs-human: true
---
```

실행할 구현 카드는 `allowed-paths`에 정확한 저장소 상대 경로를 하나 이상 선언합니다.
경로가 없는 구현 후보는 `needsScope`에 `id`와 `path`만 경로순으로 표시합니다.
여기서 `path`는 카드의 위치입니다. 수정 권한을 부여하지 않습니다.
이 후보들은 두 실행 목록과 건수에서 모두 빠지며, 다른 후보의 처리는 계속됩니다.
범위 확인 대상이 없으면 `needsScope` 필드를 생략합니다. 실행 목록이 비었더라도
범위 확인 대상이 남아 있다면 전체 완료로 판단하지 않습니다.
`tasks/` 보드 내부, 절대 경로, 부모 탐색, glob은 구현 범위로 허용하지 않습니다.
플랫폼에 따라 의미가 달라지는 Windows 드라이브 표기(`C:/...`)와 역슬래시,
공백·제어 문자도 거부합니다.
이 검사는 경로 문자열의 범위만 검사하며 대상 파일의 존재나 심볼릭 링크를
검증하지 않습니다.
`external`·`decision` 카드에 가짜 경로를 선언하거나 빈 목록을 넣는 것도
거부합니다. `execution-mode`·`allowed-paths`의 잘못된 형식은 공통 카드 파서가
거부합니다. 허용되지 않는 경로나 외부·결정 카드의 잘못된 선언은 여전히
`queue`가 전체 결과를 거부합니다.

`queue --dir BOARD --json`의 각 `runnable` 항목에는 기존 `needsHuman`과 함께
`executionMode`, `allowedPaths`가 출력됩니다. `allowedPaths`는 선언이 없는
외부·결정 카드에서도 빈 배열입니다. `agentRunnable`에는 `needsHuman: false`인
적격 구현 카드만 들어갑니다. P0 issue는 별도 경로로 관찰되며 P1 issue를
자동 승격하지 않습니다. issue의 활성 상태는 `todo`, `open`, `pending`,
`in-progress`/`in_progress`/`doing`, `review`, `blocked`로 한정합니다.
`done`, `superseded`, `cancelled` 및 알 수 없는 상태는 큐에 올리지 않습니다.
`ready`와 claim의 기존 작업 선택 의미는 유지됩니다.

읽기 전용 분류는 종료 상태를 결정하거나 외부 작업이 실제 수행됐음을 증명하지
않습니다. 큐의 우선순위와 서로 다른 경로 사이의 한 항목 자동 선택도 이 명령의
계약이 아닙니다.

## 이슈 승격

`task promote`와 `task promote issues`는 새 구현 카드를 만들기 전에 원본의 실행 경로를
확인합니다. 사람 전담, 외부 조치, 결정 또는 잘못된 `needs-human` 값이 있는 이슈는 건너뛰고
사유를 표시합니다. 해당 이슈의 원문과 연결을 보존하고 ID를 예약하지 않습니다.
`task issue-promote`도 자동 선택에서 이를 제외하며 명시적으로 지정하면 거절합니다.
결과를 사람이 검증하는 일반 구현은 승격할 수 있습니다. 잘못된 YAML 형식의
`needs-human`은 `task diagnose`에서 `invalid-frontmatter`로 보고합니다.

승격 후보의 프런트매터에 닫는 구분자(`---`)가 없으면 `task promote issues`는
일괄 승격을 중단합니다. 이때 앞서 읽은 정상 이슈도 ID를 예약하거나 카드를 만들지
않으며 원본에 `promoted-to`를 쓰지 않습니다. `--dry-run`에서도 같은 오류를
보고합니다. 오류에 표시된 파일의 구분자를 고친 뒤 다시 실행하세요.
