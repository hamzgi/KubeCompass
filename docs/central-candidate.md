# 중앙 서비스 배포 후보

이 구성은 공개 서비스가 아닌 사전 검증용입니다. `compose.central-candidate.yaml`은 Caddy, 웹, API, PostgreSQL을 구성하며 기본적으로 HTTP·HTTPS를 서버의 `127.0.0.1`에만 바인딩합니다. EC2에 적용하거나 외부에 공개하기 전에 실제 비밀값, 인증, 네트워크, 복구 절차를 별도로 확인해야 합니다. 기존 연습 환경과 다른 Compose 프로젝트 이름과 새 DB 볼륨을 사용하세요.

## DB 계정과 비밀값

- `kubecompass_owner`는 DB 초기화·마이그레이션·권한 부여와 백업을 담당하는 관리자 계정입니다. API에서 사용하지 않습니다.
- `kubecompass_app`은 API가 사용하는 계정입니다. 필요한 테이블에만 읽기·쓰기 권한을 부여하며 스키마 생성과 마이그레이션 기록 수정 권한은 없습니다. 사용자별 접근 통제는 여전히 API에서 수행합니다.
- DB 초기화 SQL은 **새 빈 DB 볼륨의 최초 시작 때만** 실행됩니다. 파일 값을 바꾼다고 기존 계정 암호가 바뀌지 않습니다. 마이그레이션 후 `app-grants.sql`이 실행됩니다. 새 테이블이 추가되면 필요한 권한을 명시적으로 검토해야 합니다.
- API 이미지는 UID 10001로 실행됩니다. Linux의 Compose 파일 기반 Secret은 파일 권한을 자동 변경하지 않습니다. API·마이그레이션용 URL 및 GitHub Secret은 UID 10001이, DB 암호는 PostgreSQL 컨테이너와 권한 부여 컨테이너가 읽을 수 있어야 합니다. Docker 관리자도 이 값에 접근할 수 있습니다. 비밀값은 저장소에 넣거나 화면·로그로 출력하지 않습니다.
- 실제 URL 안의 사용자 이름과 암호는 각 계정과 일치해야 하며 URL 특수문자는 인코딩해야 합니다. HTTPS 주소와 GitHub OAuth 콜백도 실제 서비스 도메인과 맞춰야 합니다.

이미지와 다음 환경변수를 준비한 후 `docker compose -p <독립된-프로젝트> -f compose.central-candidate.yaml config`로 검토합니다. `config` 출력에는 이미지와 파일 경로가 포함될 수 있습니다.

```text
KUBECOMPASS_API_IMAGE, KUBECOMPASS_WEB_IMAGE
KUBECOMPASS_DOMAIN, KUBECOMPASS_PUBLIC_BASE_URL, KUBECOMPASS_GITHUB_CLIENT_ID
KUBECOMPASS_DB_OWNER_PASSWORD_FILE, KUBECOMPASS_DB_APP_PASSWORD_FILE
KUBECOMPASS_DB_OWNER_URL_FILE, KUBECOMPASS_DB_APP_URL_FILE
KUBECOMPASS_GITHUB_CLIENT_SECRET_FILE
```

기본 Caddy 설정은 공개 도메인용입니다. 공인 인증서 발급에는 외부 검증이 필요하며 기본 루프백 바인딩만으로는 발급되지 않습니다. 로컬 시험에는 별도 Caddy 설정과 테스트용 비밀값을 사용합니다. 서비스 포트를 공개하기 전 방화벽, TLS 갱신과 OAuth 설정을 실제 환경에서 확인해야 합니다.

## 격리된 후보 구성 시험

Linux Docker 호스트에서 저장소 루트 기준으로 아래 시험을 실행할 수 있습니다. 이미지에는 검증된 버전 또는 다이제스트를 지정하고, Docker 관리자 권한 및 파일 소유권 변경 권한이 필요합니다. 18180·18446 포트가 비어 있어야 합니다.

```bash
export KUBECOMPASS_API_IMAGE='검증할-API-이미지'
export KUBECOMPASS_WEB_IMAGE='검증할-웹-이미지'
bash scripts/test-central-candidate.sh
```

