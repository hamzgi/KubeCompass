# Agent 등록 및 생존 신호: 로컬 개발용

이 단계에서 Agent는 등록과 30초 간격 생존 신호만 수행합니다. Kubernetes API 조회, 분석 데이터 전송, Helm Chart와 AWS 배포는 **아직 구현되지 않았습니다**. 로컬 테스트 시 Agent는 Pod가 아니라 PC에서 직접 실행됩니다.

현재 클러스터 조회 API는 인증이 없고, 인증 정보 수명·정리·로그·속도 제한 등도 운영 검증이 필요합니다. 이 개발 환경을 인터넷에 공개하지 마세요. `kc_reg_` 등록 토큰과 `kc_agent_` 자격 증명은 비밀번호처럼 취급하고 Git·채팅·스크린샷에 남기지 마세요.

## API 업데이트

GitHub·DB 환경 변수가 설정된 기존 API 터미널에서 API를 중지하고 다음을 순서대로 실행합니다.

```bash
go run ./cmd/migrate
go run ./cmd/api
```

마이그레이션은 새 `0003_agent_enrollment.sql`을 적용합니다. 실행 중인 기존 API는 새로운 엔드포인트를 자동으로 반영하지 않으므로 재시작해야 합니다. 기존 DB 이력이 없는 수동 마이그레이션은 [DB 안내](database-local.md)의 주의 사항을 확인합니다.

## 로컬 테스트

1. GitHub로 로그인한 홈에서 클러스터 이름을 등록합니다.
2. 해당 클러스터의 **등록 토큰 발급**을 누릅니다. 토큰은 10분간 유효하며 한 번만 사용됩니다. 재발급하면 이전 미사용 토큰은 폐기됩니다.
3. 별도의 Git Bash 터미널에서 아래 명령을 실행합니다. 등록 토큰을 붙여 넣어도 입력 화면에는 나타나지 않습니다.

```bash
cd ~/Desktop/멋사/KubeCompass/services/api
mkdir -p "$HOME/.kubecompass-agent/minikube"
export AGENT_API_URL='http://127.0.0.1:8080'
export AGENT_CREDENTIAL_FILE="$HOME/.kubecompass-agent/minikube/credential.json"
read -rs -p 'Agent 등록 토큰: ' AGENT_REGISTRATION_TOKEN; echo; export AGENT_REGISTRATION_TOKEN
```

토큰 입력 후 실행합니다.

```bash
go run ./cmd/agent
```

4. 홈의 **목록 새로고침**을 누르면 Agent 등록 및 마지막 신호 시간을 확인할 수 있습니다. 이는 Agent가 인증해 신호를 보냈다는 뜻이며 Kubernetes 연결·리소스 수집이 정상이라는 뜻은 아닙니다.
5. Agent를 중지하려면 Agent 터미널에서 `Ctrl+C`를 누릅니다. 다시 시작할 때 같은 자격 증명 파일을 사용하면 일회용 등록 토큰 없이 실행됩니다. 파일은 로컬의 비밀 정보이며 외부 공유·Git 커밋을 피하세요. 각 클러스터는 별도 경로를 사용해야 합니다.

기존 Agent가 등록된 클러스터의 토큰을 재발급해도 기존 Agent는 즉시 폐기되지 않습니다. 새 Agent가 해당 토큰으로 **등록에 성공하는 순간** 기존 자격 증명이 폐기됩니다. 인증 폐기 버튼은 현재 Agent와 아직 사용하지 않은 등록 토큰을 함께 무효화합니다. Agent 재등록에는 빈 새 자격 증명 파일 경로와 새 토큰을 사용하세요.

Agent가 등록 응답을 받지 못했거나 응답 후 파일 저장에 실패한 경우 서버에서는 토큰이 이미 소비됐을 수 있습니다. 이때는 화면에서 새 토큰을 발급받고 빈 자격 증명 파일 경로로 다시 등록해야 합니다. 이미 다른 클러스터에 쓰는 자격 증명 파일을 덮어쓰지 마세요.

## 보안 및 제한

- 브라우저 사용자의 owner/admin 멤버십과 Origin을 확인한 후 해당 클러스터 토큰을 발급·폐기합니다.
- 토큰과 Agent 자격 증명은 DB에 해시만 저장합니다. 단일 클러스터당 Agent 자격 증명은 하나이며, 다른 클러스터 ID를 Agent가 지정할 수 없습니다.
- 일회성 교환은 DB 트랜잭션과 잠금으로 처리합니다. 서버의 자격 증명 응답은 한 번만 제공됩니다.
- Agent 자격 증명 파일은 Unix 계열에서 소유자 전용 권한으로 생성하며, 실행 환경도 해당 파일에 대한 접근을 제한해야 합니다. 파일이 소실되면 재등록이 필요합니다.
- HTTPS가 아닌 주소는 로컬호스트만 허용합니다. 실제 배포 시 TLS, 자격 증명 저장·교체, 감사 로그, 속도 제한, 데이터 보존과 Agent 설치 절차를 별도로 검증해야 합니다.
- 남은 기능: Kubernetes API를 통한 읽기 전용 수집, 결과 업로드 및 Workspace/Cluster별 저장·조회, Helm·이미지 배포, 실제 Kubernetes 환경 검증.
