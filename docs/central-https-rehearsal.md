# 중앙 서비스 HTTPS 사전 검증

`compose.central-tls-local.yaml`은 Caddy → 웹 → API → PostgreSQL 경로를 한 컴퓨터 내부에서 검증하는 연습 구성입니다. `127.0.0.1:18443`만 수신하며, Caddy 자체 CA로 `localhost` 인증서를 발급합니다. 내부 CA는 공개 인증서가 아니며 다른 기기나 Agent가 자동으로 신뢰하지 않습니다. 공개 서비스를 위한 도메인 검증이나 실제 GitHub 로그인 테스트를 대신하지 않습니다.

API와 마이그레이션 프로그램은 `DATABASE_URL` 또는 `DATABASE_URL_FILE`을 사용할 수 있습니다. API는 `GITHUB_CLIENT_SECRET` 또는 `GITHUB_CLIENT_SECRET_FILE`도 지원합니다. 같은 값의 두 설정을 동시에 지정하면 시작이 실패합니다. 파일 내용은 한 줄이어야 하며 파일 경로와 값은 오류 메시지에 출력하지 않습니다. PostgreSQL은 이미지가 지원하는 `POSTGRES_PASSWORD_FILE`을 사용합니다.

Compose의 파일 기반 Secret은 파일을 컨테이너에 마운트합니다. Docker Compose는 파일 기반 Secret의 UID·GID와 모드를 자동으로 바꾸지 않으므로 호스트에서 필요한 프로세스만 읽을 수 있게 설정해야 합니다. API와 마이그레이션 이미지는 UID 10001로 실행됩니다. DB 암호 파일은 해당 PostgreSQL 이미지의 프로세스 권한으로 읽을 수 있어야 합니다. Docker 관리자 권한이 있는 사용자는 파일과 컨테이너를 읽을 수 있습니다. [Docker Compose Secret 안내](https://docs.docker.com/reference/compose-file/services/#secrets)

## 자동 연결 시험

Linux Docker 환경에서 저장소 루트 기준으로 실행합니다. 스크립트는 임시 Secret 파일·컨테이너·DB 볼륨과 자체 CA를 만들고 시험 후 삭제합니다. 18443 포트를 사용하는 기존 서비스가 없는지 확인하세요. `sudo`로 임시 파일 소유권을 설정하므로 해당 권한이 필요합니다.

```bash
export KUBECOMPASS_API_IMAGE='검증할-api-이미지'
export KUBECOMPASS_WEB_IMAGE='검증할-웹-이미지'
bash scripts/test-central-tls.sh
```

CA를 시스템 신뢰 저장소에 설치하지 않습니다. 테스트 클라이언트에만 CA 인증서를 전달하여 인증서 체인과 호스트 이름을 검증합니다. 웹 응답, 로그인 세션, Secure 쿠키, 교차 출처 로그아웃 거부 및 인증 없는 API 차단을 검사합니다. 클라이언트 비밀값은 가짜 테스트 값이며 실제 OAuth 교환은 하지 않습니다.

## 다음 단계

실제 공개 배포에는 사용자 소유 도메인의 DNS, 공인 인증서 발급과 갱신, HTTP·HTTPS 인바운드 설정, 별도 GitHub OAuth App과 정확한 콜백이 필요합니다. 현재는 공개 전 구성으로, 요청 제한·세션 정리·데이터 보존과 백업 복구를 포함한 보안 검증이 남아 있습니다. 테스트용 CA, DB, 비밀값을 실제 운영 설정에 재사용하지 않습니다.
