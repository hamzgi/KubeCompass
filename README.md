# KubeCompass

Kubernetes 초보자가 자신의 클러스터 구조와 대표적인 보안 설정을 웹 대시보드에서 이해할 수 있도록 돕는 관찰 도구입니다.

## 초기 프로젝트 구조

- `apps/web`: Next.js 기반 웹 대시보드
- `services/api`: Kubernetes 리소스 수집 및 분석 API
- `deploy/helm`: 읽기 전용 Agent 설치용 Helm Chart (개발·검증 단계)
- `docs`: 아키텍처와 개발 문서

## 개발 원칙

- 초기 버전은 읽기 전용으로 Kubernetes 리소스를 관찰합니다.
- 클러스터 인증 정보와 Secret 값은 중앙 서버에 저장하지 않습니다.
- Minikube, 자체 구성 Kubernetes, EKS를 지원하는 것을 목표로 합니다. 환경별 호환성 검증은 아직 완료되지 않았습니다.

## 현재 상태

선택한 클러스터의 Agent 현황·클러스터 맵·보안 점검 결과를 Workspace별로 조회합니다. GitHub 로그인과 Helm Agent를 사용하여 AWS EC2에 배포한 중앙 서비스와 EC2의 단일 노드 K3s 클러스터를 연결해 확인했습니다. 인증 없는 로컬 클러스터 조회 API는 기본적으로 꺼져 있습니다. 현재 배포는 발표와 기능 확인을 위한 프로토타입이며 운영 안정성과 다중 사용자 격리 검증은 남아 있습니다.

실행 방법은 [로컬 실행 안내](docs/local-run.md), 향후 작업 순서와 검증 조건은 [서비스 전환 계획](docs/service-roadmap.md)을 확인합니다.

PostgreSQL 개발 환경과 마이그레이션 실행은 [DB 실행 안내](docs/database-local.md)를 확인합니다. GitHub 로그인은 설정 시 사용자와 Workspace 저장 로직을 사용합니다.

GitHub 로그인 실험 설정은 [로컬 로그인 안내](docs/github-login-local.md)를 확인합니다. 로컬 직접 조회 API를 명시적으로 켜는 경우 인증이 없으므로 인터넷에 공개하지 않습니다. 이 프로젝트는 아직 외부 서비스 운영 검증 전입니다.

로그인한 사용자는 [클러스터를 등록](docs/cluster-registration.md)하고 [Agent 수집과 Helm Chart](docs/agent-collection.md)를 시험할 수 있습니다. 실제 AWS 구성과 검증 범위, 발표 순서는 [AWS EC2 시연과 검증](docs/aws-ec2-demo.md)에 정리했습니다. VMware 멀티 노드와 EKS 등의 호환성은 별도 검증이 필요합니다.
