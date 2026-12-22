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

## 릴리스 전 검증

후보 커밋과 비교할 이전 커밋이 모두 있는 깨끗한 Git checkout에서 실행한다.
Bash, Git, Go, tar, diff, cmp가 필요하다. 아래 첫 기준은 공개 태그이고 두 번째는
다섯 번들을 제공하는 과거 개발 커밋이다. 개발 커밋은 릴리스가 아니다.
두 기준 모두 `task-manager-intake`가 없어 제자리 되돌리기는 확인하지 못한다.
이를 확인하려면 현재와 같은 여섯 번들을 제공하는 커밋을 기준으로 지정한다.

```sh
set -eu
make verify-skill-release SKILL_BASE=v0.1.0
make verify-skill-release SKILL_BASE=c9475b4cf3345a95eb9b408009161fc2bfabfb4a
```

- 현재 HEAD를 후보로 고정한다. 출력에서 base, candidate, skillsTree, rollback을 기록한다.
  비교 기준을 바꿀 때는 신뢰하는 전체 커밋 ID 또는 확인된 태그를 사용한다.
- build 아래에 빈 클라이언트 경로를 만든다. 설치기는 임시 홈에서 Git만 PATH에 두고 실행한다.
  신규 설치, 반복 설치, 이전 설치본 갱신, 복원, 로컬 수정 거절을 Git 내보내기와 대조한다.
  기존 사용자의 설치 경로는 건드리지 않는다.
- 번들 구성이 같으면 같은 경로에서 이전 버전으로 되돌리고 다시 갱신한다.
  v0.1.0은 workspace만 제공한다. 새 번들이 추가된 경우 설치기가 묵시적 삭제를 거절하고
  기존 경로의 내용이 보존되는지 확인한다. 이때 실제 배포는 별도 경로에 후보를 설치하고
  클라이언트가 한 번에 한 경로만 탐색하도록 전환한다. 복귀할 때는 이전 경로를 다시 선택한다.
- 스킬 인식, 실제 클라이언트 경로 전환, 서명과 공개 여부는 이 명령의 확인 범위 밖이다.
  이전 경로를 선택할 수 없는 클라이언트에서는 별도 경로 복구가 확인된 것으로 보지 않는다.
