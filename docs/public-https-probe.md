# 공개 HTTPS 인증서 검증

이 구성은 공인 인증서 발급과 HTTPS 연결만 확인하는 임시 검증입니다. Caddy가 고정된 문구를 반환하며 KubeCompass 웹, API, 데이터베이스와 연결하지 않습니다. 이 구성의 성공은 GitHub 로그인이나 서비스의 공개 준비가 완료되었다는 뜻이 아닙니다.

도메인의 A/AAAA 레코드와 서버 주소, 인스턴스의 80·443 포트 사용 여부를 확인합니다. 자동 할당된 EC2 공인 IP는 인스턴스를 중지하고 다시 시작하면 바뀔 수 있습니다. 검증이 시작되면 인증기관에서 도메인으로 접근할 수 있도록 보안 그룹에 TCP 80과 443을 허용해야 합니다. SSH 22번은 열 필요가 없습니다. 서버에서 다른 서비스가 같은 포트를 사용하고 있다면 진행하지 않습니다.

`compose.central-tls-probe.yaml`과 `deploy/central/Caddyfile.probe`를 같은 저장소 버전으로 서버에 준비합니다. 파일 내용이 변경되지 않았는지 확인한 뒤 해당 저장소 루트에서 다음을 실행합니다. 인증서 발급의 실패를 반복하면 인증기관의 제한에 걸릴 수 있으므로 DNS와 네트워크를 먼저 확인합니다.

```bash
export KUBECOMPASS_PROBE_DOMAIN=kubecompass.hamzgi.store
sudo --preserve-env=KUBECOMPASS_PROBE_DOMAIN docker compose -p kubecompass-tls-probe -f compose.central-tls-probe.yaml config -q
# 80/443을 허용하고 접근 경로가 준비된 다음에만 실행합니다.
sudo --preserve-env=KUBECOMPASS_PROBE_DOMAIN docker compose -p kubecompass-tls-probe -f compose.central-tls-probe.yaml up -d
```

외부 클라이언트에서 `https://kubecompass.hamzgi.store`에 접속해 인증서 호스트 이름과 신뢰 체인을 검증하고, `KubeCompass HTTPS probe`가 반환되는지 확인합니다. HTTP 접속은 HTTPS로 리디렉션되어야 합니다. 인증서 오류를 무시하는 옵션은 사용하지 않습니다. 공인 인증서와 HTTPS 연결 방식은 [Caddy 자동 HTTPS 문서](https://caddyserver.com/docs/automatic-https)를 참고하세요.

검증 후 프록시를 중지하려면 같은 환경 변수와 프로젝트 이름을 사용합니다. 아래 명령은 컨테이너를 중지·제거하지만 인증서 데이터 볼륨은 제거하지 않습니다. 필요하지 않은 80·443 보안 그룹 규칙도 별도로 닫습니다.

```bash
sudo --preserve-env=KUBECOMPASS_PROBE_DOMAIN docker compose -p kubecompass-tls-probe -f compose.central-tls-probe.yaml down
```

실제 서비스 공개 전에는 별도 운영 비밀값, GitHub OAuth 콜백, DB 백업·복구, 접근 제어 및 요청 제한을 점검해야 합니다. 임시 프록시의 인증서 데이터와 서비스의 영구 데이터는 별도로 관리합니다.
