# ARM64 호환성 확인

Oracle Cloud의 Ampere A1처럼 ARM64 Linux를 사용하는 서버에 배포하기 전, 2026년 12월 로컬 Docker의 ARM64 에뮬레이션 환경에서 다음을 확인했습니다.

- Node.js 24 ARM64 컨테이너에서 깨끗한 `npm ci`, Next.js 프로덕션 빌드와 서버 실행, 홈·클러스터 맵·보안 페이지 HTTP 응답.
- ARM64 Go API와 마이그레이션 실행, ARM64 PostgreSQL 연결 및 인증·사용자별 클러스터 접근 제한 통합 테스트.
- ARM64 Next.js → ARM64 Go API → ARM64 PostgreSQL을 통한 임시 테스트 사용자의 인증 조회와 비인증 요청 거부.
- ARM64 Agent 이미지의 등록 및 생존 신호 전송. 별도 Kubernetes 자격 증명을 주입하지 않은 테스트 환경이므로 Agent의 실제 클러스터 수집은 확인하지 않았습니다.

CI에서도 ARM64 Linux에서 Go·DB 테스트, 웹 빌드, Agent 이미지 실행을 확인합니다. 로컬 에뮬레이션 및 GitHub ARM 실행 환경 결과는 실제 Oracle 인스턴스의 성능, 가용성, 리전별 용량이나 네트워크 설정을 보장하지 않습니다. OAuth 실제 로그인, HTTPS, 방화벽과 백업·복구, 실제 사용자 클러스터의 Agent 설치·수집은 OCI 배포 후 별도로 검증해야 합니다.

중앙 웹과 API의 컨테이너 및 로컬 배포 연습은 [안내](central-local.md)를 참고하세요. 이는 운영 배포 구성이 아니며 OCI에서의 검증은 별도로 필요합니다. Agent 이미지와 Helm Chart의 게시 및 설치 방법은 [릴리스 안내](agent-release.md)를 확인하세요. 사용자 클러스터와 중앙 서버의 CPU 아키텍처는 달라도 되지만, 각각 사용하는 실행 파일과 이미지는 그 환경을 지원해야 합니다. `Dockerfile.agent`는 Docker BuildKit의 대상 아키텍처 인자를 이용해 `linux/amd64`와 `linux/arm64`용 Agent를 빌드할 수 있습니다. [Docker 멀티 플랫폼 빌드 안내](https://docs.docker.com/build/building/multi-platform/)
