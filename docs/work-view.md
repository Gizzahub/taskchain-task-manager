# 대기와 재개할 작업 찾기

`taskchain-task-manager task board`는 보드 앞에 재개 후보, 대기, 중지,
확인이 필요한 항목과 해제 조건이 있는 차단 항목을 표시한다. 업무 단계별 열은
그 아래에 유지한다. `task board --work`는 열린 작업 전체를 같은 기준으로
보여준다. 두 보기 모두 재개 후보가 먼저 나온다.

- 기존 `task board --json`은 원래의 열과 계획을 반환한다.
- `task board --work --json`은 `outputVersion: 1`과 `work` 배열을 반환한다.
  각 항목에 `id`, `path`, `title`, 업무 단계 `phase`와 조회 결과 `state`가 있다.
  선택 정보는 `reason`, `subject`, `owner`, `condition`, `next`, `observedAt`, `detail`이다.
- 조회는 카드와 관측을 읽기만 한다. 명령을 실행하거나 작업을 점유하지 않는다.
  `ready-to-resume`은 재개 직전 검토 대상이다. 실행자는 현재 권한, 작업 소유자,
  실제 후보와 대상, 필수 검사와 이미 처리한 요청을 다시 확인해야 한다.

## 할 일의 담당과 확인 조건 읽기

`task board --work`에서 `todo`는 업무 단계다. 자동 실행 가능 여부는 같은 보드의
`queue` 결과와 대조한다. 텍스트와 JSON의 `detail`은 다음 두 경우를 구분한다.

- `todo`에서 외부 처리(`execution-mode: external`), 결정 대기(`decision`),
  사람 담당을 구분한다. 외부 처리나 결정 대기와 `needs-human: true`가 함께 있으면
  구체적인 실행 방식을 표시한다. 표시된 사유로 담당자가 바뀌지는 않는다.
- `todo`와 `review`에서 남은 기준이 모두 사람 확인이면 건수를 표시한다.
  예를 들어 검토 단계에서 한 건이 남으면 `outstanding human checks: 1`로 나타난다.
  구현 담당과 확인 담당은 다를 수 있다. 자동 검사 기준도 남아 있으면 건수를 표시하지 않는다.

선행 작업 등으로 대기 중이면 기존 대기 사유가 우선한다. 설명이 비어 있어도 실행 권한이나
완료가 확인된 것은 아니다. 조회는 현재 체크아웃의 보드를 읽으므로 통합 브랜치와 다르면
카드 경로와 커밋을 먼저 대조한다.

## 세션에서 다시 확인하기

저장소 루트에서 `taskchain-task-manager task work session`을 실행하면
재개 후보, 차단, 확인 필요, 대기, 일시 중지 순으로 건수와 각 상태의 숫자형
TASK ID를 최대 세 개씩 한 줄로 표시한다. 해당 작업이 없으면 출력하지 않는다.
제목과 다음 행동 등은 `task work session --json`의 `work` 배열에서 확인한다.
JSON에는 비차단 관찰이나 관찰 오류가 있는 항목도 포함된다.
세션 시작 훅에는 요약만 전달한다.

### 세션 결과가 비어 있을 때

`{"outputVersion":1,"work":[]}`는 이번 조회에서 세션에 표시할 항목이 없다는 뜻이다.
예를 들어 의존성이 없고 별도 관찰도 없는 `todo` 카드 한 장은 세션에서 빠지지만
`taskchain-task-manager task board --work --json`에는 나온다.

1. 프로젝트가 지정한 보드와 작성 주체를 확인한다. `taskchain-task-manager task discover --tracker unknown --json`의
   `coverage: not-scanned`는 카드 조회 전 상태다. [보드 조사](board-inspection.md)를 따른다.
2. 로컬 보드를 쓰는 경우 `TASKS_DIR`(기본 `tasks`)과 저장소 루트를 확인한 뒤
   `taskchain-task-manager task board --work --json`으로 열린 카드를 조회한다.
   보드 경로가 없을 때도 목록은 비어 있다. 외부 보드는 해당 도구에서 확인한다.
