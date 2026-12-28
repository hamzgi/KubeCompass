# Agent 릴리스와 GHCR 설치

Agent 이미지와 Helm Chart는 별개의 OCI 패키지입니다. `Publish Agent` 워크플로는 `v`로 시작하는 버전 태그가 푸시되면 태그, Chart 버전, appVersion과 이미지 태그가 같은지 확인합니다. 이어서 전체 CI가 성공한 경우에만 linux/amd64와 linux/arm64용 Agent 이미지와 Chart를 GHCR에 게시합니다. `GITHUB_TOKEN`은 게시 작업에서만 패키지 쓰기 권한을 사용합니다.

첫 공개 릴리스는 `0.1.0-alpha.1`입니다. 로그인하지 않고 다음 명령으로 Chart 내용을 확인할 수 있습니다. [OCI 레지스트리에서 Chart 설치하기](https://docs.helm.sh/docs/intro/quickstart/)

```bash
helm show chart oci://ghcr.io/hamzgi/charts/kubecompass-agent --version 0.1.0-alpha.1
```

배포 가능한 중앙 HTTPS API, 클러스터 Namespace, 등록 토큰이 들어 있는 기존 Secret과 PVC가 준비된 후 저장소를 내려받지 않고 설치할 수 있습니다. 토큰을 명령행 인자나 Git에 넣지 말고 [Agent 설치 안내](agent-collection.md)에 따라 Secret으로 준비하세요.

```bash
helm upgrade --install kubecompass-agent oci://ghcr.io/hamzgi/charts/kubecompass-agent \
  --version 0.1.0-alpha.1 \
  --namespace kubecompass-system \
  --set server.url=https://실제-중앙-api-주소 \
  --set registration.existingSecret=kubecompass-agent-registration
```

첫 설치는 토큰 발급 후 등록이 성공해야 하며, 이후에는 PVC의 Agent 자격 증명을 재사용합니다. 중앙 웹·API·DB는 Agent Chart에 포함되어 있지 않습니다. AWS에 배포한 중앙 서비스와 EC2 K3s Agent의 연결을 확인했으며 자세한 내용은 [AWS EC2 시연과 검증](aws-ec2-demo.md)에 있습니다. 클러스터의 Pod에서 접근 가능한 API가 없으면 설치만으로 서비스를 사용할 수 없습니다. 이미지·Chart는 알파 단계로 다중 사용자 접근 통제, 데이터 보관과 복구를 추가로 검증해야 합니다.

## 다음 버전 만들기

1. `Chart.yaml`의 `version`, `appVersion`과 `values.yaml`의 이미지 `tag`를 같은 버전으로 변경하고 검토·테스트합니다. Chart의 기본 저장소는 `ghcr.io/hamzgi/kubecompass-agent`입니다.
2. `main`에 반영한 정확한 커밋에 같은 버전의 `v` 접두사 태그를 만들고 푸시합니다. 예를 들어 Chart가 `0.1.0-alpha.2`라면 Git 태그는 `v0.1.0-alpha.2`입니다.
3. GitHub Actions의 `Publish Agent`에서 전체 검증과 게시 결과를 확인하고, 비로그인 환경에서 Chart와 이미지가 내려받아지는지 확인합니다. 패키지 공개 여부는 각 GHCR 패키지 설정에서 확인합니다.

버전은 재사용하지 않습니다. 이미지와 Chart 게시가 별도 단계이므로 중간 실패 시 Actions 로그와 GHCR에 이미 생성된 버전을 먼저 확인한 뒤 복구해야 합니다. 게시 성공은 사용자 클러스터에서의 설치 성공이나 중앙 서비스 운영 준비를 의미하지 않습니다.

## 첫 릴리스 검증

`0.1.0-alpha.1` 이미지와 Chart의 익명 다운로드를 확인했고 이미지에는 `linux/amd64`, `linux/arm64`가 포함됩니다. 공개 Chart와 이미지로 격리된 로컬 Minikube에 Agent를 설치하고, 별도 테스트 API·DB에 HTTPS로 등록 및 현황·맵·보안 점검 결과를 전송했습니다. Agent의 Pod 목록 조회 허용과 Secret 목록 조회 거부도 확인했습니다. 테스트 환경은 확인 후 삭제했습니다.

첫 게시에서 새 Chart 패키지의 태그 처리에 실패하여 같은 릴리스의 실패 작업을 재실행해 복구했습니다. 이후 워크플로에는 일시적인 Chart 게시 실패에 대한 제한된 재시도를 추가했습니다. 이 검증은 Oracle Cloud 실제 배포나 외부 사용자 환경의 운영 검증을 대신하지 않습니다.
