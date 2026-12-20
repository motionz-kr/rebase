# SSM 터널 고아 프로세스 정리

## 배경 (2026-12-20 관찰)

- 이 맥에 `aws ssm start-session`(PID 58190)과 `session-manager-plugin`(PID 59183)이 4일 넘게 남아 있었다.
  부모는 launchd(엔진이 먼저 죽음), AWS 세션은 12-15 10:31(UTC)에 이미 종료, 플러그인의 웹소켓은 CLOSED,
  로컬 IP 는 당시 192.168.0.113 → 지금 192.168.68.111(네트워크 변경), 로컬 포트 65175 는 계속 LISTEN.
- AWS API 종료(TerminateSession)와 20분 유휴 종료 모두에서 플러그인은
  `Exiting session with sessionId: …` 를 출력하고 스스로 끝난다(12-20 실측). 정상 종료는 문제없다.
- 현재 정리는 엔진이 살아서 `Close`/`CloseProfile`/`stop` 을 부를 때만 동작한다.
  엔진이 SIGKILL·충돌·SIGHUP 으로 끝나면 AWS CLI 프로세스 그룹(Setpgid)이 고아로 남는다.

## 범위

- 이번: 엔진이 어떤 이유로 끝나도 그 엔진이 띄운 AWS CLI·플러그인이 남지 않게 한다(unix).
- 제외(후속 이슈): 네트워크 변경·절전으로 플러그인이 종료 통보를 못 받고 멈춘 터널을 같은 엔진이 재사용하는 문제.
  연결 오류만으로는 멈춘 터널과 DB·TLS 오류를 구분할 수 없고, 공유 터널을 닫으면 같은 프로필의 살아 있는
  수동 트랜잭션까지 끊는다. TCP 로 찔러 보는 확인은 운영 MySQL 에 인증 전 끊김을 만들어(#238) 금지다.

## 설계 — 엔진 생존 감시자(unix)

프로세스 구조: 엔진 → 감시자(자기 바이너리, **그룹 S 의 리더**) → AWS CLI → 플러그인. AWS CLI 와 플러그인은 새 그룹을 만들지
않고 감시자의 그룹 S 에 그대로 속한다. 감시자가 살아 있는 동안 그룹 ID 는 재사용될 수 없고, 한 번의 그룹 신호가 셋 모두에 닿는다.

- 엔진은 `os.Pipe()` 를 만들고 읽기 끝만 `ExtraFiles` 로 감시자에게 넘긴다. `Start` 직후 엔진 쪽 읽기 끝을 닫고,
  쓰기 끝은 세션이 끝날 때까지 엔진만 쥔다. 시작 실패 시 양쪽을 닫는다. 엔진이 어떻게 끝나든 커널이 쓰기 끝을 닫는다.
- 감시자 모드는 `main()` 첫 줄에서 `flag.Parse()`·SQLite·마이그레이션·Keychain·HTTP/MCP 초기화보다 먼저 분기한다.
  전용 인자, 환경 표지, 자기 그룹의 리더 여부, 제어 FD 가 읽기 모드 FIFO 인지가 모두 맞을 때만 동작하고 잘못된 호출은
  종료 코드 2 로 즉시 실패한다(감시자 전용 오류 메시지를 stderr 에 남긴다).
- 감시자는 제어 FD 에 CLOEXEC 를 걸어 AWS CLI·플러그인에 상속되지 않게 한다. AWS CLI 는 기존 경로·인수·환경 그대로,
  shell 없이 띄우고, stdout/stderr 는 감시자의 것(엔진으로 가는 전용 파이프)을 그대로 물려준다. 준비 메시지·SessionId 파싱은
  기존대로 엔진의 `sessionOutput` 이 한다. MCP stdin/JSON-RPC 와는 무관하다.
- 감시자 종료 절차(제어 FD EOF·CLI 선종료·신호 공통): 그룹 S 에 SIGTERM(감시자 자신은 Notify 로 받아 버린다 — Ignore 는
  자식에게 상속돼 CLI 의 정상 종료를 막는다) → CLI 종료 또는 1초 중 먼저(CLI 가 끝났으면 플러그인에게 200ms 더) →
  그룹 S 에 SIGKILL. 마지막 SIGKILL 이 감시자 자신도 끝낸다. 엔진은 종료 코드를 쓰지 않으므로 CLI 종료 코드는 전달하지 않는다.
  - 제어 FD 가 이미 EOF 면 CLI 를 띄우지 않고 끝난다. EOF 와 CLI 시작이 경합하면 방금 띄운 CLI 도 같은 절차로 정리한다.
  - CLI 가 먼저 끝나면 stdout 에 고정 표지 한 줄을 쓴 뒤 같은 절차로 남은 플러그인을 정리한다.
  - 제어 FD 읽기 오류가 EOF 가 아니면 stderr 에 한 줄을 남기고 같은 정리를 한다.
- 감시자는 SIGPIPE 를 `signal.Notify` 로 흡수한다(Ignore 는 자식에 상속). CLI 종료 표지 쓰기는 별도 고루틴에서 최대 100ms 만 기다리고,
  쓰기 실패·지연과 무관하게 정리 절차가 반드시 실행된다.
- 엔진은 감시자의 stdout/stderr 를 직접 만든 `os.Pipe` 쓰기 끝으로 넘기고 읽기 끝을 자기 고루틴으로 `sessionOutput` 에 복사한다.
  감시자 회수는 `cmd.Wait` 대신 세션 뮤텍스 아래 `wait4(WNOHANG)` 50ms 폴링이고, `reaped` 를 같은 뮤텍스 아래 기록한다.
  `stop()` 폴백의 그룹 SIGKILL 도 같은 뮤텍스를 잡고 `reaped==false` 일 때만 보내므로 회수 뒤 신호가 구조적으로 불가능하다.
  `done` 은 회수와 출력 복사 종료(최대 1초 상한) 뒤에 닫힌다. Windows 는 기존 `cmd.Wait` 를 쓴다.
- `ResolveEndpoint` 가 종료 중인(alive=false) 세션을 맵에서 지운 뒤 재시작 한도로 실패해도 그 세션의 `stop()` 을 호출한다.
- 엔진의 `stop()`: 쓰기 끝을 닫고 감시자 종료(`done`)를 약 2초 기다린다. 넘기면 그룹 S 전체(감시자·CLI·플러그인)를 SIGKILL 한다
  (감시자가 SIGSTOP 등으로 멈춰도 동일). 감시자가 아직 회수되지 않았을 때만 그룹 신호를 보낸다. 그 뒤 기존처럼 소유 SessionId 로
  원격 종료(최대 5초)를 한 번 시도한다. 여러 터널의 병렬 정리는 유지한다.
- 정리 중 재사용 방지: `sessionOutput` 이 감시자의 표지 또는 플러그인의 `Exiting session with sessionId:` 줄을 보면 "끝남"을
  세우고 `session.alive()` 는 `done` 이 닫혔거나 이 표시가 서면 false 다(`done` 은 프로세스 회수·출력 처리 완료 의미 유지).
  AWS 가 세션을 끝낸 경우(TerminateSession·유휴 종료)도 즉시 재사용을 막는다.
- 엔진이 강제 종료된 경로에서는 원격 종료를 하지 않는다. 플러그인이 끝나면 AWS 세션은 유휴 종료(기본 20분)로 끝난다.
- 종료 시간 예산: 터널 manager 의 `Close()` 는 SSM·SSH·Cloud SQL 정리를 병렬로 실행한다.
- Windows 는 기존 `taskkill /T /F` 경로를 유지하고, 엔진 강제 종료 시 정리 보장은 unix 범위로 문서에 적는다.
- 한계: 감시자 자체가 SIGKILL·OOM 으로 죽으면 정리를 보장하지 못한다.

## 시험

- 단위(실제 하위 프로세스, 테스트 바이너리를 `-test.run` 으로 재실행해 운영과 같은 감시자 함수 호출):
  - 정상 `CloseProfile`/`Close` 로 SIGTERM 무시 플러그인까지 정리, 여러 터널 동시 정리 시간 기준 유지.
  - CLI 선종료 시 플러그인 정리와 표지 출력(장애 주입은 감시자가 아니라 대역 CLI PID 에).
  - 시작 도중 엔진 역할 프로세스 SIGKILL, 준비 완료 뒤 SIGKILL → 감시자·CLI 대역·별도 플러그인 대역이 각각 사라지고 포트가 닫힌다.
  - 감시자를 SIGSTOP 한 채 CloseProfile → 2초 폴백이 그룹 전체를 강제 종료한다.
  - EOF 가 CLI 시작 직전·직후와 겹쳐도(감시자 시험용 게이트) 남는 프로세스가 없다.
  - CLI 선종료·`Exiting session` 출력 뒤에는 기존 endpoint 를 재사용하지 않는다.
  - 잘못된 감시자 호출(제어 FD 없음)은 즉시 실패.
  - 기존 SSM 시험(준비 감지 무접속, 재사용, 원격 종료, 백오프, 1129) 회귀 없음.
- E2E(`apps/desktop/e2e/ssm.spec.ts`): 격리된 AWS 대역으로 MCP 엔진을 SIGKILL 하면 그 엔진의 대역 리스너와 자식만 사라지고,
  다른 엔진의 터널은 유지되며, MCP stdout 이 JSON-RPC 만 담는다.

## 문서

- `docs/ssm-connections.md`: "TCP 연결 가능 여부를 확인" 문구를 실제 동작(플러그인 준비 출력으로 확인)으로 바로잡고,
  엔진 강제 종료 시 로컬 정리(unix)·원격 세션은 유휴 종료로 끝남·Windows 범위·멈춘 터널 재사용 한계를 적는다.
