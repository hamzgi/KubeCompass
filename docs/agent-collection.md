# Agent 리소스 현황 수집

Agent는 Kubernetes API를 읽고 약 30초 간격으로 현황 요약, 클러스터 맵, 보안 설정 점검 결과를 중앙 API에 전송합니다. 요약에는 개수와 수집 시각이, 맵과 점검 결과에는 리소스 이름·Namespace·관계·상태·이슈 설명과 수정 예시가 포함됩니다. hostPath 이슈에는 노드의 경로도 포함될 수 있습니다. kubeconfig, Secret 객체와 값은 수집·전송하지 않습니다. Kubernetes의 Pod 목록 응답 자체에는 민감한 설정이 포함될 수 있으므로 Agent 실행 환경은 신뢰할 수 있어야 합니다.

서버는 Agent 자격 증명으로 대상 Cluster를 결정하고 최신 결과 하나를 저장합니다. 사용자 요청은 Workspace 멤버십을 확인합니다. 결과가 없을 때는 0이 아닌 `수집 결과 없음`을 보여주고, 마지막 수신 후 2분이 지나면 오래된 결과로 표시합니다. Agent 수집 시각은 Agent의 시계를, 수신 시각은 서버의 시계를 따릅니다. Agent 교체 등록 시 이전 요약은 삭제하여 서로 다른 클러스터의 결과를 혼동하지 않습니다.

홈의 **내 클러스터 등록**에서 **대시보드 선택**을 누르면 홈·맵·보안 점검에 해당 클러스터의 Agent 결과가 표시됩니다. 주소에 Workspace와 클러스터 ID를 유지하며 각 요청마다 서버에서 멤버십을 확인합니다. 맵의 Service → Pod 연결은 selector 기반 설정 관계이며 실제 트래픽 관측 결과가 아닙니다. 맵과 보안 점검은 시스템 Namespace를 제외합니다. 수집 실패 시 이전 결과를 유지하고 서버가 마지막으로 받은 시각이 2분을 넘으면 오래된 결과로 표시합니다.

## 로컬 PC에서 전체 흐름 확인

1. [DB 실행 안내](database-local.md)와 [GitHub 로그인 안내](github-login-local.md)에 따라 DB, API, 웹을 준비합니다. 새 스키마 `0004_agent_summaries.sql`, `0005_agent_documents.sql`을 적용하려면 기존 API와 같은 DB 환경 변수를 사용하는 터미널에서 `go run ./cmd/migrate`를 실행한 뒤 API를 다시 시작합니다.
2. Minikube를 시작하고 홈에서 클러스터 이름을 등록한 뒤 등록 토큰을 발급받습니다.
3. [Agent 등록 안내](agent-enrollment.md)의 로컬 실행 명령을 사용합니다. `AGENT_CLUSTER_MODE=local`은 이 PC의 kubeconfig를 읽는 **개발용** 설정입니다. 기존 Agent도 다시 시작해야 새 기능이 적용됩니다. 기존 자격 증명 파일이 있으면 같은 파일을 사용해 재시작하고 새 등록 토큰은 필요하지 않습니다. 홈에서 **목록 새로고침** 후 해당 클러스터의 버튼을 선택합니다.

Agent 자격 증명은 소유자만 접근할 수 있는 영속 파일에 저장합니다. 토큰은 일회용이므로 파일 쓰기가 실패하거나 등록 응답을 잃은 경우 새 토큰 발급이 필요합니다. Agent 인증을 교체하면 기존 Agent와 기존 요약이 함께 무효화됩니다.

## Kubernetes에 로컬 Helm Chart 설치

Chart 경로는 `deploy/helm/kubecompass-agent`입니다. 다음이 준비되어야 합니다.

- Kubernetes 클러스터에서 접근 가능한 **인증서가 정상 검증되는 HTTPS 중앙 API 주소**. Pod 안의 `127.0.0.1`은 사용자 PC가 아니라 Pod 자신입니다. 현재 PC의 `127.0.0.1:8080` API를 그대로 넣으면 연결되지 않습니다.
- 클러스터에서 내려받을 수 있는 Agent 이미지. GHCR 릴리스와 설치 방법은 [Agent 릴리스 안내](agent-release.md)를 확인하세요. 로컬 테스트 이미지는 `services/api`에서 `docker build -f Dockerfile.agent -t kubecompass-agent:dev .`로 만들고, Minikube라면 `minikube image load kubecompass-agent:dev`로 적재할 수 있습니다.
- 대상 Namespace의 기존 Kubernetes Secret. 키 이름은 `token`이며 값은 홈에서 발급한 일회용 등록 토큰입니다. 토큰 원문을 `--set`, Git, 채팅 또는 명령 기록에 넣지 마세요. 예를 들어 토큰을 별도의 비공개 파일로 준비한 뒤 `kubectl -n kubecompass-system create secret generic kubecompass-agent-registration --from-file=token=/비공개/토큰파일`을 사용할 수 있습니다. Secret은 Kubernetes 자체 보안 설정 및 RBAC으로 보호해야 합니다.
- 동적 프로비저닝이 가능한 StorageClass 또는 미리 준비한 PVC. PVC에는 Agent 자격 증명이 저장되므로 보안과 백업 정책이 필요합니다.

