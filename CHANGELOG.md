# Changelog

## [1.62.3](https://github.com/anatolykoptev/go-engine/compare/v1.62.2...v1.62.3) (2026-12-11)


### Fixed

* **extract:** drop mw-editsection, Inline-Template and footnote-ref markers by DOM structure ([#187](https://github.com/anatolykoptev/go-engine/issues/187)) ([248c16d](https://github.com/anatolykoptev/go-engine/commit/248c16dea01b570bdbdce7bd5285c000c2b66ee7))

## [1.62.2](https://github.com/anatolykoptev/go-engine/compare/v1.62.1...v1.62.2) (2026-12-10)


### Fixed

* **llm:** number rule: no digit-concat across mixed separators, no sign after a letter ([#100](https://github.com/anatolykoptev/go-engine/issues/100)) ([#184](https://github.com/anatolykoptev/go-engine/issues/184)) ([19e2f11](https://github.com/anatolykoptev/go-engine/commit/19e2f115512bd1c51fe60a25c025c4d0a7baffe0))

## [1.62.1](https://github.com/anatolykoptev/go-engine/compare/v1.62.0...v1.62.1) (2026-12-09)


### Fixed

* **llm:** align the Citation profile with the gate on stream-safe CGJ; drop the unreachable NBSP arm ([#181](https://github.com/anatolykoptev/go-engine/issues/181)) ([23f9325](https://github.com/anatolykoptev/go-engine/commit/23f9325f4b232d2e8c242209992141e4cd6a9fc8))

## [1.62.0](https://github.com/anatolykoptev/go-engine/compare/v1.61.0...v1.62.0) (2026-12-09)


### Added

* **llm:** citation profile for MatchOpts (NFKC, no yo/digit fold) ([#178](https://github.com/anatolykoptev/go-engine/issues/178)) ([781a324](https://github.com/anatolykoptev/go-engine/commit/781a324d4d655d65a6b0128c1daeef0e98d6cd2a))

## [1.61.0](https://github.com/anatolykoptev/go-engine/compare/v1.60.2...v1.61.0) (2026-12-09)


### Added

* **llm:** exported quote matcher (MatchOpts, Haystack) for citation gates ([#173](https://github.com/anatolykoptev/go-engine/issues/173)) ([fc5c00e](https://github.com/anatolykoptev/go-engine/commit/fc5c00e1ae82e31f6acf98b639018513e628caa6))

## [1.60.2](https://github.com/anatolykoptev/go-engine/compare/v1.60.1...v1.60.2) (2026-12-08)


### Changed

* **search:** nil-safe dual-browser metric helper, gofmt the dual-browser tests, guard a nil primary ([#168](https://github.com/anatolykoptev/go-engine/issues/168)) ([34fbc62](https://github.com/anatolykoptev/go-engine/commit/34fbc6293a46e303e7078984a42566edb4c8716e))

## [1.60.1](https://github.com/anatolykoptev/go-engine/compare/v1.60.0...v1.60.1) (2026-12-08)


### Changed

* **imagesearch:** split parseYandexDataState into small helpers ([#165](https://github.com/anatolykoptev/go-engine/issues/165)) ([0ffa218](https://github.com/anatolykoptev/go-engine/commit/0ffa218f8e806f753cbc1c54b486f3f38f033881))

## [1.60.0](https://github.com/anatolykoptev/go-engine/compare/v1.59.7...v1.60.0) (2026-12-07)


### Added

* **search:** count dual-browser fallbacks by reason ([#162](https://github.com/anatolykoptev/go-engine/issues/162)) ([f852790](https://github.com/anatolykoptev/go-engine/commit/f852790f83f0c90be94d46fad00d60d42c6b3ba1))

## [1.59.7](https://github.com/anatolykoptev/go-engine/compare/v1.59.6...v1.59.7) (2026-12-07)


### Fixed

* **queryclass:** Close cancels in-flight shadow scores and the warm-up retry ([#151](https://github.com/anatolykoptev/go-engine/issues/151)) ([#159](https://github.com/anatolykoptev/go-engine/issues/159)) ([6f3103e](https://github.com/anatolykoptev/go-engine/commit/6f3103ee104ace4dd8802c749d13eb0d339e4137))

## [1.59.6](https://github.com/anatolykoptev/go-engine/compare/v1.59.5...v1.59.6) (2026-12-07)


### Fixed

* **extract:** whitespace-only cite shells are removed with their anchor ([#157](https://github.com/anatolykoptev/go-engine/issues/157)) ([6a2dca0](https://github.com/anatolykoptev/go-engine/commit/6a2dca0fb7bd2ffe8f46cc8f27e2c39d3ffcbdf5))

## [1.59.5](https://github.com/anatolykoptev/go-engine/compare/v1.59.4...v1.59.5) (2026-12-07)


### Fixed

* **extract:** cite anchors match the dashed form only and leave no empty shells ([#151](https://github.com/anatolykoptev/go-engine/issues/151)) ([#154](https://github.com/anatolykoptev/go-engine/issues/154)) ([48a7ac4](https://github.com/anatolykoptev/go-engine/commit/48a7ac4113338578c0d9347f7b49b06ca8ce2907))

## [1.59.4](https://github.com/anatolykoptev/go-engine/compare/v1.59.3...v1.59.4) (2026-12-07)


### Fixed

* **search:** bound the Marginalia cache key with a hash of the normalised query ([#149](https://github.com/anatolykoptev/go-engine/issues/149)) ([801a326](https://github.com/anatolykoptev/go-engine/commit/801a326f1ef929dcba9206656c38671da070ae55))

## [1.59.3](https://github.com/anatolykoptev/go-engine/compare/v1.59.2...v1.59.3) (2026-12-07)


### Fixed

* **extract:** remove #cite_ref citation anchors in the DOM pre-pass (go-search[#478](https://github.com/anatolykoptev/go-engine/issues/478)) ([#147](https://github.com/anatolykoptev/go-engine/issues/147)) ([9e09c75](https://github.com/anatolykoptev/go-engine/commit/9e09c75142709439521b8bf4eb5d489418be4fb6))
* **queryclass:** Close cancels an in-flight centroid build ([#148](https://github.com/anatolykoptev/go-engine/issues/148)) ([997e04f](https://github.com/anatolykoptev/go-engine/commit/997e04f29a9f6794a3f46f0ecc5c1692be195102))

## [1.59.2](https://github.com/anatolykoptev/go-engine/compare/v1.59.1...v1.59.2) (2026-12-07)


### Fixed

* **fetch:** check interstitial headings when the response has no content type ([#127](https://github.com/anatolykoptev/go-engine/issues/127)) ([#146](https://github.com/anatolykoptev/go-engine/issues/146)) ([94da7bd](https://github.com/anatolykoptev/go-engine/commit/94da7bde276512a4a1172b16add86504ed4e60a9))

## [1.59.1](https://github.com/anatolykoptev/go-engine/compare/v1.59.0...v1.59.1) (2026-12-04)


### Changed

* **search:** route Marginalia through queryclass ([#144](https://github.com/anatolykoptev/go-engine/issues/144)) ([f46ba24](https://github.com/anatolykoptev/go-engine/commit/f46ba2469de62e52c023fc76c5b21e8a7d8fd7a9))

## [1.59.0](https://github.com/anatolykoptev/go-engine/compare/v1.58.0...v1.59.0) (2026-12-04)


### Added

* **queryclass:** universal query classifier (library only) ([#141](https://github.com/anatolykoptev/go-engine/issues/141)) ([82b1f5e](https://github.com/anatolykoptev/go-engine/commit/82b1f5e3c5472153a1834caa33e960ef8756a3dd))

## [1.58.0](https://github.com/anatolykoptev/go-engine/compare/v1.57.5...v1.58.0) (2026-12-04)


### Added

* **search:** Marginalia 1000/day, 24h response cache, intent routing ([#138](https://github.com/anatolykoptev/go-engine/issues/138)) ([734ceab](https://github.com/anatolykoptev/go-engine/commit/734ceab6125f81d6728997cd3a5eaab89ee91ca8))

## [1.57.5](https://github.com/anatolykoptev/go-engine/compare/v1.57.4...v1.57.5) (2026-12-04)


### Fixed

* **search:** Marginalia must not set Accept-Encoding (gzip decode regression) ([#136](https://github.com/anatolykoptev/go-engine/issues/136)) ([0c8c679](https://github.com/anatolykoptev/go-engine/commit/0c8c679bfc3af7cb20e7690562157adea58da0cf))

## [1.57.4](https://github.com/anatolykoptev/go-engine/compare/v1.57.3...v1.57.4) (2026-12-04)


### Fixed

* **search:** Marginalia single-attempt on direct client; export budget constants ([#134](https://github.com/anatolykoptev/go-engine/issues/134)) ([c2e986d](https://github.com/anatolykoptev/go-engine/commit/c2e986d40edd0d089cf4373ab50211bf15190ac6))

## [1.57.3](https://github.com/anatolykoptev/go-engine/compare/v1.57.2...v1.57.3) (2026-12-04)


### Fixed

* **deps:** bump go-kit v0.97.26 and go-stealth v1.32.1 (URL redaction in logged errors) ([#132](https://github.com/anatolykoptev/go-engine/issues/132)) ([68daece](https://github.com/anatolykoptev/go-engine/commit/68daece19b1efb8f1d1bd0e69dc17d8daf1bfd7a))

## [1.57.2](https://github.com/anatolykoptev/go-engine/compare/v1.57.1...v1.57.2) (2026-12-04)


### Fixed

* **search:** log only scheme and host for fetch URLs ([#129](https://github.com/anatolykoptev/go-engine/issues/129)) ([6005c7b](https://github.com/anatolykoptev/go-engine/commit/6005c7be334c74efb257e5125f037cf1e62f5715))

## [1.57.1](https://github.com/anatolykoptev/go-engine/compare/v1.57.0...v1.57.1) (2026-12-03)


### Fixed

* **fetch:** reject Reddit anti-bot interstitials ([#126](https://github.com/anatolykoptev/go-engine/issues/126)) ([4eee051](https://github.com/anatolykoptev/go-engine/commit/4eee051999b115ca0aa88ad80975c3aef728b886))

## [1.57.0](https://github.com/anatolykoptev/go-engine/compare/v1.56.5...v1.57.0) (2026-12-03)


### Added

* **gosearch:** optional bearer token for go-search MCP calls ([#124](https://github.com/anatolykoptev/go-engine/issues/124)) ([d90c111](https://github.com/anatolykoptev/go-engine/commit/d90c111b8a8c543637d99ad990de71d78c16daf1))

## [1.56.5](https://github.com/anatolykoptev/go-engine/compare/v1.56.4...v1.56.5) (2026-12-03)


### Fixed

* **extract:** infobox rows as Key: Value lines and citation refs removed, by DOM structure ([#121](https://github.com/anatolykoptev/go-engine/issues/121)) ([33a0339](https://github.com/anatolykoptev/go-engine/commit/33a0339ba81a983287aa3492974bab9f1f34c327))

## [1.56.4](https://github.com/anatolykoptev/go-engine/compare/v1.56.3...v1.56.4) (2026-11-15)


### Changed

* build Chrome request headers with go-stealth v1.30 ([#112](https://github.com/anatolykoptev/go-engine/issues/112)) ([f3b1b25](https://github.com/anatolykoptev/go-engine/commit/f3b1b259d05ad2733f925270891b8917cc553fd8))

## [1.56.3](https://github.com/anatolykoptev/go-engine/compare/v1.56.2...v1.56.3) (2026-11-15)


### Fixed

* **fetch:** attribute a dry proxy pool to the request that hit it ([#115](https://github.com/anatolykoptev/go-engine/issues/115)) ([5e9c174](https://github.com/anatolykoptev/go-engine/commit/5e9c1744330ce4baa2c0b0d2b330994630968b6a))

## [1.56.2](https://github.com/anatolykoptev/go-engine/compare/v1.56.1...v1.56.2) (2026-11-15)


### Fixed

* **fetch:** apply the destination guard on every tier, including redirects ([#111](https://github.com/anatolykoptev/go-engine/issues/111)) ([9a53358](https://github.com/anatolykoptev/go-engine/commit/9a53358bb96011b70d83c410aa739ebf6119ac77))

## [1.56.1](https://github.com/anatolykoptev/go-engine/compare/v1.56.0...v1.56.1) (2026-11-11)


### Documentation

* bring repository documents up to the repo-standards set ([#103](https://github.com/anatolykoptev/go-engine/issues/103)) ([eb4890c](https://github.com/anatolykoptev/go-engine/commit/eb4890c1d8f869dc7ab26a05bdc82d7bfbe535da))

## [1.56.0](https://github.com/anatolykoptev/go-engine/compare/v1.55.0...v1.56.0) (2026-10-11)


### Added

* **llm:** verify fact quotes against cited source text ([#96](https://github.com/anatolykoptev/go-engine/issues/96)) ([1bcfdbe](https://github.com/anatolykoptev/go-engine/commit/1bcfdbea2c0a6119ba4f00776049a2a7832998a7))

## [1.55.0](https://github.com/anatolykoptev/go-engine/compare/v1.54.0...v1.55.0) (2026-10-10)


### Added

* **oxbrowser:** send X-Internal-Secret to ox-browser via go-kit svcauth (ox-browser[#173](https://github.com/anatolykoptev/go-engine/issues/173)) ([#93](https://github.com/anatolykoptev/go-engine/issues/93)) ([588f435](https://github.com/anatolykoptev/go-engine/commit/588f435fdfbe2a8c540bb29bf0d11a408496d6d4))

## [1.54.0](https://github.com/anatolykoptev/go-engine/compare/v1.53.2...v1.54.0) (2026-10-09)


### Added

* **pipeline:** learnings fields on SearchOutput (covered_aspects, iterated_queries) ([#91](https://github.com/anatolykoptev/go-engine/issues/91)) ([fc50e46](https://github.com/anatolykoptev/go-engine/commit/fc50e464d84a64fd7a856742c22e6c6ca05b702f))

## [1.53.2](https://github.com/anatolykoptev/go-engine/compare/v1.53.1...v1.53.2) (2026-10-09)


### Fixed

* classify gated SERPs as captcha on ox-escalation ([#317](https://github.com/anatolykoptev/go-engine/issues/317)) ([#89](https://github.com/anatolykoptev/go-engine/issues/89)) ([3b4aab7](https://github.com/anatolykoptev/go-engine/commit/3b4aab7671096e35ae116327a7fd5cf388dc59d5))

## [1.53.1](https://github.com/anatolykoptev/go-engine/compare/v1.53.0...v1.53.1) (2026-10-09)


### Fixed

* drop manual go_search_ prefix from metric constants ([#87](https://github.com/anatolykoptev/go-engine/issues/87)) ([efda53e](https://github.com/anatolykoptev/go-engine/commit/efda53eb6ac927001f336ad58b042b36cc84ebd6))

## [1.53.0](https://github.com/anatolykoptev/go-engine/compare/v1.52.2...v1.53.0) (2026-07-29)


### Added

* **search:** configurable Marginalia key with a fail-closed daily budget ([#81](https://github.com/anatolykoptev/go-engine/issues/81)) ([9efd9d8](https://github.com/anatolykoptev/go-engine/commit/9efd9d8e14407941be70fc6f887b2f587cbaefd2))

## [1.52.2](https://github.com/anatolykoptev/go-engine/compare/v1.52.1...v1.52.2) (2026-07-29)


### Fixed

* migrate ox-browser fallback off deprecated /fetch-smart to raw /fetch ([#79](https://github.com/anatolykoptev/go-engine/issues/79)) ([6395037](https://github.com/anatolykoptev/go-engine/commit/639503740db612332ff4e41d46f7c96b217002a1))

## [1.52.1](https://github.com/anatolykoptev/go-engine/compare/v1.52.0...v1.52.1) (2026-07-26)


### Changed

* derive browser UA from go-stealth identity instead of hardcoded pool ([#69](https://github.com/anatolykoptev/go-engine/issues/69)) ([b1bce9e](https://github.com/anatolykoptev/go-engine/commit/b1bce9e41a44ee752d61065805a5a5ffd40bec30))

## [1.52.0](https://github.com/anatolykoptev/go-engine/compare/v1.51.5...v1.52.0) (2026-07-26)


### Added

* **gosearch:** add SearchWithOpts + SearchOpts with source param ([#66](https://github.com/anatolykoptev/go-engine/issues/66)) ([05140dd](https://github.com/anatolykoptev/go-engine/commit/05140ddf77c99c60d3ef1fdd83f67725b07cfde8))


### Dependencies

* bump go-stealth to v1.19.1 ([#68](https://github.com/anatolykoptev/go-engine/issues/68)) ([2d3091c](https://github.com/anatolykoptev/go-engine/commit/2d3091c314b706507855362ac1a90b38e8105d86))
