# 자동 검증

GitHub Actions의 `CI` 워크플로는 `main` 푸시, 모든 PR, 수동 실행 시 Go 테스트와 정적 검사, PostgreSQL 연동 테스트, 웹 의존성 보안 검사·린트·타입 검사·프로덕션 빌드, Helm Chart 검사와 렌더링을 실행합니다. 웹 의존성에 high 또는 critical 취약점이 보고되면 검사가 실패합니다. 이 검사는 npm 보안 권고에 의존하므로 새 권고나 레지스트리 장애의 영향을 받을 수 있습니다. 결과는 GitHub 저장소의 Actions 탭과 PR의 검사 항목에서 확인할 수 있습니다.

ARM64 작업은 GitHub의 ARM Linux 실행 환경에서 Go와 PostgreSQL 연동 테스트, 웹 빌드, Agent 컨테이너 빌드 및 실행을 확인합니다. 별도의 Kubernetes 클러스터나 실제 OCI 네트워크 환경은 포함하지 않습니다.

PostgreSQL 작업은 테스트 실행 중에만 존재하는 별도 서비스 컨테이너를 사용합니다. 테스트의 `ci-test-password`는 임시 DB 전용 예시이며 실제 서비스 인증 정보가 아닙니다. `TEST_MINIKUBE`를 지정하지 않으므로 실제 Kubernetes 클러스터 연결이나 Helm 설치는 CI에서 수행하지 않습니다. Agent 이미지·Chart 게시는 버전 태그에 의해 실행되는 별도 [릴리스 워크플로](agent-release.md)가 검증 성공 후 수행합니다. 중앙 웹과 API 이미지는 [중앙 이미지 게시 안내](central-image-release.md)에 따라 게시합니다. EC2 배포 자체는 자동화하지 않습니다.

연동 테스트는 `TEST_DATABASE_URL`이 가리키는 DB에 스키마와 테스트 데이터를 만듭니다. 로컬에서 실행할 때도 반드시 별도로 만든 폐기 가능한 테스트 DB를 사용하세요. 저장소 권한은 코드 읽기로 제한하며 외부 Action은 고정 커밋으로 지정했습니다.