3. 카드에 연결하지 않은 CI 요청은 세션에 나타나지 않는다. 예를 들어 DVA 검사를
   제출했다면 `dva ci queue show <요청 ID>`에서 저장소, 커밋, 프로필과 현재 상태를
   확인한다. 요청이 대기 중이면 기존 ID를 유지하고 해당 결과가 필요한 작업만 기다린다.

버전 2의 DVA 요청은 저장된 관측을 버리고 로컬 큐와 로컬 Git 참조를 다시 확인한다.
Git과 DVA 조회가 공유하는 1.2초 안에 확인하지 못한 요청은 `unknown`으로 남는다.
버전 1은 제공자가 게시한 유효한 관측을 읽는다. 의존성과 수동 중지 결정은 그대로
적용한다. 이 조회는 관측 파일과 카드를 변경하지 않으며 원격 참조 갱신, 큐 접수,
작업 재개나 통합도 수행하지 않는다. 기본 보드는 마지막으로 저장한 관측을 유지한다.

## 목록에서 카드가 보이지 않을 때

예를 들어 `ISSUE-42`가 보이지 않아도 `TASK-42`의 완료 기록으로 대신할 수 없다.
같은 보드에서 전체 ID로 원본을 찾고, 이동하거나 삭제됐다면 대상 버전의 변경 이력에서
직전 카드와 후속 조치를 대조한다. 목록에서 사라졌다는 사실만으로 완료를 판정하지 않는다.

보드와 제품이 다른 저장소라면 프로젝트가 지정한 위치에서 각각의 기준 버전을 확인한다.
보드 문서를 정리한 커밋과 제품 동작을 검증한 실행 기록은 별개다.
카드 자체의 완료 기준을 검사하는 `task preflight`는 선행 작업의 종결 여부를 판정하지 않는다.
대기 원인은 아래 판정 순서에 따라 작업 보기의 `state`, `reason`, `subject`로 확인한다.

## 판정 순서

1. 완료·보관 카드와 계획·이슈 등은 작업 목록에서 제외한다. `suspended/`와
   `suspend/`는 작업 보기에서 일시 중지로 표시한다. 기존 열의 별칭 처리는 유지한다.
   `blocked/`는 차단 사유와 해제 조건을 표시한다. 두 상태는 성공 관측으로 풀리지 않는다.
   차단 카드에서 사유나 해제 조건이 비어 있으면 텍스트와 JSON의 `detail`에
   누락된 필드 이름이 나온다. 예를 들어 `missing blocker fields: unblock-condition`이면
   카드 본문에서 해제 조건을 확인한다. 조회는 카드나 상태를 바꾸지 않는다.
2. 기존 보드의 의존성 판정을 사용한다. 열린 선행 작업은 `waiting`, 찾지 못한 참조는
   `unknown`이다. 후속 카드의 위치는 유지한다.
   남은 선행 작업이 하나이고 참조가 보이는 카드의 전체 ID와 명확하게 일치하면
   그 카드의 차단 상태나 외부 처리·결정 대기·사람 담당 여부를 후속 카드의 `detail`에 표시한다.
   예를 들어 `subject`가 `TASK-2`이고 그 카드가 차단됐다면 `TASK-2`의 해제 조건을 확인한다.
   여러 선행 작업이 남았거나 참조가 모호하면 원래 참조를 대조한다. 대기 사유를 재귀적으로 추적하지 않는다.
3. 별도 대기 기록이 없으면 `todo`, `doing`, `review`는 카드 단계 그대로다.
   이는 실행 중인 프로세스나 성공을 보증하지 않는다.
4. `doing` 또는 `review`에 연결된 대기 기록이 있으면 아래 규칙을 적용한다.
   관측 누락, 식별자 불일치, 만료, 미래 관측, 판정할 수 없는 결과는 `unknown`이다.

## 선택 입력