스크립트는 무작위 이름의 별도 Compose 프로젝트와 테스트 전용 비밀값·빈 DB를 만들고, 루프백에서 자체 CA를 사용해 웹·API·인증 차단·DB 계정 권한을 점검합니다. 종료 시 해당 시험 프로젝트와 볼륨, 임시 파일을 삭제합니다. 실제 OAuth 로그인이나 공인 인증서, 실제 데이터의 백업·복구를 검증하는 과정은 아닙니다.

`docker compose up`은 DB 준비 → 마이그레이션 → 권한 부여 → API 순서로 시작합니다. Docker 데몬의 자동 재시작은 Compose의 `depends_on`을 다시 실행하는 절차가 아니므로, 업그레이드 때는 백업 후 명시적으로 마이그레이션과 권한 부여 성공을 확인하고 API를 교체해야 합니다. 검증된 롤백 절차도 필요합니다.

## 백업과 복구 검증

서버에서 접근을 제한한 백업 디렉터리를 미리 만들고, **대상 DB 컨테이너 이름을 확인한 뒤** 실행합니다.

```bash
bash scripts/backup-central.sh <postgres-컨테이너-이름> <기존-백업-디렉터리>
```

PostgreSQL의 일관된 논리 백업을 생성하고 목록을 읽어 형식을 확인합니다. 백업에는 사용자·클러스터·세션 등의 민감한 정보가 들어갈 수 있습니다. 파일 권한만 제한하며 암호화나 다른 장소 보관은 자동으로 하지 않습니다. DB 역할과 비밀값은 백업에 포함되지 않습니다. 실제 서비스 전에는 암호화된 외부 보관, 보존 기간, 자동화와 정기 복구 시험이 필요합니다.

### S3 백업 준비안

이 절은 초기 준비 단계의 기록입니다. 현재 자동 백업 구성과 상태 확인 방법은 [중앙 DB 백업 운영](central-backup-operations.md)을 참고합니다.

`deploy/aws/backup-storage.yaml`은 S3 공개 접근 차단, SSE-S3 암호화, 버전 관리, TLS 강제와 지정된 EC2 역할의 `backups/` 경로 읽기·쓰기만 허용하는 CloudFormation 구성안입니다. 생성된 버킷은 스택 삭제 시에도 보존되며 자동 삭제 정책은 없습니다. 저장량·요청·버전이 늘면 비용이 발생할 수 있습니다. 스택 생성 시 기존 EC2 역할의 권한이 늘어나므로 설정과 비용을 확인한 후 적용해야 합니다.

`scripts/backup-central-s3.sh`는 서버에 AWS CLI v2와 해당 역할 권한이 준비된 경우 실행하는 수동 백업 도구입니다. 암호화된 디스크의 지정 디렉터리에 임시 덤프를 생성하고 형식을 확인한 다음, S3에 SSE-S3와 SHA-256 체크섬을 지정해 업로드하고 저장된 길이·체크섬·암호화 설정을 확인합니다. AWS의 서버 측 암호화이며 별도의 클라이언트 측 암호화는 아닙니다. 한 번에 최대 5 GiB까지 올립니다. 스크립트 실패 후 이미 업로드된 객체가 남을 수 있으므로 확인해야 합니다.

```bash
bash scripts/backup-central-s3.sh <postgres-컨테이너-이름> <전용-S3-버킷> <암호화된-임시-디렉터리>
```

복구는 먼저 **새로운 격리 DB**에서만 시험합니다. 새 DB에 계정과 비밀값을 준비한 뒤 `pg_restore --single-transaction --no-owner --no-privileges`로 복원하고 `app-grants.sql`을 적용합니다. 데이터 개수뿐 아니라 API 로그인·클러스터 조회도 확인해야 합니다. 복원 시점에 따라 이미 폐기된 세션이나 Agent 인증이 되살아날 수 있어 실제 복구 전 인증 정보 무효화 계획이 필요합니다. 이 문서는 기존 운영 DB를 덮어쓰는 명령을 제공하지 않습니다.

## 공개 전 남은 확인

실제 GitHub 로그인과 Agent 연결, 권한·워크스페이스 격리, 요청 제한과 데이터 보존, 장애 복구, 비용과 모니터링을 점검해야 합니다. 이 파일만으로 운영 준비가 완료된 것은 아닙니다.
