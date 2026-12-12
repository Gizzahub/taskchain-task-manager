# Beads JSONL 읽기 전용 인벤토리

`taskchain-task-manager beads-inventory --file export.jsonl --json`은 명시한
Beads JSONL 파일을 읽고 각 줄의 JSON 객체를 입력 순서로 보고한다. 보드, ID 원장,
claim 또는 원본 파일에 쓰지 않는다. 각 `record`는 알려지지 않은 필드, 숫자와
중첩 데이터를 JSON 값으로 보존한다. 출력은 원본 바이트 백업이 아니며 공백과
문자열 이스케이프 표기는 달라질 수 있다.

출력 `version`은 1, `kind`는 `beads-jsonl-inventory`다. `entries`는 원본 줄
번호, 유효한 문자열인 경우 `externalId`, 전체 `record`, `findings`를 담는다.
모든 항목의 `mapping_required`는 아직 ID 대응과 필드 이관 계약이 없다는 뜻이다.
상태와 의존성 필드가 있으면 각각 `status_mapping_unresolved`,
`dependency_mapping_unresolved`를 보고한다. `assignee_not_claim`은 Beads 담당자를
TaskChain claim으로 해석하지 않았다는 뜻이다. 빈 ID나 비문자열 ID는
`missing_or_invalid_id`, 같은 ID의 모든 항목에는 `duplicate_id`를 보고한다.
원본 필드는 수정하거나 누락하지 않는다. `importReady`는 항상 false다. 이 결과는
가져오기, 무손실 변환, 복구 가능성, 실행 권한 또는 이관 승인을 의미하지 않는다.

입력은 UTF-8 JSONL이며 각 줄은 단일 JSON 객체다. 빈 줄, 잘못된 JSON, 중복 객체
키, UTF-8 오류, 짝이 없는 UTF-16 surrogate 이스케이프, 128단계를 넘는 중첩은
실패한다. 전체 입력은 64 MiB, 한 줄은 줄 구분자 LF 또는 CRLF를 제외하고 4 MiB가
상한이다. JSON 표준의 공백 외 문자를 줄 앞뒤에서 제거하지 않는다. 읽기와 검증이 완료되기 전에 오류가 나면 stdout에 결과를 쓰지
않고 stderr에 원인과 종료 상태 1을 반환한다. 잘못된 CLI 인자는 2다. 출력 오류는
1이며 이미 쓰인 stdout이 있을 수 있다. 빈 파일은 빈 인벤토리다.

상태, 의존성 유형, 완료 이력, 소유권과 임의 필드의 실제 이관에는 별도 매핑
계약과 대상 확인이 필요하다. 입력 자체의 백업과 민감 데이터의 보관은 호출자의
책임이다.