공인 인증서를 사용하면 일반적으로 추가 CA 설정이 필요하지 않습니다. 테스트용 사설 CA를 사용한다면 신뢰할 수 있는 CA 인증서 PEM 파일을 준비하고 다음처럼 `ca.crt` 키의 ConfigMap을 만든 뒤 Helm 설치 명령에 `--set server.caConfigMap=kubecompass-server-ca`를 추가합니다. 이 설정은 시스템 인증기관에 해당 CA를 추가하며, 인증서와 호스트 이름 검증을 끄지 않습니다. CA 인증서만 넣고 개인키는 넣지 마세요.

```bash
kubectl -n kubecompass-system create configmap kubecompass-server-ca \
  --from-file=ca.crt=/경로/ca.crt
```

준비한 값으로 예시를 수정하여 설치합니다.

```bash
helm upgrade --install kubecompass-agent ./deploy/helm/kubecompass-agent \
  --namespace kubecompass-system \
  --set server.url=https://실제-중앙-api-주소 \
  --set registration.existingSecret=kubecompass-agent-registration \
  --set image.repository=kubecompass-agent \
  --set image.tag=dev
```

Secret을 먼저 만들기 때문에 Namespace도 미리 존재해야 합니다. Chart가 만든 PVC는 Helm 삭제 시 보존하도록 설정되어 있지만, **Namespace 삭제나 StorageClass 정책에 의한 데이터 삭제까지 막지는 못합니다**. 보존·삭제 여부를 먼저 확인하세요. 기존 PVC는 `persistence.existingClaim`으로 지정할 수 있습니다.

설치 후 Pod와 수집 상태를 확인합니다. 배포 이름은 Helm 릴리스 이름과 Chart 이름에 따라 달라질 수 있습니다.

```bash
kubectl -n kubecompass-system get pods,pvc
kubectl -n kubecompass-system logs deployment/kubecompass-agent-kubecompass-agent
```

Agent 로그에서 `collection denied by Kubernetes RBAC`가 보이면 설치된 ServiceAccount의 조회 권한을 확인합니다. 수집 실패 시 이전 결과는 유지되며, 수신 후 2분이 지난 결과는 대시보드에 오래된 결과로 표시됩니다. 서버 연결에 실패한다면 Pod에서 서버 주소에 접근할 수 있는지, 인증서의 호스트 이름과 CA가 맞는지 확인하세요. 최초 등록이 끝난 Agent는 같은 PVC의 자격 증명을 사용하므로 Pod 재시작 때 등록 토큰을 다시 발급할 필요가 없습니다. PVC가 사라진 경우에는 새 등록이 필요합니다.

Chart는 전용 ServiceAccount에 Namespace, Pod, Service, ServiceAccount, NetworkPolicy, Ingress, Role, RoleBinding, ClusterRole, ClusterRoleBinding의 `list`만 부여합니다. Secret, 리소스 수정, `pods/exec` 권한은 없습니다. Secret 볼륨은 Kubernetes가 Pod에 주입합니다. 기존 설치를 갱신할 때는 해당 버전의 이미지와 Chart를 사용해야 합니다. 연결 가능한 TLS 중앙 서버, 인증서 교체·Agent 복구, 외부 공개 전 보안 검증은 아직 별도로 필요합니다.

## 검증 범위

- 격리된 PostgreSQL과 HTTP 테스트: 인증된 Agent 업로드, Workspace별 조회, 만료·폐기된 자격 증명 차단.
- 로컬 Minikube 실데이터: Kubernetes 리소스 개수를 Agent 클라이언트 → 실제 API 처리 → 별도 PostgreSQL → 인증된 조회로 비교.
- 격리된 Minikube Namespace의 Helm Agent Pod에서 실제 Kubernetes 데이터를 수집하고, 사설 CA 검증을 사용하는 HTTPS를 통해 테스트용 API와 별도 PostgreSQL에 현황·맵·보안 점검을 저장했습니다. 로그인 사용자 조회와 비인증 접근 거부도 확인했습니다.
- 일회용 등록 Secret을 제거하고 Pod를 재시작한 뒤에도 PVC에 저장된 자격 증명으로 세 결과를 다시 전송했습니다. Pod 목록은 허용하고 Secret 목록과 Pod 수정은 거부되는 것을 확인했습니다.

위 격리 테스트의 서버와 DB는 사용자 운영 DB가 아니며 사용 후 임시 Namespace가 제거되었습니다. 이후 AWS EC2의 단일 노드 K3s에 공개 Helm Chart를 설치하고 AWS HTTPS 중앙 서비스로 현황·맵·보안 점검 결과를 전송해 확인했습니다. 자세한 결과와 제한은 [AWS EC2 시연과 검증](aws-ec2-demo.md)을 참고하세요. VMware 멀티 노드와 EKS/GKE는 아직 실제 연동을 검증하지 않았습니다.