호출자가 현재 대기 의도와 대사한 결과를 한 문서로 묶어 보드의
`.ce/work-view.yaml`에 원자적으로 게시한다. 기본 위치는
`tasks/.ce/work-view.yaml`이며 `TASKS_DIR`을 따른다. 저장소 루트
`.ce/task-runtime.yaml`의 `repository-id`와 일치해야 한다. 그 파일 없이
사용할 때는 호출자가 확인한 저장소 ID를 `TASKCHAIN_WORK_REPOSITORY`로 제공한다.
보드 조회는 원격 결과를 수집하지 않는다. 로컬 파일은 다른 장비에 자동 복제되지 않는다.

다음은 합성 예시다. `digest`는 카드 원본 바이트의 소문자 SHA-256으로 교체한다.

```yaml
version: 1
repository: sample
waits:
  - card: TASK-012
    path: tasks/doing/012-build.md
    digest: "<card-sha256>"
    owner: build-team
    reason: ci
    condition: candidate checks pass
    next: review the integration candidate
    key:
      source: example/build
      run: "87"
      attempt: 2
      candidate: rev-a
      target: rev-b
    observation:
      key: {source: example/build, run: "87", attempt: 2, candidate: rev-a, target: rev-b}
      observed: 2026-01-01T12:00:00Z
      expires: 2026-01-01T12:10:00Z
      result: pending
```

한 카드에 현재 의도 한 건만 둔다. 여러 검사 결과는 제공자가 모두 대조해 하나의
조건으로 게시한다. `key`는 출처·실행 ID·양의 시도 번호·불변 후보·불변 대상을
모두 포함한다. 관측에 같은 키를 명시하고 현재 시각이 관측 시각 이상, 만료 시각
미만일 때만 `pending`은 대기, `satisfied`는 재개 가능, `failed`는 차단으로 표시한다.
기록의 현재성은 제공자가 책임진다. 재시도 시 키를 교체하고, 이벤트 유실이나
순서 역전 시 원본을 재조회한다. 대사할 수 없으면 의도를 유지하고 관측을 비운다.
카드가 종결되면 해당 기록을 목록에서 제외한다.

중복된 의도, 대상 카드 부재, 다른 저장소, 잘못된 형식은 진단과 함께 거부한다.
입력은 1 MiB 이하 일반 파일 하나다. 별도 보관할 실행 이력과 비밀값을 넣지 않는다.
신뢰하는 제공자의 관측만 사용한다. 이 파일은 승인 영수증이 아니다.

## DVA 큐의 기존 요청 연결

`task work`는 로컬 DVA 비동기 큐에 이미 등록한 요청을 관측한다. 등록과 갱신은
명시적인 호출이다. 큐 제출, 원격 Git 조회, 카드 이동, 자동 실행과 백그라운드
예약은 수행하지 않는다. 기본 보드는 DVA가 설치되지 않은 환경에서도 읽을 수 있다.

1. 호출자가 현재 후보와 대상의 전체 커밋을 고정해 접수한 뒤 반환된 요청 ID를
   `track-dva`에 전달한다. 저장소 루트에서 실행하고 후보와 대상에는 로컬 브랜치나
   원격 추적 브랜치의 전체 ref 이름을 준다. 원격 추적 브랜치는 호출자가 먼저
   최신화한다. 이 예시의 값은 모두 합성 데이터다.

   ```sh
   taskchain-task-manager task work track-dva \
     --card TASK-012 --request 20260101T123456Z-0123abcd --profile commit \
     --head-ref refs/heads/feature --base-ref refs/remotes/origin/develop \
     --owner build-team --next "검사 결과와 통합 조건 검토"
   ```

2. 관측을 저장하려면 호출자가 `taskchain-task-manager task work refresh`를
   실행하면 기록된 모든 요청을 다시 조회한다. `--card TASK-012`로 범위를 줄일 수 있다.
   이벤트의 결과는 입력으로 받지 않는다. `task board`는 마지막 관측만 읽는다.
