# KubeCompass

Kubernetes 초보자가 자신의 클러스터 구조와 대표적인 보안 설정을 웹 대시보드에서 이해할 수 있도록 돕는 관찰 도구입니다.

## 초기 프로젝트 구조

- `apps/web`: Next.js 기반 웹 대시보드
- `services/api`: Kubernetes 리소스 수집 및 분석 API
- `deploy/helm`: 향후 Agent Helm Chart를 추가할 위치 (현재 미구현)
- `docs`: 아키텍처와 개발 문서

## 개발 원칙

- 초기 버전은 읽기 전용으로 Kubernetes 리소스를 관찰합니다.
- 클러스터 인증 정보와 Secret 값은 중앙 서버에 저장하지 않습니다.
- Minikube, 자체 구성 Kubernetes, EKS를 지원하는 것을 목표로 합니다. 환경별 호환성 검증은 아직 완료되지 않았습니다.

## 현재 상태

로컬 kubeconfig의 단일 클러스터를 읽는 웹 대시보드와 Go API가 구현되어 있습니다. 로그인, Workspace, Agent 및 Helm Chart는 아직 구현되지 않았습니다. 현재 API는 인증이 없으므로 로컬 개발용으로만 사용합니다.

실행 방법은 [로컬 실행 안내](docs/local-run.md), 향후 작업 순서와 검증 조건은 [서비스 전환 계획](docs/service-roadmap.md)을 확인합니다.

PostgreSQL 개발 환경과 마이그레이션 실행은 [DB 실행 안내](docs/database-local.md)를 확인합니다. 사용자와 Workspace를 위한 내부 저장 로직이 추가되었으나, 로그인 및 외부 API와는 아직 연결되지 않았습니다.
