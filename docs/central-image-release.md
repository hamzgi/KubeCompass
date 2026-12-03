# 중앙 서비스 이미지 게시와 비공개 실행 연습

`main`에 푸시된 커밋의 `CI`가 성공하면 `Publish Central Images`가 같은 커밋을 체크아웃해 웹과 API 이미지를 GHCR에 게시합니다. PR이나 수동 CI 실행은 게시 조건이 아닙니다. AMD64와 ARM64 빌드를 각각 해당 아키텍처 실행 환경에서 수행하고, 두 빌드의 다이제스트로 멀티 아키텍처 이미지를 만듭니다. 그 뒤 양쪽 환경에서 게시된 이미지를 직접 내려받아 DB 마이그레이션, 웹·API 연결과 비인증 요청 차단을 확인합니다. Actions의 게시 및 양쪽 연결 검사가 모두 성공해야 이미지가 준비된 것입니다.

이미지 주소는 아래와 같습니다. `커밋SHA`는 CI가 검사한 전체 40자리 SHA입니다.

```text
ghcr.io/hamzgi/kubecompass-central-api:sha-커밋SHA
ghcr.io/hamzgi/kubecompass-central-web:sha-커밋SHA
```

아키텍처별 `sha-커밋SHA-amd64`, `sha-커밋SHA-arm64` 태그는 게시 과정에서 사용합니다. 두 최종 태그는 `latest`가 아니므로 자동으로 다른 커밋으로 이동하지 않습니다. 태그를 보안상 변경 불가능한 식별자로 간주하지 말고, 운영 배포 시 검증된 이미지 다이제스트를 기록하고 사용해야 합니다. 일부 단계가 실패하면 중간 태그나 한쪽 최종 태그만 남을 수 있습니다. 해당 실행의 성공 여부와 두 이미지를 모두 확인하기 전에는 사용하지 않습니다.

GHCR에 처음 생성되는 패키지는 기본적으로 비공개입니다. 저장소가 공개여도 이미지가 자동으로 공개되는 것은 아닙니다. 서버에서 가져올 수 있도록 패키지 공개 설정을 확인하거나, 별도의 적절한 읽기 권한을 가진 자격 증명으로 레지스트리에 로그인해야 합니다. 자격 증명은 저장소나 대화에 기록하지 않습니다. [GitHub Container registry 안내](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)

## 이미지로 서버 내부에서 실행 연습

이 구성은 임시 DB와 가짜 OAuth 값으로 이미지 연결을 확인합니다. 웹은 해당 서버의 loopback에만 바인딩됩니다. TLS, 운영용 자격 증명, 백업과 보안 점검이 준비되지 않았으므로 인터넷에 공개하거나 실제 데이터를 넣지 않습니다. 아래 명령은 Linux 서버 또는 Git Bash에서 저장소 루트 기준으로 실행합니다.

```bash
export KUBECOMPASS_API_IMAGE='ghcr.io/hamzgi/kubecompass-central-api:sha-전체커밋SHA'
export KUBECOMPASS_WEB_IMAGE='ghcr.io/hamzgi/kubecompass-central-web:sha-전체커밋SHA'
export KUBECOMPASS_DB_PASSWORD='local-test-password'
export KUBECOMPASS_DATABASE_URL='postgres://kubecompass:local-test-password@db:5432/kubecompass?sslmode=disable'
export KUBECOMPASS_GITHUB_CLIENT_ID='local-test-client'
export KUBECOMPASS_GITHUB_CLIENT_SECRET='local-test-secret'
export KUBECOMPASS_PUBLIC_BASE_URL='http://localhost:13032'
docker compose -p kubecompass-central-images-test -f compose.central-images-local.yaml pull
docker compose -p kubecompass-central-images-test -f compose.central-images-local.yaml up -d
curl -fsS http://127.0.0.1:13032/api/auth/session
```

Docker를 `sudo`로 실행하는 서버에서는 위 환경 변수를 Docker 프로세스에도 전달해야 합니다. 응답에서 `enabled: true`, `authenticated: false`를 확인할 수 있습니다. 실제 OAuth 로그인이나 Agent 연결에 성공했다는 의미는 아닙니다. 기존 로컬 구성과 별도의 Compose 프로젝트 및 DB 볼륨을 사용합니다. 테스트를 끝내려면 같은 환경에서 `docker compose -p kubecompass-central-images-test -f compose.central-images-local.yaml down`을 실행합니다. DB 볼륨은 남습니다.

EC2에서 실행하려면 서버에 해당 커밋의 Compose 파일이 있어야 합니다. 이미지 게시 성공과 EC2에서의 이미지 다운로드·구동은 별개이므로 각각 확인합니다. 다음 운영 단계에는 인증 없는 로컬 API 비활성화, HTTPS, OAuth 콜백, 백업·복구와 사용자 간 데이터 격리 검증이 필요합니다.

HTTPS 프록시 및 파일 기반 Secret의 서버 내부 검증은 [별도 안내](central-https-rehearsal.md)를 참고하세요.
