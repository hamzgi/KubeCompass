# 중앙 서비스 컨테이너: 로컬 배포 연습

Oracle Cloud 계정이나 서버 없이 웹·API·PostgreSQL을 컨테이너로 실행해 보는 구성입니다. 별도의 Compose 프로젝트와 DB 볼륨을 사용합니다. 기본 주소는 이 PC에서만 접근 가능한 `http://localhost:13031`입니다. HTTPS, 백업, 운영용 비밀 관리, 데이터 보존과 접근 제한을 아직 구성하지 않았으므로 인터넷에 공개하지 않습니다.

웹의 `/api` 요청은 Compose 내부에서 API로 전달됩니다. DB가 준비된 후 마이그레이션이 성공해야 API가 시작됩니다. DB와 API 포트는 호스트에 공개되지 않으며, `ENABLE_LOCAL_CLUSTER_API`는 설정하지 않습니다. 이 구성은 기존 로컬 DB나 실행 중인 웹 서버를 사용하지 않습니다.

## 로컬에서 실행

Docker Desktop을 시작하고 저장소 루트의 Git Bash에서 실행합니다. 아래 자격 증명은 **연결 확인 전용 가짜 값**입니다. 이 값으로 실제 GitHub 로그인은 되지 않습니다.

```bash
export KUBECOMPASS_DB_PASSWORD='local-test-password'
export KUBECOMPASS_DATABASE_URL='postgres://kubecompass:local-test-password@db:5432/kubecompass?sslmode=disable'
export KUBECOMPASS_GITHUB_CLIENT_ID='local-test-client'
export KUBECOMPASS_GITHUB_CLIENT_SECRET='local-test-secret'
export KUBECOMPASS_PUBLIC_BASE_URL='http://localhost:13031'
docker compose -p kubecompass-central-local -f compose.central-local.yaml up -d --build
```

브라우저에서 `http://localhost:13031`을 열고, `http://localhost:13031/api/auth/session`에 `enabled: true`와 `authenticated: false`가 표시되는지 확인합니다. DB 초기화가 끝난 뒤 웹이 켜지는 데 시간이 조금 걸릴 수 있습니다. 13031 포트를 사용 중이라면 `KUBECOMPASS_WEB_PORT`와 `KUBECOMPASS_PUBLIC_BASE_URL`의 포트를 같은 값으로 변경하세요.

실제 GitHub 로그인 검증은 별도 OAuth 앱의 Client ID·Secret과 정확한 콜백 URL이 필요합니다. 값을 Git이나 대화에 올리지 마세요. 이미지에 비밀 정보를 넣지 않으며, 웹의 API 내부 주소는 빌드 시 `http://api:8080`으로 설정됩니다.

## 중지와 데이터

같은 환경 변수를 설정한 터미널에서 아래 명령을 실행합니다. 컨테이너는 제거되지만 DB 볼륨은 남습니다.

```bash
docker compose -p kubecompass-central-local -f compose.central-local.yaml down
```

DB 초기화용 암호는 볼륨을 처음 만들 때만 적용됩니다. 기존 볼륨의 암호는 환경 변수를 바꾼다고 변경되지 않습니다. 실제 데이터를 보관하기 전에 백업·복구와 볼륨 삭제 절차를 별도로 마련해야 합니다.

## OCI 준비와 남은 작업

Oracle의 [Always Free 안내](https://docs.oracle.com/en-us/iaas/Content/FreeTier/freetier_topic-Always_Free_Resources.htm)에 따르면 Always Free 계정의 Ampere A1은 인스턴스 전체 합계 2 OCPU, 12GB 메모리 기준입니다. 홈 리전과 가용 용량, 스토리지 및 계정 유형에 따라 조건이 다를 수 있으므로 생성 화면을 확인합니다. 유휴 인스턴스 회수 가능성도 있습니다. 계정 생성·결제 수단 확인은 사용자가 Oracle 공식 화면에서 직접 진행하며 자격 증명은 공유하지 않습니다.

운영 구성에는 실제 도메인·TLS, OAuth 콜백, 방화벽, 비밀 관리, 백업 복구, 인증·권한·속도 제한과 로그 점검이 필요합니다. 로컬 연습 성공은 OCI 인스턴스 생성이나 공개 서비스 준비 완료를 의미하지 않습니다.
