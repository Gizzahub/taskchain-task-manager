# 묶음안 검사

`task batch-check`는 카드 묶음안을 현재 보드와 대조해 구조 위반을 모두 표시합니다. 보드와 입력 파일을
바꾸지 않고, 카드 안의 명령이나 모델을 실행하지 않습니다.

```bash
taskchain-task-manager task batch-check proposal.json --json
```

| 종료 코드 | 뜻 |
|---|---|
| 0 | 위반이 없습니다. |
| 1 | 구조 위반이 있으면 stdout에 결과를 씁니다. stdout 쓰기에 실패하면 stderr에 오류를 씁니다. |
| 2 | 인자, 파일 형식 또는 보드 읽기가 잘못돼 검사하지 못했습니다. 이유는 stderr에 씁니다. |

`TASKS_DIR`의 `tasks`, `./tasks`, `tasks/`는 같은 보드를 가리킵니다. 상위 경로를 가리키는
`..`은 허용하지 않습니다. 보드 경로나 카드 후보가 심볼릭 링크이면 검사를 중단합니다. 일반 파일인 `README.md`, `INDEX.md`,
`TEMPLATE.md`는 카드에서 제외하며 내용을 읽지 않습니다.

## 입력

```json
{
  "schema": "task-batch-proposal/1",
  "cards": [
    {"id": "TASK-1", "repository": "app", "target": "develop"},
    {"id": "TASK-2", "repository": "app", "target": "develop"},
    {"id": "TASK-3", "repository": "app", "target": "develop"}
  ],
  "units": [
    {
      "label": "receipt",
      "cards": ["TASK-1", "TASK-2"],
      "acceptance": "새로고침 뒤에도 영수증이 다시 열린다.",
      "evidence": [
        {"card": "TASK-1", "quote": "영수증을 저장한다"},
        {"card": "TASK-2", "quote": "저장된 영수증을 연다"}
      ]
    }
  ],
  "unresolved": [{"card": "TASK-3", "reason": "삭제 범위 결정이 필요하다."}],
  "residual": [
    {
      "id": "TASK-4", "repository": "app", "target": "develop",
      "criteria": [
        {"index": 1, "state": "satisfied"},
        {"index": 2, "state": "assigned", "to": "export-errors"},
        {"index": 3, "state": "linked", "to": "TASK-2"}
      ]
    }
  ],
  "newCards": [{"label": "export-errors", "acceptance": "내보내기 실패 이유를 표시한다."}]
}
```

- `units`와 그 안의 `cards`는 실행 순서입니다. 카드마다 `permission`과 `recovery`도 적을 수 있습니다.
- 묶지 않는 카드는 `excluded` 또는 `unresolved`에 이유와 함께 적습니다. 찾을 수 없거나 여러 카드가 쓰는
  ID는 `unresolved`에만 둘 수 있습니다.
- `TASK-1`과 `TASK-001`은 같은 ID입니다. 선행 조건은 카드 ID를 먼저 찾고, 없으면 파일명 전체와
  대조합니다. 파일명의 접두사만 같은 카드는 선행 조건을 충족하지 않습니다.
- 실행할 카드의 `depends-on`과 `dependencies`에는 비어 있지 않은 문자열 또는 그런 문자열의 목록을
  쓸 수 있습니다. 빈 목록과 `null`은 선행 조건이 없다는 뜻입니다.
- `index`는 카드 본문에 나온 완료 기준의 순서이며 1부터 셉니다.
- `cards`와 `residual` 중 하나는 필요합니다. 파일은 1 MiB까지 읽습니다. 모르는 필드, 중복 필드와
  `null`은 거부합니다.

## 결과

`--json` 출력의 최상위 `outputVersion`은 결과 형식의 버전이며 현재 값은 `1`입니다.
입력의 `schema`와 별도로 관리합니다.

`violations`는 `code`, `subject`, `message`의 목록입니다. 코드는 다음과 같습니다.

| 대상 | 코드 |
|---|---|
| 카드 | `card-unknown`, `card-ambiguous`, `card-duplicate`, `card-unplaced`, `card-placed-twice`, `card-undeclared`, `card-closed`, `card-blocked`, `reason-missing` |
| 순서 | `dependency-invalid`, `dependency-unknown`, `dependency-ambiguous`, `dependency-unscheduled`, `dependency-order`, `dependency-cycle` |
| 묶음과 새 카드 | `label-missing`, `label-duplicate`, `unit-empty`, `new-card-empty`, `boundary-missing`, `boundary-mixed`, `acceptance-missing`, `evidence-missing`, `evidence-foreign`, `evidence-empty`, `evidence-not-found` |
| 남은 기준 | `criteria-none`, `criterion-unknown`, `criterion-unplaced`, `criterion-placed-twice`, `criterion-target` |

`valid`가 `true`여도 묶음이 옳다는 뜻은 아닙니다. `reviewUnits`에는 카드가 둘 이상인 묶음(`unit`), 모든 새
카드(`newCard`), 모든 `linked`와 `satisfied` 기준이 나옵니다. 제안을 만들지 않은 검토자가 각 항목의 뜻을
확인해야 합니다. 저장소와 권한 값은 제안에 적힌 값끼리만 비교합니다.

카드가 바뀌면 이전 결과를 쓰지 말고, 실행하거나 등록하기 직전에 다시 검사합니다.
