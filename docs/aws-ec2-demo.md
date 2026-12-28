# AWS EC2 시연과 검증

2026년 12월 28일 기준, AWS에 배포한 KubeCompass 중앙 서비스와 별도 EC2에 구축한 Kubernetes 클러스터를 연결해 확인한 기록입니다. 시연용 프로토타입으로, 모든 Kubernetes 환경이나 다중 사용자 운영에 대한 검증을 뜻하지 않습니다.

## 구성

```text
사용자 → GitHub 로그인 → HTTPS 웹 대시보드 → 중앙 API → PostgreSQL
                                              ↑
EC2의 K3s 클러스터 → Helm Agent → HTTPS 수집 결과 전송
```

- 중앙 서비스는 AWS EC2에 배포되어 있으며 [KubeCompass 대시보드](https://kubecompass.hamzgi.store/)에서 접속합니다.
- 검증용 Kubernetes는 중앙 서비스와 **별도 EC2**에서 실행합니다. 서울 리전의 `t4g.small`, Ubuntu 24.04 ARM64, K3s `v1.35.12+k3s1` 단일 노드 구성입니다. EKS가 아닙니다.
- K3s에서 Traefik, ServiceLB, metrics-server는 사용하지 않습니다. 예제 `demo-web` Service는 `ClusterIP`이며 외부 공개용 Service가 아닙니다.
- Agent는 공개 Helm Chart `0.1.0-alpha.1`로 `kubecompass-system`에 설치했습니다. 자격 증명 보존용 PVC는 K3s의 `local-path` StorageClass를 사용합니다.
- Agent가 클러스터 내부에서 Kubernetes API를 조회하고 중앙 서비스에 전송합니다. 웹 로그인은 사용자를 식별하며 Kubernetes 접근 권한을 대신 부여하지 않습니다.

## 확인한 내용

2026년 12월 28일 실제 화면과 클러스터에서 확인했습니다. 개수와 시각은 리소스 상태에 따라 달라질 수 있습니다.

1. GitHub 로그인 후 `AWS EC2 K3s 실습` 클러스터를 선택하고 Agent 등록 및 최근 수집 시각을 확인했습니다. 새로고침 후 수집 시각이 갱신됐습니다.
2. 홈의 Namespace 6개, Pod 5개, Service 3개가 같은 시점의 `kubectl` 결과와 일치했습니다. 홈에는 Kubernetes 시스템 리소스가 포함됩니다.
3. 맵에서 `kubecompass-ec2-demo`의 `demo-web` Service가 Pod 두 개를 선택하고, 두 Pod가 각각 `default` ServiceAccount를 사용하는 관계가 표시됐습니다. Agent Pod와 전용 ServiceAccount의 관계도 표시됐고, 간선 모양 선택을 전환할 수 있었습니다.
4. 보안 점검에 구성 이슈 10건이 표시됐고, 이슈를 선택해 원인·영향·권장 조치와 예시 YAML이 바뀌는 것을 확인했습니다. 값은 시점에 따라 변하며 CVE 취약점 개수나 공식 보안 인증 점수가 아닙니다.
5. Agent ServiceAccount의 Pod 목록 조회는 허용되고 Secret 목록 조회는 거부되는 것을 확인했습니다. 모든 권한과 공격 경로에 대한 보안 검증을 완료했다는 뜻은 아닙니다.

홈과 맵의 리소스 개수가 다른 이유는 표시 범위가 다르기 때문입니다. 홈에는 시스템 Namespace가 포함되지만 맵은 Kubernetes 시스템 Namespace를 제외합니다. 맵의 Service → Pod 간선은 **Service selector의 설정상 선택 관계**이며 실제 네트워크 트래픽을 관측한 결과가 아닙니다.

## 발표 시연 순서

1. 대시보드에서 GitHub로 로그인하고 `AWS EC2 K3s 실습`의 **대시보드 선택**을 누릅니다.
2. 홈에서 클러스터 이름, 최근 수집 시각, Namespace·Pod·Service 개수와 학습용 보안 상태 지수를 확인합니다. 필요하면 **새로고침**을 누릅니다.
3. **클러스터 맵**에서 `kubecompass-ec2-demo`를 선택하고 `demo-web` Service, Pod 두 개, `default` ServiceAccount의 관계를 설명합니다. 간선은 실제 트래픽 측정치가 아니라는 점을 함께 설명합니다.
4. **보안 설정 확인**에서 이슈를 선택해 원인과 영향, 권장 조치, 수정 예시 YAML을 보여줍니다. 실제 수정은 사용자가 환경에 맞게 판단해야 하며 대시보드는 리소스를 수정하지 않습니다.
5. Agent가 사용자 클러스터 안에서 읽기 전용으로 데이터를 수집하고 중앙 서비스에 전송하는 구조를 설명합니다.

발표 직전 Agent의 마지막 신호와 수집 시각이 최근인지 확인합니다. 브라우저에서 로그인이 만료됐다면 다시 GitHub로 로그인합니다. 인터넷이나 로그인 장애에 대비해 주요 화면을 미리 캡처할 수 있지만 등록 토큰, Agent 자격 증명, 쿠키 또는 개인 정보는 포함하지 않습니다.

## 시연 환경 점검

실습용 EC2에 접속한 뒤 다음 명령으로 노드, 예제 리소스와 Agent를 확인할 수 있습니다.

```bash
sudo k3s kubectl get nodes
sudo k3s kubectl get pods,svc -A
sudo k3s kubectl -n kubecompass-system get pods,pvc
sudo k3s kubectl -n kubecompass-system logs deployment/kubecompass-agent-kubecompass-agent --tail=20
```

등록 토큰, 자격 증명 파일, kubeconfig, Kubernetes Secret 값은 출력하거나 공유하지 않습니다. Agent의 마지막 신호가 오래됐다면 Pod 상태와 로그, EC2에서 중앙 HTTPS 주소로의 연결을 확인합니다. Agent 자격 증명이 저장된 PVC를 삭제하면 재등록이 필요할 수 있으므로 발표 전에 삭제하지 않습니다.

## 남은 검증과 비용

- 이번에는 Minikube와 EC2 단일 노드 K3s 연결을 확인했습니다. VMware Ubuntu 멀티 노드, EC2 멀티 노드, EKS/GKE는 별도 실습이 필요합니다.
- 두 개의 실제 GitHub 계정을 사용한 사용자 간 격리 검증, 최신 운영 DB 백업·복구 확인, 백업 실패 알림과 모니터링은 별도로 확인해야 합니다. 백업 스크립트와 절차의 존재만으로 현재 백업 성공이나 복구 가능성이 보장되지는 않습니다.
- 중앙 서비스와 실습용 EC2는 단일 서버 구성입니다. 고가용성을 제공하지 않으며, 인스턴스를 중지 후 시작하면 자동 할당된 퍼블릭 IP가 바뀔 수 있습니다.
- 실습 EC2 실행 중에는 인스턴스 비용이 발생하고, EBS·퍼블릭 IP·데이터 전송에도 요금이 발생할 수 있습니다. 인스턴스 중지 후에도 EBS 등 일부 비용이 남을 수 있습니다. 크레딧 적용과 실제 요금은 AWS 계정의 결제 화면에서 확인합니다. 발표가 끝난 뒤 자원의 보존과 정리 여부를 결정합니다.
