# 클러스터 등록: 로컬 개발 단계

GitHub로 로그인한 사용자는 홈 화면의 **내 클러스터 등록**에서 Workspace를 선택하고 이름을 저장할 수 있습니다. 다른 사용자의 Workspace는 조회할 수 없으며, Workspace의 owner 또는 admin만 이름을 등록할 수 있습니다. viewer는 목록만 조회합니다.

클러스터 이름은 DB에 저장하고, [Agent 등록 및 수집](agent-collection.md)을 시험할 수 있습니다. Agent는 Kubernetes API를 읽지만 중앙 서버에 kubeconfig와 Secret 값을 보내지 않습니다. 홈에서 등록한 클러스터의 Agent 현황·맵·보안 점검을 선택할 수 있으며, 기본 메뉴는 API를 실행한 PC의 kubeconfig를 읽습니다.

새 Agent 등록 기능을 사용하기 전 마이그레이션을 적용하고 API를 다시 실행한 다음 홈을 새로고침하세요. GitHub 로그인 설정과 DB는 [로컬 로그인 안내](github-login-local.md)를 참고하세요.

## API

- `GET /api/v1/workspaces/{workspaceID}/clusters`: 세션 사용자의 멤버십을 확인한 후 목록을 반환합니다.
- `POST /api/v1/workspaces/{workspaceID}/clusters`: 세션, 요청 Origin, owner/admin 권한을 확인하고 JSON `name`을 저장합니다. 같은 Workspace의 중복 이름은 409를 반환합니다.
- 다른 사용자의 Workspace나 권한 부족은 404를 반환합니다. 요청 본문으로 사용자 ID를 전달할 수 없습니다.

인가는 이 두 엔드포인트의 서버 측 쿼리에서 처리합니다. Agent 수집 요약과 맵·보안 점검 결과도 로그인 사용자의 멤버십으로 조회를 제한합니다. 기존 로컬 Kubernetes 조회 API는 사용자별 인가가 없어 외부에 공개할 수 없습니다. 실제 중앙 서비스 배포는 아직 남아 있습니다.
