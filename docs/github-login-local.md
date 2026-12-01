# GitHub 로그인 로컬 개발

GitHub OAuth와 개인 Workspace 조회를 로컬에서 시험하는 안내입니다. 로그인은 GitHub 계정을 식별할 뿐 Kubernetes 인증 정보나 클러스터 접근 권한을 제공하지 않습니다. 현재 클러스터 맵과 보안 점검 API는 여전히 로컬 kubeconfig의 클러스터를 인증 없이 조회합니다. **이 빌드를 인터넷에 공개하지 마세요.** 사용자별 클러스터 데이터 분리는 Agent와 중앙 API 구현 후 별도 검증이 필요합니다.

## 1. GitHub OAuth App 등록

GitHub의 Settings → Developer settings → OAuth Apps에서 앱을 등록합니다. 로컬 테스트 기준 값:

- Homepage URL: `http://localhost:3000`
- Authorization callback URL: `http://localhost:3000/api/auth/github/callback`

Client ID와 Client secret을 발급합니다. Secret은 저장소에 커밋하거나 채팅에 공유하지 마세요. 실제 배포에는 HTTPS 도메인에 맞는 별도 OAuth App과 callback 설정을 사용해야 합니다.

## 2. PostgreSQL 및 마이그레이션

[로컬 DB 실행 안내](database-local.md)를 따라 DB를 시작하고 `DATABASE_URL`과 `PGPASSWORD`를 설정합니다. `services/api`에서 실행합니다.

```bash
go run ./cmd/migrate
```

마이그레이션 명령을 다시 실행하면 신규 `0002_auth_sessions.sql`이 적용됩니다. 기존 SQL을 수동 적용해 이력이 없는 DB는 안내문의 주의 사항을 확인하세요.

## 3. API 실행

같은 터미널에서 로컬 테스트용 OAuth App 설정을 입력합니다. `PUBLIC_BASE_URL`은 브라우저에서 실제로 접속하는 주소와 일치해야 합니다. localhost와 127.0.0.1은 다른 주소입니다.

```bash
export PUBLIC_BASE_URL='http://localhost:3000'
read -r -p 'GitHub Client ID: ' GITHUB_CLIENT_ID
read -rs -p 'GitHub Client secret: ' GITHUB_CLIENT_SECRET; echo
export GITHUB_CLIENT_ID GITHUB_CLIENT_SECRET
go run ./cmd/api
```

`DATABASE_URL`이 없거나 OAuth 설정이 일부만 있으면 API 시작이 실패합니다. 세 설정을 모두 비우면 GitHub 로그인 없이 기존 로컬 개발 모드로 동작합니다.

## 4. 웹 실행 및 확인

별도 터미널에서 `apps/web`으로 이동하여 `npm run dev`를 실행하고 `http://localhost:3000`에 접속합니다. GitHub 로그인 후 상단에서 사용자명과 Workspace를 확인하고 로그아웃합니다. 다른 포트에서 Next.js가 시작된다면 OAuth App callback URL과 `PUBLIC_BASE_URL`을 해당 주소로 변경하고 API를 재시작해야 합니다.

OAuth `state`와 PKCE를 검증하고 세션 쿠키는 HttpOnly·SameSite=Lax로 설정합니다. DB에는 세션 토큰의 해시만 저장하고 12시간 후 만료합니다. GitHub 액세스 토큰은 프로필 조회에만 사용하며 DB에 저장하지 않습니다. `https` 주소를 사용하면 쿠키에 Secure가 추가됩니다.

현재 구현은 학습·로컬 검증 단계입니다. 사용자별 클러스터 수집 결과 격리, 세션 정리 정책, 로그인 속도 제한, HTTPS 배포 및 운영 보안 검증은 아직 필요합니다. 만료된 세션과 로그인 시도 레코드는 현재 자동 삭제되지 않습니다.
