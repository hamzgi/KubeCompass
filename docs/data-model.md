# 사용자와 Workspace 데이터 모델 초안

`services/api/migrations/0001_identity_and_workspaces.sql`은 중앙 서비스의 첫 데이터 모델입니다. 마이그레이션은 명시적으로 실행하며 API 시작 시 자동 적용되지 않습니다. 선택적으로 설정하는 GitHub 로그인은 사용자와 Workspace 저장소를 사용합니다.

- `users`: KubeCompass 사용자. ID는 애플리케이션이 생성하는 UUID입니다.
- `identities`: Google 또는 GitHub의 고유 식별자와 사용자 연결. 동일 이메일만으로 계정을 합치지 않습니다.
- `workspaces`: 사용자·클러스터를 묶는 단위.
- `memberships`: 사용자와 Workspace의 역할(owner, admin, viewer).
- `clusters`: 하나의 Workspace에 속한 클러스터. Kubernetes 인증 정보는 저장하지 않습니다.

외래 키는 데이터의 소속 관계를 보호하지만, **사용자의 접근 권한을 확인하지 않습니다**. 로그인과 API를 추가할 때는 서버가 확인한 사용자 ID로 모든 Workspace·Cluster 접근을 인가해야 합니다. 데이터베이스 역할, 권한, RLS 적용 여부와 우회 방지 테스트는 인증 통합 단계에서 별도로 구현해야 합니다. 기본 DB 소유자나 슈퍼유저를 서비스 요청 역할로 사용하면 RLS를 우회할 수 있습니다.

Agent·등록 토큰·Snapshot은 수명 주기 및 보관 정책이 확정된 후 별도 마이그레이션으로 추가합니다. 삭제와 유일한 owner 보호도 서비스 로직과 트랜잭션에서 구현하고 동시성 테스트가 필요합니다. 마이그레이션 명령은 이력과 체크섬을 관리하며 실패 시 해당 실행을 롤백합니다. 기존 수동 적용 DB를 자동으로 인수하거나 다운 마이그레이션을 수행하지는 않습니다. 운영 환경에 적용하지 않습니다.

## 사용자 저장소 구현

- `FindOrCreateUser`는 인증 공급자와 고유 subject를 기준으로 사용자를 찾습니다. 신규 사용자, 공급자 식별 정보, 개인 Workspace, owner 멤버십은 한 트랜잭션에서 생성합니다. 같은 identity의 동시 등록은 DB 잠금과 고유 제약으로 보호합니다.
- `ListWorkspaces`는 전달받은 사용자 ID의 멤버십에 속한 Workspace만 조회합니다. `memberships.user_id` 인덱스를 활용합니다.
- 이 함수들은 내부 저장소 계층이며 OAuth 응답의 진위나 세션을 직접 검증하지 않습니다. 호출자는 검증된 서버 측 사용자 ID를 사용해야 합니다.
- GitHub OAuth 콜백은 공급자에서 확인한 ID로 저장소 함수를 호출합니다. 로그인 세션과 OAuth 로그인 시도는 별도 테이블에서 만료 시간을 관리합니다. Workspace 목록 API는 세션의 사용자 ID를 사용합니다. 기존 로컬 클러스터 API에는 사용자별 인가가 적용되지 않습니다.
