# 사용자와 Workspace 데이터 모델 초안

`services/api/migrations/0001_identity_and_workspaces.sql`은 중앙 서비스의 첫 데이터 모델입니다. 아직 API나 로그인과 연결되어 있지 않으며 실행 중인 데이터베이스에 자동 적용되지 않습니다.

- `users`: KubeCompass 사용자. ID는 애플리케이션이 생성하는 UUID입니다.
- `identities`: Google 또는 GitHub의 고유 식별자와 사용자 연결. 동일 이메일만으로 계정을 합치지 않습니다.
- `workspaces`: 사용자·클러스터를 묶는 단위.
- `memberships`: 사용자와 Workspace의 역할(owner, admin, viewer).
- `clusters`: 하나의 Workspace에 속한 클러스터. Kubernetes 인증 정보는 저장하지 않습니다.

외래 키는 데이터의 소속 관계를 보호하지만, **사용자의 접근 권한을 확인하지 않습니다**. 로그인과 API를 추가할 때는 서버가 확인한 사용자 ID로 모든 Workspace·Cluster 접근을 인가해야 합니다. 데이터베이스 역할, 권한, RLS 적용 여부와 우회 방지 테스트는 인증 통합 단계에서 별도로 구현해야 합니다. 기본 DB 소유자나 슈퍼유저를 서비스 요청 역할로 사용하면 RLS를 우회할 수 있습니다.

Agent·등록 토큰·세션·Snapshot은 수명 주기 및 보관 정책이 확정된 후 별도 마이그레이션으로 추가합니다. 삭제와 유일한 owner 보호도 서비스 로직과 트랜잭션에서 구현하고 동시성 테스트가 필요합니다. 현재 마이그레이션은 자동 롤백이나 배포 도구를 포함하지 않으며 운영 환경에 적용하지 않습니다.
