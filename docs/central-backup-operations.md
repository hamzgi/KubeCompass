# 중앙 DB 백업 운영

중앙 PostgreSQL의 사용자·클러스터·점검 데이터는 민감할 수 있습니다. 이 백업은 EC2의 암호화된 디스크에 임시 덤프를 만들고 인스턴스 역할을 사용해 전용 S3 버킷에 SSE-S3로 저장합니다. 별도 클라이언트 측 암호화는 적용하지 않습니다. Secrets 파일, PostgreSQL 역할과 비밀번호는 덤프에 포함되지 않으므로 별도로 복구해야 합니다.

`backup-central-boto3.py`는 기존 EC2의 Python 3, boto3, Docker 및 제한된 S3 권한이 필요합니다. 형식 점검, SHA-256, S3 저장 길이·체크섬·암호화를 확인하고 임시 파일을 삭제합니다. 각 객체는 별도 이름과 조건부 쓰기를 사용합니다. 업로드 중 또는 검증 후 실패하면 S3에 객체가 남을 수 있습니다. 단일 업로드 제한은 5 GiB입니다.

## 정기 실행과 상태 확인

제공된 systemd 타이머는 UTC 18:30, 한국 시간 매일 새벽 03:30에 실행합니다. 서버가 꺼져서 실행을 놓치면 부팅 후 보충 실행합니다. 서비스가 이미 실행 중일 때 중복 백업은 잠금으로 차단합니다. 구성값은 서버의 `/etc/kubecompass-central/backup.env`에 두며 여기에 암호나 토큰을 넣지 않습니다. `AWS_DEFAULT_REGION`, `KUBECOMPASS_BACKUP_CONTAINER`, `KUBECOMPASS_BACKUP_BUCKET`, `KUBECOMPASS_BACKUP_SCRATCH`를 지정합니다.

```bash
sudo systemctl list-timers --all kubecompass-backup.timer
sudo systemctl status kubecompass-backup.timer kubecompass-backup.service
sudo journalctl -u kubecompass-backup.service -n 30 --no-pager
sudo systemctl start kubecompass-backup.service
```

`systemctl` 및 journal은 확인 수단이며 자동 장애 알림은 아닙니다. 실패를 놓치지 않으려면 별도의 알림이 필요합니다. 타이머가 활성화되어 있다는 사실만으로 실제 백업 성공이 보장되지는 않습니다.

자동 삭제·보존 기간은 설정하지 않았습니다. 버전 관리된 S3 객체가 쌓이면 저장 및 요청 비용이 증가할 수 있습니다. 접근 권한과 보존 기간은 따로 정해야 합니다.

## 복구 확인과 주의사항

복구 검증은 S3에서 다운로드한 백업을 네트워크가 차단된 별도의 일회용 PostgreSQL에 복원하고 구조와 데이터 존재 여부를 확인합니다. 실제 서비스 DB를 덮어쓰지 않습니다. 운영 복구에는 DB 역할, 권한, 서비스 설정 및 Secrets 복원과 로그인·Agent 연동 검증이 추가로 필요합니다. 과거 백업에는 이후 폐기된 세션이나 Agent 인증이 포함될 수 있으므로 운영 복구 시 인증 무효화 계획도 필요합니다. 정기 복구 검증과 외부 알림은 별도 작업입니다.
