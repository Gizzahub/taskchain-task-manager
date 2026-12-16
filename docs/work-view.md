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

## 판정 순서

1. 완료·보관 카드와 계획·이슈 등은 작업 목록에서 제외한다. `suspended/`와
   `suspend/`는 작업 보기에서 일시 중지로 표시한다. 기존 열의 별칭 처리는 유지한다.
   `blocked/`는 차단 사유와 해제 조건을 표시한다. 두 상태는 성공 관측으로 풀리지 않는다.
2. 기존 보드의 의존성 판정을 사용한다. 열린 선행 작업은 `waiting`, 찾지 못한 참조는
   `unknown`이다. 후속 카드의 위치는 유지한다.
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
이 CLI는 원격 결과를 수집하지 않는다. 로컬 파일은 다른 장비에 자동 복제되지 않는다.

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
