# Beads JSONL을 TaskChain 내보내기 묶음으로 변환

`taskchain-task-manager beads-convert --file export.jsonl --json`은 Beads JSONL을
읽고 새 보드를 만들기 위한 JSON 묶음을 stdout에 출력한다. 이 명령은 파일이나 보드에
쓰지 않는다. 출력은 기존 보드에 적용하는 명령이 아니며 적용·writer 전환·복구 가능성의
승인을 뜻하지 않는다. JSON 필드 `sourceBase64`는 원본 파일 바이트 전체의 base64이고,
`sourceSha256`은 그 바이트의 SHA-256이다. 민감한 원본과 출력의 보관은 호출자가 맡는다.

`cards`에는 `externalId`, `taskId`, `path`, `content`, `unmappedFields`가 있다.
외부 ID의 UTF-8 문자열을 바이트 순으로 정렬하고 `TASK-1`부터 번호를 부여한다.
이 대응은 이 입력에만 유효하며 다른 보드의 ID 예약이나 병합을 수행하지 않는다.
내용은 TaskChain의 YAML frontmatter 형식으로 생성하고 제품 카드 파서로 재검증한다.
출력 카드 순서와 ID는 입력 줄 순서와 무관하다. 원본 바이트와 해시는 줄 순서에 따라
달라진다.

- `open`은 `todo/`의 `pending`, `closed`는 `done/`의 `done`이다. 다른 상태는 거부한다.
  이 표현은 Beads 이력을 TaskChain의 실행 증거 또는 완료 검증으로 바꾸지 않는다.
- `title`과 선택적 `description`은 카드 내용으로 옮긴다. title은 빈 값이나 줄바꿈을
  포함한 제어 문자를 허용하지 않는다.
- `dependencies`의 각 객체는 현재 issue의 `issue_id`, 보드 내 선행 issue의
  `depends_on_id`, `type: blocks`를 요구한다. 이를 TaskChain `depends-on`으로 바꾼다.
  누락 대상, 자기참조, 중복, 순환, 다른 관계 유형은 모두 거부한다.
- 다른 원본 필드는 원본 바이트에 남고 `unmappedFields`에 이름을 출력한다. 의존성
  객체의 추가 필드는 `dependencies.<이름>`으로 표시한다. 특히 `assignee`와 `owner`는
  claim이나 실행 권한을 만들지 않으며, priority·issue_type·시각·댓글 등의 제품 동작도
  재현하지 않는다. 이를 확인하기 전 이 묶음을 완전한 이관으로 간주하면 안 된다.

`_type`을 가진 메모리 등 별도 유형의 레코드는 거부한다. ID는 비어 있거나 중복될 수 없다. 입력은 [Beads 인벤토리](beads-inventory.md)의
JSONL 검증 및 64 MiB 총 입력·4 MiB 줄 한도를 따른다. 이 변환은 최대 5,000개 항목과
50,000개 의존성을 허용한다. 전체 입력을 검증하고 변환한 뒤 결과를 출력한다. 입력이나
변환 오류는 stderr와 종료 상태 1을 반환하며 stdout에 일부 결과를 쓰지 않는다. 잘못된
CLI 인자는 2다. 출력 오류 시에는 일부 stdout이 이미 쓰였을 수 있다.
