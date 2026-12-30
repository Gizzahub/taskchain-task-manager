# 카드 목록과 추천 결과 구분하기

로컬 보드에서 카드가 빠져 보이면 먼저 목록의 분류와 상태를 따로 확인한다.

```sh
taskchain-task-manager task list --summary --json
taskchain-task-manager task list --category todo --status pending --json
```

첫 명령은 전체 수와 상태·우선순위·분류별 건수를 보여 준다. 두 번째 명령은
두 조건을 모두 만족하는 카드를 보여 준다. 분류는 보드 아래 첫 디렉터리다.
예를 들어 `tasks/api/todo/` 아래의 대기 카드는 분류가 `api`이고 상태는
`pending`이다. 모든 분류의 대기 카드를 찾으려면 `--category todo`를 뺀다.

추천 순서로 최대 다섯 건을 보려면 `taskchain-task-manager task recommend --limit 5`를 쓴다.
추천 후보 수로 전체 카드 수나 실행 가능한 작업 수를 판단할 수 없다.
`task list`에는 `--limit`이 없으며 `--summary`는 개별 행 대신 집계를 반환한다.
