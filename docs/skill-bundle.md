# Task Manager 스킬 설치와 버전 전환

Git과 프로젝트의 Go 도구 체계가 있는 제품 저장소 루트에서 실행한다.
클라이언트가 탐색하는 기존 디렉터리를 명시한다. 작업 트리의 미커밋 파일은 배포하지 않는다.
별도 CLI 설치 없이 저장소의 cmd/skill-bundle을 실행한다.

## 대상 확인

신뢰하는 커밋을 선택한다. 기본 동작은 읽기 전용이며 대상 커밋, 변경 경로와 번들 수를 표시한다.
최초 설치에는 -from을 생략한다. 이전 설치본의 버전이 알려져 있으면 해당 커밋을 -from에 지정한다.
이 값은 사용자가 제시한 비교 기준이며 파일만으로 설치 시점의 커밋을 추정하지 않는다.

```sh
set -eu
dest=${CLIENT_SKILLS_DIR:?existing skill directory required}
target=$(git rev-parse --verify HEAD)
go run ./cmd/skill-bundle -dir "$dest" -to "$target"
```

최초 설치는 같은 명령에 -apply를 추가한다. 갱신할 때는 기존 설치 기준과 대상의 전체 커밋 ID를 기록한다.
아래 예시는 기존 설치본을 교체하고 결과를 다시 대조한다.

```sh
set -eu
dest=${CLIENT_SKILLS_DIR:?existing skill directory required}
base=${INSTALLED_REV:?previous commit required}
target=$(git rev-parse --verify HEAD)
go run ./cmd/skill-bundle -dir "$dest" -from "$base" -to "$target"
go run ./cmd/skill-bundle -dir "$dest" -from "$base" -to "$target" -apply
go run ./cmd/skill-bundle -dir "$dest" -to "$target"
```

## 보호 및 복구

- 대상과 이미 같은 번들은 건너뛴다. 그 외에는 이전 파일과 이름·내용이 모두 일치해야 한다.
  로컬 추가 파일, 링크, 누락, 빈 디렉터리, 번들 전체 삭제는 거절한다. 다른 제품의 폴더는 건드리지 않는다.
- 같은 상위 디렉터리의 잠금과 임시 경로를 사용한다. 상위 경로가 쓰기 가능하고 같은 파일시스템에 있어야 한다.
  실행 중에는 다른 편집과 클라이언트 재탐색을 멈춘다. 교체는 번들별로 진행하므로 전체가 한 번에 바뀌지는 않는다.
- 교체 오류 시 이미 이동한 내용이 그대로인 경우에만 역순 복구한다. 기존 번들은 출력한 경로의 old 아래에 보존된다.
  강제 종료 후에는 잠금과 이전 파일을 보존하고 실행 주체와 실제 경로를 확인한다. 중단된 작업을 자동으로 덮어쓰지 않는다.
- 같은 번들 구성을 이전 버전으로 되돌리려면 갱신 예시에서 두 커밋을 맞바꿔 미리보기 후 적용한다.
  번들 자체가 추가됐다면 이전 버전으로의 묵시적 삭제를 허용하지 않는다.
- 반영 후 새 세션에서 이름으로 스킬을 선택하고 참조 파일을 확인한다. 파일 일치만으로 자동 탐색이 증명되지는 않는다.
