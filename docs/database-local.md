# 로컬 PostgreSQL 개발 환경

이 환경은 로컬 개발 전용입니다. 기존 Minikube나 Kubernetes 리소스를 변경하지 않습니다. API의 DB 연결 확인과 사용자·Workspace 내부 저장 로직은 구현되어 있지만 로그인 및 외부 API의 사용자별 접근 제어는 아직 구현되어 있지 않습니다. 인터넷에 공개하지 마세요.

## 시작

Docker Desktop을 실행한 뒤 저장소 루트의 Git Bash에서 실행합니다. 비밀번호는 예시를 그대로 사용하지 말고 로컬 개발용으로 정하세요. DB 포트는 로컬에서만 접근 가능한 `127.0.0.1:15432`입니다.

```bash
read -rs -p '로컬 DB 비밀번호: ' KUBECOMPASS_DB_PASSWORD; echo
export KUBECOMPASS_DB_PASSWORD
docker compose -f compose.db.yaml up -d
docker compose -f compose.db.yaml ps
```

DB가 `healthy`가 될 때까지 기다립니다. 비밀번호 환경 변수는 같은 터미널에서 아래 Compose 명령을 실행하는 동안 유지해야 합니다. `POSTGRES_PASSWORD`는 **빈 데이터 볼륨을 처음 초기화할 때만** 적용됩니다. 이후 환경 변수만 바꿔도 기존 DB 비밀번호는 변경되지 않습니다.

## 마이그레이션 및 API DB 연결

처음에는 **빈 개발 데이터베이스**를 사용하세요. 마이그레이션 명령은 이력과 파일의 체크섬을 저장하므로 다시 실행할 수 있습니다. 스키마 변경은 API 시작 시 자동으로 실행되지 않습니다.

기존에 이전 안내에 따라 SQL을 수동 적용한 DB는 마이그레이션 이력이 없으므로 자동으로 기존 테이블을 인수하지 않습니다. 오류가 발생하면 데이터를 삭제하거나 이력을 임의로 추가하지 말고, DB 상태를 확인한 뒤 별도 이전 절차를 결정하세요.

```bash
export PGPASSWORD="$KUBECOMPASS_DB_PASSWORD"
export DATABASE_URL='postgres://kubecompass@127.0.0.1:15432/kubecompass?sslmode=disable'
cd services/api
go run ./cmd/migrate
go run ./cmd/api
```

위의 `sslmode=disable`은 로컬 개발용입니다. API가 실행 중인 동안 다른 터미널에서 `curl http://127.0.0.1:8080/readyz`를 실행하면 클러스터와 DB 연결을 함께 확인합니다. 이 응답은 데이터 저장이나 사용자 인증을 의미하지 않습니다. `DATABASE_URL`이 없으면 기존처럼 DB 없이 로컬 클러스터를 조회합니다.

생성 결과는 저장소 루트의 별도 터미널에서 확인합니다. 이 터미널에도 `KUBECOMPASS_DB_PASSWORD`를 설정해야 합니다.

```bash
docker compose -f compose.db.yaml exec -T postgres psql -U kubecompass -d kubecompass -c '\dt'
```

SQL 제약 조건 테스트는 테스트용 UUID를 삽입한 뒤 롤백합니다. 반드시 새 개발 DB에서 실행하세요.

```bash
docker compose -f compose.db.yaml exec -T postgres psql -v ON_ERROR_STOP=1 -U kubecompass -d kubecompass -f /kubecompass/migrations/tests/0001_identity_and_workspaces.sql
```

테스트는 데이터 모델의 중복·외래 키·역할 제약만 검증합니다. 서로 다른 사용자의 접근 차단과 인증은 별도로 구현하고 테스트해야 합니다. Go 통합 테스트는 `TEST_DATABASE_URL`이 가리키는 DB에 테이블을 생성하므로 반드시 비어 있는 폐기 가능한 테스트 DB에서만 실행합니다.

## 중지와 재시작

```bash
docker compose -f compose.db.yaml stop
docker compose -f compose.db.yaml start
```

중지해도 이름 있는 볼륨의 데이터는 유지됩니다. 볼륨 삭제 명령은 포함하지 않았습니다. 포트가 이미 사용 중이면 `compose.db.yaml`의 호스트 포트를 변경하세요.
