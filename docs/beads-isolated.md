# Beads 데이터를 격리 보드로 가져오기

`taskchain-task-manager beads-import --file export.jsonl --out /absolute/new-directory --json`은
[변환 계약](beads-conversion.md)에 맞는 입력을 검증한 뒤 새 디렉터리를 만들고 그 안에
독립 TaskChain 보드를 게시한다. 지정 경로는 존재하지 않아야 하고 상위 디렉터리는 미리
존재해야 한다. 기존 TaskChain 보드와 Git worktree 안에서는 생성하지 않는다. 원본이나
다른 보드에 쓰지 않는다. 출력 경로와 조상에 같은 사용자 권한의 다른 프로세스가 접근하지
않는 환경을 전제로 한다.

신규 디렉터리는 0700이며 원본 `source.jsonl`, 대응표 `manifest.json`과 생성 카드 파일은
0600이다. `manifest.json`은 각 외부 ID, TaskChain ID, 카드 경로·SHA-256, 미변환 필드와
원본 SHA-256을 담는다. 원본 바이트를 검증하고 ID를 예약하며 카드와 의존성 그래프를
제품의 보드 판정기로 확인한다. 검증 완료 전에는 `.tasks-incomplete`에 저장한다.
성공 시 Darwin의 `RENAME_EXCL` 또는 Linux의 `RENAME_NOREPLACE`로 `tasks`를 한 번에
게시한다. 다른 플랫폼은 게시하지 않는다. 기존 `tasks`나 다른 경로는 덮어쓰지 않는다.

중간에 실패하면 생성한 디렉터리와 파일을 삭제하지 않으며 stderr에 해당 경로를 보고한다.
`tasks`가 없는 디렉터리는 완료된 보드가 아니다. 게시 후 stdout 쓰기가 실패하면 실제 게시
여부가 불명확할 수 있으므로 stderr에 표시한 경로를 확인해야 한다. 출력 성공은
`version`, `directory`, `board`, `sourceSha256`, `cards`를 포함한 JSON이다.
정전 시 파일시스템의 영속성이나 서명된 출처는 이 절차로 입증하지 않는다.

`taskchain-task-manager beads-recover-source --dir /absolute/new-directory`는 게시된
보드의 manifest와 `source.jsonl` SHA-256을 대조하고 원본 바이트를 stdout에 출력한다.
입력 오류나 불일치 시 원본을 출력하지 않는다. stdout 쓰기 자체가 실패하면 일부가 이미
전달됐을 수 있다. SHA-256 대조는 우발적 손상 감지이며 두 파일을 함께 변경한 공격자의
변조를 인증하지 않는다. 실제 Beads에 복원하거나 새 작업을 반영하지 않는다.

변환하지 않은 필드, 담당자·claim, 완료 증거와 외부 쓰기의 처분은 별도 계약이 필요하다.
이 격리 보드는 소비자 전환이나 실운영 복구 검증으로 취급하지 않는다.

## 전환 전 읽기 전용 검증

`taskchain-task-manager beads-verify-import --dir /absolute/new-directory --json`은 원본을
[변환 계약](beads-conversion.md)으로 다시 변환하고 원본 SHA-256, 전체 ID 대응·경로·
미변환 필드·카드 해시와 실제 카드 바이트를 대조한다. TaskChain의 읽기 전용 보드
검사로 로컬 ID 예약과 의존성 그래프도 확인한다. import 디렉터리와 보드에는 생성 당시
예상한 파일과 디렉터리만 허용하며 심볼릭 링크, 빠진 카드, 추가 카드·파일, 잠금 및
미완료 전이를 거부한다. 검사 전후의 파일 내용과 루트 식별자를 대조한다.

성공 시 `kind`가 `beads-isolated-import-verification`인 JSON과 원본 해시, 카드 수를
출력한다. `authenticated`와 `cutoverAuthorized`는 항상 false다. 잘못된 인자는 2,
검증 또는 출력 실패는 1이며 검증 실패 시 stdout에 결과를 쓰지 않는다. 이미 보드가
변경된 경우 원본과 일치하지 않아 실패한다.

이 명령은 잠금을 획득하지 않으므로 호출자는 검사 동안 writer를 중지해야 한다.
전후 일치 검사만으로 동시 변경과 원상복구를 모두 탐지하거나 원본과 manifest를 함께
바꾸는 공격자를 인증할 수 없다. 성공은 읽은 자료의 일치만 확인하며 claim·실행 권한,
이력의 진위, 실제 복구 또는 소비자 전환을 보장하지 않는다.