3. 새 요청으로 바꿀 때는 등록 시 `--replace 이전요청ID`를 추가한다. 동일한 요청을
   다시 등록해도 카드 내용, 최초 후보와 대상이나 시도 번호를 초기화하지 않는다.
   대기 종료 후에는 `taskchain-task-manager task work forget --card TASK-012 --request 20260101T123456Z-0123abcd`로
   일치하는 로컬 연결만 지운다. 큐 요청과 실행 증거는 DVA에 남는다.

### 입력과 실패 처리

- 이 제공자가 관리하는 파일은 같은 위치의 `version: 2`, `provider: dva/queue` 문서다.
  각 항목의 `dva`에 `head`, `base` ref와 `profile`을 보존한다. 외부 관리용 버전 1
  문서는 덮어쓰지 않는다. 각 파일 교체 직전에 Git 추적 여부를 다시 확인하고 추적 중이면
  중단한다. Git 인덱스 자체는 잠그지 않는다. 로컬 관측 파일은 버전 관리에서
  제외한다. 버전 1 전용 도구와 같은 파일을 함께 관리하지 않는다.
- 저장소 최상위 프로필의 명시적 head와 base가 있는 DVA 요청을 지원한다.
  `dva ci queue show`의 저장소 공통 디렉터리, ID, 프로필과 커밋을 대조한다.
  대기·실행 중에는 완료된 시도 수에 1을 더한다. 종료 시 `dva ci queue result`의
  검증된 결과와 요청의 binding, 시도 번호와 영수증 ID가 일치해야 한다.
  다른 저장소나 하위 프로젝트, base 생략, 합류 결과 등 확인할 수 없는 경우는
  재개 근거로 쓰지 않는다.
- 갱신 대상의 관측을 먼저 비우고 조건을 원자적으로 저장한 뒤 다시 조회한다.
  조회 실패나 대상 변경 시 오류를 반환하고 해당 관측을 비워 둔다. 여러 요청을
  갱신하다 일부가 실패해도 확인한 다른 항목의 결과는 반영한다. 동시 쓰기는
  거절한다. 관측은 조회 시작부터 5분간 유효하며 각 갱신의 전체 조회 예산은 1분이다.
  갱신 사이에 바뀐 원격 상태는 즉시 반영되지 않는다. 실행 전에는 현재 원본을
  다시 확인해야 한다.

## 비차단 DVA 관찰

`task work track-dva`는 기본적으로 업무가 검사를 기다리는 차단 조건을 기록한다.
선택 검사는 같은 인자에 `--mode non-blocking`을 지정하면 별도 로컬 관찰로 기록한다.
한 업무에 여러 요청을 연결할 수 있으며 관찰은 업무 상태나 재개 가능성을 바꾸지 않는다.
등록과 세션 조회는 비차단 관찰의 DVA 공급자를 호출하지 않는다.

`task work refresh --mode non-blocking --card TASK-001 --request 20260101T123456Z-0123abcd`는
지정 관찰의 최신 결과를 명시적으로 조회한다. `--request`를 생략하면 해당 업무의 관찰을
모두 조회한다. `forget --mode non-blocking`은 지정된 업무·요청만 제거한다. 새 요청으로
바꿀 때는 `track-dva --mode non-blocking --replace <이전 요청 ID>`를 사용한다.
조회 실패나 만료된 결과는 `unknown`이며 관찰 파일은 추적되지 않는 로컬
`tasks/.ce/work-observations.yaml`이다. DVA 요청을 생성하거나 취소하지 않는다.

관찰 결과에는 마지막 확인 시각과 만료 시각을 표시한다. 확인 전, 만료, 조회 실패는
서로 다른 사유로 표시하며 조회 실패에는 공급자의 상세 오류를 저장하지 않는다.
비차단 관찰 파일을 읽을 수 없어도 업무의 기존 상태는 그대로 표시하고 관찰 오류를 별도로 알린다.
