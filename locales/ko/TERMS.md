# 한국어: 용어와 문체

Rclone UI의 용어를 어떻게 옮기는지 정리해 앱 전체에서 같은 말을 쓰도록 합니다. 공통 규칙은
`locales/README.md`에 있습니다.

## 문체

- 문장은 “-습니다”, 안내와 요청은 “-하세요”로 씁니다. 버튼과 메뉴는 명사형으로 짧게 씁니다
  (“복사 시작”, “마운트 해제”).
- “당신”은 쓰지 않습니다. 영어를 단어대로 옮기지 말고 뜻을 옮깁니다.
- 값 뒤의 조사는 되도록 피하고, 피할 수 없으면 “을(를)”, “이(가)”, “(으)로”로 씁니다.
- 숫자와 단위는 붙여 씁니다(“파일 3개”, “5분 전”). 복수형은 하나(`other`)뿐입니다.
- 원본과 대상은 “{from} → {to} 복사”처럼 화살표로, 양방향은 “↔”로 나타냅니다.
- 옮기지 않는 말: Rclone UI, rclone, WinFsp, 저장 서비스 이름, rclone 옵션과 값, 경로.

## 용어

| 영어 | 한국어 | 참고 |
|---|---|---|
| remote | 리모트 | |
| mount / unmount | 마운트 / 마운트 해제 | |
| mount point | 마운트 위치 | |
| automount | 자동 마운트 | |
| serve | 서버 | 동사는 “제공”. |
| sync | 동기화 | |
| bisync | 양방향 동기화 | |
| copy / move / delete | 복사 / 이동 / 삭제 | |
| purge | 완전 삭제 | 폴더와 그 안의 모든 항목을 삭제. |
| transfer | 전송 | |
| template | 템플릿 | |
| watcher | 감시 | |
| schedule | 예약 | |
| Commander | 파일 관리자 | |
| launcher | 실행기 | |
| history | 기록 | |
| dry run / preview | 시험 실행 / 미리보기 | |
| baseline | 기준선 | |
| resync / merge | 재동기화 / 합치기 | |
| force | 강제 실행 | 옵션 이름을 가리키면 `force`. |
| source / destination | 원본 / 대상 | |
| config (rclone) | 설정 파일 | 옵션 그룹 Config는 “일반”. |
| settings | 설정 | |
| filters / metadata | 필터 / 메타데이터 | |
| flag / option | 플래그 / 옵션 | |
| favorites | 즐겨찾기 | |
| wizard | 마법사 | |
| agent / token | 에이전트 / 토큰 | |
