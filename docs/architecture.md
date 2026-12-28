# 아키텍처

현재 개발용 프로토타입은 GitHub 로그인, Workspace별 클러스터 등록, Agent의 읽기 전용 수집과 결과 조회를 지원합니다. 별도의 로컬 개발 모드에서는 Go API가 kubeconfig로 클러스터를 직접 읽습니다. AWS EC2에 중앙 서비스를 배포했고, 별도 EC2의 K3s Agent가 보내는 결과를 HTTPS 대시보드에서 확인했습니다. 실제 구성과 검증 범위는 [AWS EC2 시연과 검증](aws-ec2-demo.md), 남은 단계는 [서비스 전환 계획](service-roadmap.md)을 확인합니다.

## MVP 흐름

1. 사용자는 웹 대시보드에서 자신이 등록한 클러스터의 상태를 확인합니다.
2. 클러스터 내부 Agent는 읽기 전용 권한으로 Kubernetes API를 조회합니다.
3. Agent는 리소스 관계와 점검 결과를 중앙 API로 전송합니다.
4. 웹 대시보드는 사용자별 클러스터 정보와 쉬운 설명을 제공합니다.

중앙 웹·API·DB의 로컬 컨테이너 실행은 [배포 연습 안내](central-local.md)를 참고하세요. Agent 설치는 [릴리스 안내](agent-release.md)에 정리되어 있습니다.

## MVP 범위

- Pod, Service, Namespace, Deployment, ServiceAccount, RBAC, NetworkPolicy 조회
- 클러스터 구조 시각화
- 대표적인 설정 위험 점검
- 리소스 변경 및 삭제 기능 제외
