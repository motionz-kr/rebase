# Changelog

## [0.40.7](https://github.com/motionz-kr/rebase/compare/v0.40.6...v0.40.7) (2026-12-20)


### Bug Fixes

* **ssm:** 엔진이 강제 종료돼도 SSM 터널 프로세스가 남지 않게 감시 ([958d097](https://github.com/motionz-kr/rebase/commit/958d097e655555b34b10026a9594e2d430e81bc6))
* **ssm:** 엔진이 강제 종료돼도 SSM 터널 프로세스가 남지 않게 감시 ([505b61f](https://github.com/motionz-kr/rebase/commit/505b61fcb71c484b974217754fa0b48d96227174))

## [0.40.6](https://github.com/motionz-kr/rebase/compare/v0.40.5...v0.40.6) (2026-12-12)

**macOS 사용자는 업데이트 전에 확인해 주세요.** 이번 버전은 Apple Silicon Mac에서 macOS 13 이상이 필요합니다. macOS 12에서는 새 버전이 자동으로 제공되지 않습니다.

### Bug Fixes

* Electron을 45.7.0으로 업데이트하고 Rebase의 메인 창에서만 앱 기능을 호출할 수 있도록 제한했습니다. ([#248](https://github.com/motionz-kr/rebase/pull/248))
* Windows에서 드라이브 문자가 포함된 SQLite 파일을 열거나 앱의 연결 정보를 불러오지 못하던 문제를 수정했습니다. ([52da08a](https://github.com/motionz-kr/rebase/commit/52da08abeeecb6d101ab639593a4feaf8ee31abb))

## [0.40.5](https://github.com/motionz-kr/rebase/compare/v0.40.4...v0.40.5) (2026-12-07)


### Bug Fixes

* **mcp:** 읽기 쿼리 실행 시간 상한 적용 ([fe4cf63](https://github.com/motionz-kr/rebase/commit/fe4cf639c2e47e73727dd47a59d714da8ce11267))

## [0.40.4](https://github.com/motionz-kr/rebase/compare/v0.40.3...v0.40.4) (2026-12-04)


### Bug Fixes

* **query:** 쿼리 실행 결과 표 표시 ([6ce4d08](https://github.com/motionz-kr/rebase/commit/6ce4d087f2f41e83a41ebb5d2e39d84cadb46b85))
* **query:** 쿼리 실행 결과 표 표시 ([89c3fb0](https://github.com/motionz-kr/rebase/commit/89c3fb081d01a188db24ff9e1b8af79d555fbe64))

## [0.40.3](https://github.com/motionz-kr/rebase/compare/v0.40.2...v0.40.3) (2026-11-25)


### Bug Fixes

* **mcp:** preserve MySQL SSM host blocks across tool calls ([0c15792](https://github.com/motionz-kr/rebase/commit/0c15792e98263b9d7c8468ac1a83b85c6642bf06)), closes [#238](https://github.com/motionz-kr/rebase/issues/238)

## [0.40.2](https://github.com/motionz-kr/rebase/compare/v0.40.1...v0.40.2) (2026-11-25)


### Bug Fixes

* **engine:** prevent SSM tunnel retries from aggravating MySQL host blocks ([98e1909](https://github.com/motionz-kr/rebase/commit/98e19098047d984c052fc69a51751d4db11b1a5b))
* **engine:** prevent SSM tunnel retries from aggravating MySQL host blocks ([7a0c80e](https://github.com/motionz-kr/rebase/commit/7a0c80e4d5c3f1dd8c116e55f446530133961002))

## [0.40.1](https://github.com/motionz-kr/rebase/compare/v0.40.0...v0.40.1) (2026-11-20)


### Bug Fixes

* **engine:** report affected rows for plain DML on Postgres and SQLite ([937b419](https://github.com/motionz-kr/rebase/commit/937b41922f9be6dee26d1873854d2f609148b631))
* **grid:** open the result export menu and add a UTF-8 BOM to CSV ([0806a82](https://github.com/motionz-kr/rebase/commit/0806a82b08153bf9a44551531b3c3922f5d18a48))
* **query:** fix result export menu and show applied row counts ([6bb97ae](https://github.com/motionz-kr/rebase/commit/6bb97ae7c3c29df63b9612ba9b327d341df1115b))
* **query:** show applied row counts for multi-statement runs and transactions ([05cdc49](https://github.com/motionz-kr/rebase/commit/05cdc49a3691e0e95b528e3ec3e6be2c758095c8))

## [0.40.0](https://github.com/motionz-kr/rebase/compare/v0.39.2...v0.40.0) (2026-11-20)


### Features

* **cloudsql:** build cloud-sql-proxy command and map startup errors ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([0dbb199](https://github.com/motionz-kr/rebase/commit/0dbb199be55a6b4ab466d31501087cc15df87441))
* **cloudsql:** Disconnect closes the profile's tunnel/proxy ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([41b6ca4](https://github.com/motionz-kr/rebase/commit/41b6ca467bd2c186e50860a6c61ae53462b4c154))
* **cloudsql:** manage cloud-sql-proxy lifecycle for connections ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([3ed0b18](https://github.com/motionz-kr/rebase/commit/3ed0b184c974fc1a8857de5414113782114bb971))
* **domain:** validate GCP Cloud SQL connection route ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([e9809a6](https://github.com/motionz-kr/rebase/commit/e9809a6121f992153225eb663a7dc4df30cadb2d))
* **engine:** connect GCP Cloud SQL through managed cloud-sql-proxy ([c0b6b26](https://github.com/motionz-kr/rebase/commit/c0b6b26c8c799aca32aa88ae691788746269a0e5))
* **renderer:** GCP Cloud SQL connection route form ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([7236cfa](https://github.com/motionz-kr/rebase/commit/7236cfa23f7534fda4dfab63fb41fb4edafacae4))
* **sqlite:** persist GCP Cloud SQL connection route ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([0bf053b](https://github.com/motionz-kr/rebase/commit/0bf053bd00ef41a51627b5e15c54e450758172f5))
* **sqlserver:** route connections through tunnel endpoints ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([8b1c3d2](https://github.com/motionz-kr/rebase/commit/8b1c3d2a31482db6e6636da8630c1464b1722230))


### Bug Fixes

* **cloudsql:** connection test uses ephemeral owner only when route differs ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([8b86857](https://github.com/motionz-kr/rebase/commit/8b86857c7598d4b2ed5b1cf677b16a0f25a2b9c9))
* **cloudsql:** own concurrent shutdown drains, keep readiness, curate cancel error ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([c002eab](https://github.com/motionz-kr/rebase/commit/c002eab5f8dd5c4699be44157cd590f22e0753be))
* **cloudsql:** tighten key-file error mapping and proxy search order ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([1a41bf2](https://github.com/motionz-kr/rebase/commit/1a41bf2f7098374cc91cef1baa04384f62f02a12))
* **engine:** any MySQL SET mentioning autocommit may commit pending work ([#234](https://github.com/motionz-kr/rebase/issues/234)) ([bebd995](https://github.com/motionz-kr/rebase/commit/bebd995b01465eabe487e9598b1e365212ecca00))
* **engine:** match autocommit SET boundaries without quote-aware parsing ([#234](https://github.com/motionz-kr/rebase/issues/234)) ([3bd468c](https://github.com/motionz-kr/rebase/commit/3bd468cabb2020d94ccc30cfca2323625106e245))
* **engine:** report lost query sessions instead of reusing dead connections ([#234](https://github.com/motionz-kr/rebase/issues/234)) ([3b62c8a](https://github.com/motionz-kr/rebase/commit/3b62c8a3a692184cd2ca07d18c34f27e40f2edcf))
* **engine:** treat cancelled and implicit commits as unknown outcomes, classify socket errors ([#234](https://github.com/motionz-kr/rebase/issues/234)) ([7e181f1](https://github.com/motionz-kr/rebase/commit/7e181f13bcbacb59097b33bd8e199d645878b700))
* **engine:** unknown COMMIT outcome, no SQL on lost cleanup, state on failed controls ([#234](https://github.com/motionz-kr/rebase/issues/234)) ([06526f4](https://github.com/motionz-kr/rebase/commit/06526f41328e7ee9e4c5ca3c3dc4adfc0f3af24f))
* **http:** test connection of a changed route never uses the saved profile's owner ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([0e6ef1f](https://github.com/motionz-kr/rebase/commit/0e6ef1f150de4cafa38f1b5d617466873f457d97))
* **query:** recover query tabs after their DB connection drops ([07c0dbd](https://github.com/motionz-kr/rebase/commit/07c0dbdeb6f61801c8ab1701669a3d0dc44af813))
* **renderer:** a discarded session also ends a paused script; docs for commit-unknown ([#234](https://github.com/motionz-kr/rebase/issues/234)) ([038bca2](https://github.com/motionz-kr/rebase/commit/038bca2aba72511ff2d8557b4ba0c75dd50afb6d))
* **renderer:** clear stale GCP config on route change and block TLS require for Cloud SQL ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([f735b10](https://github.com/motionz-kr/rebase/commit/f735b10b5b6f0ac90b210d63101c7a4fb14f543d))
* **renderer:** discard lost query sessions so the next run reconnects ([#234](https://github.com/motionz-kr/rebase/issues/234)) ([3042ec9](https://github.com/motionz-kr/rebase/commit/3042ec9b544ca36759c3d5fa7ffefcb6d5a275e9))
* **renderer:** stop scripts on a lost session and keep the rollback notice ([#234](https://github.com/motionz-kr/rebase/issues/234)) ([3b9a08a](https://github.com/motionz-kr/rebase/commit/3b9a08aec375f559844f31a67378f23eedf8370d))
* **tunnel:** close a profile's tunnels held by other routes on resolve ([#231](https://github.com/motionz-kr/rebase/issues/231)) ([531db04](https://github.com/motionz-kr/rebase/commit/531db047bb6d1bedbe79705d352619329532e65c))

## [0.39.2](https://github.com/motionz-kr/rebase/compare/v0.39.1...v0.39.2) (2026-11-19)


### Bug Fixes

* **query:** CTE 조회 결과 누락 및 SQL 키워드 오인 수정 ([05cdd86](https://github.com/motionz-kr/rebase/commit/05cdd86b19e518a9cf56a53ad06d79b9dd0404cc))
* **query:** preserve CTE results and distinguish SQL keywords from values ([878a0ed](https://github.com/motionz-kr/rebase/commit/878a0ed7ffdd5726b209680cb4eb5dd7b80be7d0))

## [0.39.1](https://github.com/motionz-kr/rebase/compare/v0.39.0...v0.39.1) (2026-10-28)


### Bug Fixes

* **query:** harden session IDs and regression fixtures ([c10df29](https://github.com/motionz-kr/rebase/commit/c10df29cc0a3228588ad0db5eb15f7996ee0b566))
* **query:** preserve console sessions and explicit transactions ([8be3ca0](https://github.com/motionz-kr/rebase/commit/8be3ca0be29442bafeaf0cc31cdc9994af0c4bce))
* **storage:** serialize metadata access and prevent SQLite busy errors ([d3a4e55](https://github.com/motionz-kr/rebase/commit/d3a4e55d3cd2a57f8fa687e3e84178de1b175025))

## [0.39.0](https://github.com/motionz-kr/rebase/compare/v0.38.0...v0.39.0) (2026-10-16)


### Features

* **grid:** support drag selection and TSV copy ([#218](https://github.com/motionz-kr/rebase/issues/218)) ([a992483](https://github.com/motionz-kr/rebase/commit/a992483f456d9cbe7d3a02c3d4d89b7f7f89efa5))

## [0.38.0](https://github.com/motionz-kr/rebase/compare/v0.37.0...v0.38.0) (2026-10-09)


### Features

* **db:** discover local databases and propose MCP registrations ([20596d8](https://github.com/motionz-kr/rebase/commit/20596d82a8d42aff8f8b1fd700972d1ff3848594))
* **db:** discover local databases and propose MCP registrations ([a8b8720](https://github.com/motionz-kr/rebase/commit/a8b8720a46a23473212af10478e9848564125fc0))
* **ssh:** SSH bastion 경유 데이터베이스 연결 지원 ([6532270](https://github.com/motionz-kr/rebase/commit/6532270f9afd5d3b3a73f374b8f1b25fb4305d8c))

## [0.37.0](https://github.com/motionz-kr/rebase/compare/v0.36.0...v0.37.0) (2026-10-02)


### Features

* **ui:** add query tab close context menu ([07e3c8d](https://github.com/motionz-kr/rebase/commit/07e3c8d27689379842221a3681b017661e40063f))
* **ui:** add query tab close context menu ([11b0811](https://github.com/motionz-kr/rebase/commit/11b0811fa31829856eb9fc3bacab85d9c8b6f35a))


### Bug Fixes

* **ssm:** terminate owned remote sessions during tunnel cleanup ([9a33b18](https://github.com/motionz-kr/rebase/commit/9a33b1884e4b0135200a13a712664cc8334d0f83))
* **ssm:** terminate owned remote sessions during tunnel cleanup ([#214](https://github.com/motionz-kr/rebase/issues/214)) ([7c63b3f](https://github.com/motionz-kr/rebase/commit/7c63b3f97dd0af930cb95d4a0d5ad8c497dc36a6))

## [0.36.0](https://github.com/motionz-kr/rebase/compare/v0.35.0...v0.36.0) (2026-10-01)


### Features

* **mcp:** unify database profiles in one MCP connection ([2107c05](https://github.com/motionz-kr/rebase/commit/2107c05951d40aa95b67e4d19b37adb7d48175ba))
* **mcp:** use one MCP server for all enabled database profiles ([#210](https://github.com/motionz-kr/rebase/issues/210)) ([bd55b89](https://github.com/motionz-kr/rebase/commit/bd55b896095a05ec3a86f6f1d76fade74f724157))

## [0.35.0](https://github.com/motionz-kr/rebase/compare/v0.34.1...v0.35.0) (2026-09-30)


### Features

* **ssm:** automate EC2 tunnels for database and MCP connections ([95ec8f2](https://github.com/motionz-kr/rebase/commit/95ec8f267842aeebe4f9f59b4d6156ebefa65775))
* **ssm:** automate EC2 tunnels for database and MCP connections ([#208](https://github.com/motionz-kr/rebase/issues/208)) ([cbf4660](https://github.com/motionz-kr/rebase/commit/cbf466030e8a05ad3ad57de6ddd20c6862d21057))

## [0.34.1](https://github.com/motionz-kr/rebase/compare/v0.34.0...v0.34.1) (2026-09-28)


### Bug Fixes

* **query:** repair SELECT* policy and rerun targeting ([2933cff](https://github.com/motionz-kr/rebase/commit/2933cff96f94f93c58a80e2fd4ad61bf60a3e77e))
* **query:** resolve SELECT* and Cmd+Enter edge cases ([53fdb81](https://github.com/motionz-kr/rebase/commit/53fdb81522bba24a153ac6c4c0b4154fd101657f))
* recover legacy connection credentials ([c61f90e](https://github.com/motionz-kr/rebase/commit/c61f90e44de94196429b18dc8e1f1a936e610390))
* recover legacy connection credentials ([86b3fb8](https://github.com/motionz-kr/rebase/commit/86b3fb81e10e5cf0e52ade6db5d462fb5cebe98d))

## [0.34.0](https://github.com/motionz-kr/rebase/compare/v0.33.0...v0.34.0) (2026-09-28)


### Features

* **ui:** resize query result columns independently ([1f65890](https://github.com/motionz-kr/rebase/commit/1f65890e4bf394eba6a73b01f158749e6ec8bd6b))
* **ui:** resize query result columns independently ([#202](https://github.com/motionz-kr/rebase/issues/202)) ([bb99a9b](https://github.com/motionz-kr/rebase/commit/bb99a9ba82884620de690202331b29d2bca0d57c))
* **ui:** resize query result columns independently ([#202](https://github.com/motionz-kr/rebase/issues/202)) ([bb99a9b](https://github.com/motionz-kr/rebase/commit/bb99a9ba82884620de690202331b29d2bca0d57c))

## [0.33.0](https://github.com/motionz-kr/rebase/compare/v0.32.0...v0.33.0) (2026-09-24)


### Features

* add per-connection MCP full write access ([a8c1965](https://github.com/motionz-kr/rebase/commit/a8c1965cf30b4f2117854a6487f78c0485ef654b))
* add per-connection MCP full write access ([73ac0e6](https://github.com/motionz-kr/rebase/commit/73ac0e656ff55728c1ef1427d8e4ba0bd26d9650))

## [0.32.0](https://github.com/motionz-kr/rebase/compare/v0.31.0...v0.32.0) (2026-09-22)


### Features

* add MCP write approval workflow ([67130a6](https://github.com/motionz-kr/rebase/commit/67130a6c4800ea12f3300f1af36e2a6e2b768ae2))
* add MCP write approval workflow ([565670a](https://github.com/motionz-kr/rebase/commit/565670a17bc74e4087986e5fbf4bf640830cd12a))

## [0.31.0](https://github.com/motionz-kr/rebase/compare/v0.30.0...v0.31.0) (2026-09-22)


### Features

* optimize MCP activity history ([aff5613](https://github.com/motionz-kr/rebase/commit/aff5613130f4d59923348ecdc911460362598d35))
* optimize MCP activity history ([344d6ef](https://github.com/motionz-kr/rebase/commit/344d6ef3e3421af55926f514d6d2954d959cf460))

## [0.30.0](https://github.com/motionz-kr/rebase/compare/v0.29.0...v0.30.0) (2026-09-22)


### Features

* expose full MCP results and activity history ([1dca631](https://github.com/motionz-kr/rebase/commit/1dca63118a1005c9a2fc959675db72feb5e26364))


### Bug Fixes

* satisfy renderer lint for MCP refresh effects ([5815a95](https://github.com/motionz-kr/rebase/commit/5815a9544626e56a8a37eea9b7be27289951e20b))
* satisfy renderer lint for MCP refresh effects ([6fd69a3](https://github.com/motionz-kr/rebase/commit/6fd69a30f207209697fd02f33e02f9dffab385a9))

## [0.29.0](https://github.com/motionz-kr/rebase/compare/v0.28.1...v0.29.0) (2026-09-21)


### Features

* isolate schema actions by query tab ([9f64549](https://github.com/motionz-kr/rebase/commit/9f645493009cf6d05064fc7458583d267aa2fef3))

## [0.28.1](https://github.com/motionz-kr/rebase/compare/v0.28.0...v0.28.1) (2026-09-21)


### Bug Fixes

* preserve connection credentials on profile edits ([05ac00b](https://github.com/motionz-kr/rebase/commit/05ac00bfb4e8a005d8a6b78bbe72650cba10681e))
* preserve connection credentials on profile edits ([4f06343](https://github.com/motionz-kr/rebase/commit/4f063432ec35a40de9fc04312c446d23e2fc059a))

## [0.28.0](https://github.com/motionz-kr/rebase/compare/v0.27.1...v0.28.0) (2026-09-21)


### Features

* DataGrip 스타일 쿼리탭 세션 격리 ([#186](https://github.com/motionz-kr/rebase/issues/186)) ([67945a2](https://github.com/motionz-kr/rebase/commit/67945a2098f2cbdb6a2485f52d34693ef903b2c9))
* improve connection session lifecycle ([920b72c](https://github.com/motionz-kr/rebase/commit/920b72c3ef85658db98d9db99137e0f0050c2120))
* improve connection session lifecycle ([02c6d39](https://github.com/motionz-kr/rebase/commit/02c6d39ced25f94f3343d5497eccc151c7959928))
* 세션 관리 및 쿼리탭 복원 ([#187](https://github.com/motionz-kr/rebase/issues/187)) ([5bfdc1b](https://github.com/motionz-kr/rebase/commit/5bfdc1b588f2b7dba81093bf74c214429757ec04))


### Bug Fixes

* make schema diagnostics advisory ([8229bd1](https://github.com/motionz-kr/rebase/commit/8229bd153226ef0b04f281767aa2910b9426b595))
* make schema diagnostics advisory ([15c2fc6](https://github.com/motionz-kr/rebase/commit/15c2fc63768a18037ff10f442ffd8ee09b8c9ac6))

## [0.27.1](https://github.com/motionz-kr/rebase/compare/v0.27.0...v0.27.1) (2026-09-21)


### Bug Fixes

* prevent false positive SQL diagnostics and respect schema visibility ([5c327ce](https://github.com/motionz-kr/rebase/commit/5c327ceaeb89efa4dec2b4f8731d7c5e5bd2fc43))
* streamline query risk confirmation ([5d537e0](https://github.com/motionz-kr/rebase/commit/5d537e0837202c210c0c7671eaa86d567b040f83))
* streamline query risk confirmation ([b510b93](https://github.com/motionz-kr/rebase/commit/b510b93df31fe06b8179b5a9c5a6421a49e5bd3d))

## [0.27.0](https://github.com/motionz-kr/rebase/compare/v0.26.0...v0.27.0) (2026-09-17)


### Features

* govern MCP access and activity ([631050a](https://github.com/motionz-kr/rebase/commit/631050a3fe7e2c1242eb0c837d97dd41f8d9d505))
* govern MCP access and activity ([995c301](https://github.com/motionz-kr/rebase/commit/995c3017e9fded8250c2e869cc2bbb1c9664777f))


### Bug Fixes

* ignore system catalogs in SQL diagnostics ([6ec9bb4](https://github.com/motionz-kr/rebase/commit/6ec9bb4f9366471d93f2f9359d359eb249634b47))
* ignore system catalogs in SQL diagnostics ([1aec08c](https://github.com/motionz-kr/rebase/commit/1aec08cd4843bece4826f5083f85f3c68d9a1789))
* remove redundant diagnostics escape ([4d22122](https://github.com/motionz-kr/rebase/commit/4d22122c30f4d4f0e6a61935764fe9974f70d7b9))
* satisfy MCP panel lint checks ([34049c4](https://github.com/motionz-kr/rebase/commit/34049c487901c46938f9e4adae62ef58e970319d))

## [0.26.0](https://github.com/motionz-kr/rebase/compare/v0.25.1...v0.26.0) (2026-09-17)


### Features

* bundle DataGrip-inspired query workflow ([6b269e6](https://github.com/motionz-kr/rebase/commit/6b269e6e514844d354a6cf0cadbd9515b285c5ad))
* bundle DataGrip-inspired query workflow ([b9d7893](https://github.com/motionz-kr/rebase/commit/b9d789371011c2d249244076520633c0e71d38b4))


### Bug Fixes

* **release:** bypass release-please on tag rebuilds ([cf06789](https://github.com/motionz-kr/rebase/commit/cf067894f95fa0aecb98314e445b3ea272871cad))
* **release:** bypass release-please on tag rebuilds ([a95f22d](https://github.com/motionz-kr/rebase/commit/a95f22d51152e1b59548e1b2923693cf5c058683))
* **release:** bypass release-please on tag rebuilds ([#174](https://github.com/motionz-kr/rebase/issues/174)) ([cf06789](https://github.com/motionz-kr/rebase/commit/cf067894f95fa0aecb98314e445b3ea272871cad))
* **release:** wrap selected platforms in matrix object ([e73e4b1](https://github.com/motionz-kr/rebase/commit/e73e4b17886d6f7a4c71ff5f981e23d2534020a4))
* **release:** wrap selected platforms in matrix object ([107fc14](https://github.com/motionz-kr/rebase/commit/107fc14bc0c261ed79dcc120a85a3b2a19f58165))
* **release:** wrap selected platforms in matrix object ([#173](https://github.com/motionz-kr/rebase/issues/173)) ([e73e4b1](https://github.com/motionz-kr/rebase/commit/e73e4b17886d6f7a4c71ff5f981e23d2534020a4))

## [0.25.1](https://github.com/motionz-kr/rebase/compare/v0.25.0...v0.25.1) (2026-09-15)


### Bug Fixes

* **query:** run the statement at the cursor ([#168](https://github.com/motionz-kr/rebase/issues/168)) ([9f81434](https://github.com/motionz-kr/rebase/commit/9f81434fc1df18af05374041cd86d3ed2aad528b))
* **query:** scope Cmd+Enter to cursor statement ([1754983](https://github.com/motionz-kr/rebase/commit/175498385c14ec6061a3b296f37065ec45f3bb70))

## [0.25.0](https://github.com/motionz-kr/rebase/compare/v0.24.3...v0.25.0) (2026-09-15)


### Features

* **ui:** show SQL statement execution status ([#166](https://github.com/motionz-kr/rebase/issues/166)) ([c8d0a0f](https://github.com/motionz-kr/rebase/commit/c8d0a0f5c78525c7eba5e3516533e71ce5a7474c))

## [0.24.3](https://github.com/motionz-kr/rebase/compare/v0.24.2...v0.24.3) (2026-09-14)


### Bug Fixes

* **ui:** preserve selected database in query editor ([#164](https://github.com/motionz-kr/rebase/issues/164)) ([b19bde8](https://github.com/motionz-kr/rebase/commit/b19bde86a385c8cd81053fc65b383c5c549c6f98))

## [0.24.2](https://github.com/motionz-kr/rebase/compare/v0.24.1...v0.24.2) (2026-09-14)


### Bug Fixes

* **release:** harden macOS artifacts and test gating ([b1f8f95](https://github.com/motionz-kr/rebase/commit/b1f8f957b3c9bd4e769925774d3c3a0c3a8063b6))

## [0.24.1](https://github.com/motionz-kr/rebase/compare/v0.24.0...v0.24.1) (2026-06-22)


### Bug Fixes

* **release:** update feed 404와 mac notarization 안정화 ([#142](https://github.com/motionz-kr/rebase/issues/142)) ([6f088cd](https://github.com/motionz-kr/rebase/commit/6f088cd60fe748698583c1c631fb8c209e9e1435))

## [0.24.0](https://github.com/motionz-kr/rebase/compare/v0.23.0...v0.24.0) (2026-06-22)


### Features

* **agent:** Agent 설정과 쿼리 라이브러리 개선 ([#140](https://github.com/motionz-kr/rebase/issues/140)) ([7c0d8c9](https://github.com/motionz-kr/rebase/commit/7c0d8c95170c6c80ab0da69ef5f3021033f5a71a))

## [0.23.0](https://github.com/motionz-kr/rebase/compare/v0.22.0...v0.23.0) (2026-06-12)


### Features

* Agent MCP 클라이언트 HTTP 전송 (Streamable HTTP) ([#36](https://github.com/motionz-kr/rebase/issues/36)) ([#134](https://github.com/motionz-kr/rebase/issues/134)) ([6a94492](https://github.com/motionz-kr/rebase/commit/6a944929dd5242b4379f5cbc5febc4447262ca6e))

## [0.22.0](https://github.com/motionz-kr/rebase/compare/v0.21.0...v0.22.0) (2026-06-09)


### Features

* **renderer:** 스키마 트리 수동 새로고침 (DB별 + 연결 전체) ([#128](https://github.com/motionz-kr/rebase/issues/128)) ([ef55274](https://github.com/motionz-kr/rebase/commit/ef55274950e3d15af665745c44bed378f4cadf30))

## [0.21.0](https://github.com/motionz-kr/rebase/compare/v0.20.0...v0.21.0) (2026-06-08)


### Features

* Agent stdio MCP 클라이언트 — 외부 도구 ([#36](https://github.com/motionz-kr/rebase/issues/36)) ([#126](https://github.com/motionz-kr/rebase/issues/126)) ([f1c3a51](https://github.com/motionz-kr/rebase/commit/f1c3a519647ddbf61cb18d29d6c209ccae10f532))

## [0.20.0](https://github.com/motionz-kr/rebase/compare/v0.19.0...v0.20.0) (2026-06-08)


### Features

* 도메인 이해 기반 DB Assistant ([#103](https://github.com/motionz-kr/rebase/issues/103)) ([#124](https://github.com/motionz-kr/rebase/issues/124)) ([cf54f5b](https://github.com/motionz-kr/rebase/commit/cf54f5b090ad974e19b8ef387c1cd234e949efb3))

## [0.19.0](https://github.com/motionz-kr/rebase/compare/v0.18.1...v0.19.0) (2026-06-07)


### Features

* 쿼리 결과 → 업무 문장 변환 (Result Narration) ([#104](https://github.com/motionz-kr/rebase/issues/104)) ([#122](https://github.com/motionz-kr/rebase/issues/122)) ([346ef52](https://github.com/motionz-kr/rebase/commit/346ef524c069a376e68f53a89054fa064c39f984))

## [0.18.1](https://github.com/motionz-kr/rebase/compare/v0.18.0...v0.18.1) (2026-06-07)


### Bug Fixes

* **renderer:** 다이얼로그·템플릿 UI 테마 토큰 정렬 ([#120](https://github.com/motionz-kr/rebase/issues/120)) ([d3aece6](https://github.com/motionz-kr/rebase/commit/d3aece61ab489909722d377b01ef7de23aad8659))

## [0.18.0](https://github.com/motionz-kr/rebase/compare/v0.17.1...v0.18.0) (2026-06-07)


### Features

* 반복 DB 업무 자동화 템플릿 ([#105](https://github.com/motionz-kr/rebase/issues/105)) ([#118](https://github.com/motionz-kr/rebase/issues/118)) ([7f2f6c7](https://github.com/motionz-kr/rebase/commit/7f2f6c7a405d8eabafd33a4f5e8760795bf315f0))

## [0.17.1](https://github.com/motionz-kr/rebase/compare/v0.17.0...v0.17.1) (2026-06-06)


### Bug Fixes

* **desktop:** Windows 아이콘 256x256 포함 ([#115](https://github.com/motionz-kr/rebase/issues/115)) ([eda23d7](https://github.com/motionz-kr/rebase/commit/eda23d796e85b958247d9022407bd27e7807d513))

## [0.17.0](https://github.com/motionz-kr/rebase/compare/v0.16.0...v0.17.0) (2026-06-06)


### Features

* 앱 로고·아이콘 + 라이트/다크/시스템 테마 ([#112](https://github.com/motionz-kr/rebase/issues/112)) ([1d96a44](https://github.com/motionz-kr/rebase/commit/1d96a444afb74b60ec5e56ab9ca45b018f7b8727))
* 운영 DB 안전 실행 모드 ([#102](https://github.com/motionz-kr/rebase/issues/102)) ([#114](https://github.com/motionz-kr/rebase/issues/114)) ([58084ca](https://github.com/motionz-kr/rebase/commit/58084cadb2d7edd0466f7db75093464c420cf512))

## [0.16.0](https://github.com/motionz-kr/rebase/compare/v0.15.0...v0.16.0) (2026-06-06)


### Features

* Redis·MongoDB에 내보내기·저장쿼리/히스토리·AI 어시스턴트 추가 ([#110](https://github.com/motionz-kr/rebase/issues/110)) ([2aee90e](https://github.com/motionz-kr/rebase/commit/2aee90e6c34637edf175d8267f823232677ada1d))

## [0.15.0](https://github.com/motionz-kr/rebase/compare/v0.14.1...v0.15.0) (2026-06-06)


### Features

* MongoDB 연결 지원 (engine expansion [#34](https://github.com/motionz-kr/rebase/issues/34)) ([#108](https://github.com/motionz-kr/rebase/issues/108)) ([0ccf08b](https://github.com/motionz-kr/rebase/commit/0ccf08bea862fa1df5056b7b36312c83ba7e458b))

## [0.14.1](https://github.com/motionz-kr/rebase/compare/v0.14.0...v0.14.1) (2026-06-06)


### Bug Fixes

* **renderer:** 테이블 DDL 다이얼로그 라벨↔입력창 정렬 ([#100](https://github.com/motionz-kr/rebase/issues/100)) ([e11e1cc](https://github.com/motionz-kr/rebase/commit/e11e1cc4b85607996dee655f1fe36f46bdde7d08))

## [0.14.0](https://github.com/motionz-kr/rebase/compare/v0.13.0...v0.14.0) (2026-06-05)


### Features

* SQL Server 연결 지원 (engine expansion [#34](https://github.com/motionz-kr/rebase/issues/34)) ([#98](https://github.com/motionz-kr/rebase/issues/98)) ([7f93f3d](https://github.com/motionz-kr/rebase/commit/7f93f3d13b88ab631b255be8e191ab25159bd1e7))

## [0.13.0](https://github.com/motionz-kr/rebase/compare/v0.12.1...v0.13.0) (2026-06-05)


### Features

* SQLite 연결 지원 (engine expansion [#34](https://github.com/motionz-kr/rebase/issues/34)) ([#96](https://github.com/motionz-kr/rebase/issues/96)) ([bcb5001](https://github.com/motionz-kr/rebase/commit/bcb500183e1385fb8298712923906bc9ac6ddd71))

## [0.12.1](https://github.com/motionz-kr/rebase/compare/v0.12.0...v0.12.1) (2026-06-05)


### Bug Fixes

* **update:** desktop updateEvents 테스트를 새 progress 형태에 맞춤 ([#94](https://github.com/motionz-kr/rebase/issues/94)) ([913b6e9](https://github.com/motionz-kr/rebase/commit/913b6e94a62b6763bd9291cbadba80a48d7fbc70))

## [0.12.0](https://github.com/motionz-kr/rebase/compare/v0.11.0...v0.12.0) (2026-06-05)


### Features

* **update:** 시작 시 자동 업데이트 다운로드 (진행바·용량·ETA) ([#92](https://github.com/motionz-kr/rebase/issues/92)) ([adb5335](https://github.com/motionz-kr/rebase/commit/adb53356b98ec0e9ffc5e8b133e02b6c0d791875))

## [0.11.0](https://github.com/motionz-kr/rebase/compare/v0.10.0...v0.11.0) (2026-06-05)


### Features

* **agent:** subscription OAuth login — Claude + Codex/ChatGPT (no API key, no CLI) ([#90](https://github.com/motionz-kr/rebase/issues/90)) ([7fb7378](https://github.com/motionz-kr/rebase/commit/7fb7378c91421084382a461fda205a5154a75582))
* **ui:** split the connection modal into tabs ([#89](https://github.com/motionz-kr/rebase/issues/89)) ([7f7f552](https://github.com/motionz-kr/rebase/commit/7f7f55262f4d0bcd80f9715906e69baa50e3ec62))

## [0.10.0](https://github.com/motionz-kr/rebase/compare/v0.9.1...v0.10.0) (2026-06-05)


### Features

* **ui:** connection create/edit form as a resizable modal ([#87](https://github.com/motionz-kr/rebase/issues/87)) ([dd24260](https://github.com/motionz-kr/rebase/commit/dd24260eee44e9ff1d0e3909cf8ee7101089c542))

## [0.9.1](https://github.com/motionz-kr/rebase/compare/v0.9.0...v0.9.1) (2026-06-05)


### Bug Fixes

* **ci:** don't set empty CSC_LINK on Windows release build ([#85](https://github.com/motionz-kr/rebase/issues/85)) ([7cd3afa](https://github.com/motionz-kr/rebase/commit/7cd3afabb555f47b8257264213e5df83e7df2944))

## [0.9.0](https://github.com/motionz-kr/rebase/compare/v0.8.0...v0.9.0) (2026-06-05)


### Features

* **update:** sign + notarize macOS build, enable in-app self-update ([#83](https://github.com/motionz-kr/rebase/issues/83)) ([f1dc7ae](https://github.com/motionz-kr/rebase/commit/f1dc7ae5612ee5a4c35185aef152e1731827ec51))

## [0.8.0](https://github.com/motionz-kr/rebase/compare/v0.7.1...v0.8.0) (2026-06-05)


### Features

* **ui:** table show/hide in connection Edit dialog; fix macOS self-update ([#80](https://github.com/motionz-kr/rebase/issues/80)) ([a870cc3](https://github.com/motionz-kr/rebase/commit/a870cc3b45ea5e9dbf8e10294c47d5289186fff1))

## [0.7.1](https://github.com/motionz-kr/rebase/compare/v0.7.0...v0.7.1) (2026-06-04)


### Bug Fixes

* **build:** add app description/author metadata ([#78](https://github.com/motionz-kr/rebase/issues/78)) ([b12320b](https://github.com/motionz-kr/rebase/commit/b12320b4e03fc5282b10b6e5797349c636aa42b7))

## [0.7.0](https://github.com/motionz-kr/rebase/compare/v0.6.0...v0.7.0) (2026-06-04)


### Features

* **update:** attempt in-app self-update on macOS (ad-hoc) with page fallback ([#76](https://github.com/motionz-kr/rebase/issues/76)) ([17d858a](https://github.com/motionz-kr/rebase/commit/17d858a21b20fd253e95f888333c9c9f7e7d2c0e))

## [0.6.0](https://github.com/motionz-kr/rebase/compare/v0.5.3...v0.6.0) (2026-06-04)


### Features

* **ui:** resizable sidebar, table hide/show, column resize/reorder ([#74](https://github.com/motionz-kr/rebase/issues/74)) ([9dd55d0](https://github.com/motionz-kr/rebase/commit/9dd55d0784a8a187ef01d53cb6873852fd129a5c))

## [0.5.3](https://github.com/motionz-kr/rebase/compare/v0.5.2...v0.5.3) (2026-06-04)


### Bug Fixes

* result-grid/editor bugs (column case, LIMIT re-run, read-only) ([#71](https://github.com/motionz-kr/rebase/issues/71)) ([5e925de](https://github.com/motionz-kr/rebase/commit/5e925de7cc359e0c34a15164180e31d67ca238cf))
