# Agent 릴리스와 GHCR 설치

Agent 이미지와 Helm Chart는 별개의 OCI 패키지입니다. `Publish Agent` 워크플로는 `v`로 시작하는 버전 태그가 푸시되면 태그, Chart 버전, appVersion과 이미지 태그가 같은지 확인합니다. 이어서 전체 CI가 성공한 경우에만 linux/amd64와 linux/arm64용 Agent 이미지와 Chart를 GHCR에 게시합니다. `GITHUB_TOKEN`은 게시 작업에서만 패키지 쓰기 권한을 사용합니다.

현재 첫 릴리스는 `0.1.0-alpha.1`로 준비되어 있습니다. 공개 패키지로 게시되었다면 다음 명령으로 Chart 내용을 확인할 수 있습니다. [OCI 레지스트리에서 Chart 설치하기](https://docs.helm.sh/docs/intro/quickstart/)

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

첫 설치는 토큰 발급 후 등록이 성공해야 하며, 이후에는 PVC의 Agent 자격 증명을 재사용합니다. 중앙 웹·API·DB는 Chart에 포함되어 있지 않고 현재 공개 배포되지 않았습니다. 클러스터의 Pod에서 접근 가능한 API가 없으면 설치만으로 서비스를 사용할 수 없습니다. 이미지·Chart는 알파 단계로 운영 환경에 사용하기 전 인증, TLS, 접근 통제, 데이터 보관과 백업을 별도로 검증해야 합니다.

## 다음 버전 만들기

1. `Chart.yaml`의 `version`, `appVersion`과 `values.yaml`의 이미지 `tag`를 같은 버전으로 변경하고 검토·테스트합니다. Chart의 기본 저장소는 `ghcr.io/hamzgi/kubecompass-agent`입니다.
2. `main`에 반영한 정확한 커밋에 같은 버전의 `v` 접두사 태그를 만들고 푸시합니다. 예를 들어 Chart가 `0.1.0-alpha.2`라면 Git 태그는 `v0.1.0-alpha.2`입니다.
3. GitHub Actions의 `Publish Agent`에서 전체 검증과 게시 결과를 확인하고, 비로그인 환경에서 Chart와 이미지가 내려받아지는지 확인합니다. 패키지 공개 여부는 각 GHCR 패키지 설정에서 확인합니다.

버전은 재사용하지 않습니다. 이미지와 Chart 게시가 별도 단계이므로 중간 실패 시 Actions 로그와 GHCR에 이미 생성된 버전을 먼저 확인한 뒤 복구해야 합니다. 게시 성공은 사용자 클러스터에서의 설치 성공이나 중앙 서비스 운영 준비를 의미하지 않습니다.
