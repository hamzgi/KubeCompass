# 로컬 PostgreSQL 개발 환경

이 환경은 로컬 개발 전용입니다. 기존 Minikube나 Kubernetes 리소스를 변경하지 않습니다. 현재 API에는 DB 연결, 로그인, 사용자별 접근 제어가 아직 구현되어 있지 않습니다. 인터넷에 공개하지 마세요.

## 시작

Docker Desktop을 실행한 뒤 저장소 루트의 Git Bash에서 실행합니다. 비밀번호는 예시를 그대로 사용하지 말고 로컬 개발용으로 정하세요. DB 포트는 로컬에서만 접근 가능한 `127.0.0.1:15432`입니다.

```bash
export KUBECOMPASS_DB_PASSWORD='여기에_로컬_개발용_비밀번호'
docker compose -f compose.db.yaml up -d
docker compose -f compose.db.yaml ps
```

DB가 `healthy`가 될 때까지 기다립니다. 비밀번호 환경 변수는 같은 터미널에서 아래 Compose 명령을 실행하는 동안 유지해야 합니다. `POSTGRES_PASSWORD`는 **빈 데이터 볼륨을 처음 초기화할 때만** 적용됩니다. 이후 환경 변수만 바꿔도 기존 DB 비밀번호는 변경되지 않습니다.

## 첫 마이그레이션

아래 명령은 **새로 만든 빈 개발 데이터베이스에 한 번만** 실행합니다. 현재는 마이그레이션 이력 관리 및 자동 업데이트가 구현되지 않아 중복 적용 시 실패합니다. 기존 운영 DB에 사용하지 마세요.

```bash
docker compose -f compose.db.yaml exec -T postgres psql -v ON_ERROR_STOP=1 -U kubecompass -d kubecompass -f /kubecompass/migrations/0001_identity_and_workspaces.sql
```

생성 결과는 다음 명령으로 확인합니다.

```bash
docker compose -f compose.db.yaml exec -T postgres psql -U kubecompass -d kubecompass -c '\dt'
```

SQL 제약 조건 테스트는 테스트용 UUID를 삽입한 뒤 롤백합니다. 반드시 새 개발 DB에서 실행하세요.

```bash
docker compose -f compose.db.yaml exec -T postgres psql -v ON_ERROR_STOP=1 -U kubecompass -d kubecompass -f /kubecompass/migrations/tests/0001_identity_and_workspaces.sql
```

테스트는 데이터 모델의 중복·외래 키·역할 제약만 검증합니다. 서로 다른 사용자의 접근 차단, 인증, 마이그레이션 자동화는 별도로 구현하고 테스트해야 합니다.

## 중지와 재시작

```bash
docker compose -f compose.db.yaml stop
docker compose -f compose.db.yaml start
```

중지해도 이름 있는 볼륨의 데이터는 유지됩니다. 볼륨 삭제 명령은 포함하지 않았습니다. 포트가 이미 사용 중이면 `compose.db.yaml`의 호스트 포트를 변경하세요.
