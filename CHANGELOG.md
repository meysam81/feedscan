# Changelog

## [0.0.8](https://github.com/meysam81/feedscan/compare/v0.0.7...v0.0.8) (2026-12-25)


### Bug Fixes

* **posts:** list dev-server links under the feed's host, leave out links with no site ([#38](https://github.com/meysam81/feedscan/issues/38)) ([ddd2e33](https://github.com/meysam81/feedscan/commit/ddd2e337d3f1dfaf8c51f2c0afdf5fc40dd08a42))
* **posts:** repair doubled feed links and print & as is in JSON ([#37](https://github.com/meysam81/feedscan/issues/37)) ([674d80c](https://github.com/meysam81/feedscan/commit/674d80c1c4d72cdf7a7746bd7ba12ae4472ddfa2))


### Build & Dependencies

* **deps:** update cachix/install-nix-action action to v32 ([#35](https://github.com/meysam81/feedscan/issues/35)) ([7e124d4](https://github.com/meysam81/feedscan/commit/7e124d4b5e38479e5f1ee9a5f8d1dc552e5248f5))
* **deps:** update non-major dependencies ([#36](https://github.com/meysam81/feedscan/issues/36)) ([71cba6e](https://github.com/meysam81/feedscan/commit/71cba6ea106b4feca0accfc94ee657e1d423f73f))
* **deps:** update pre-commit hooks ([#34](https://github.com/meysam81/feedscan/issues/34)) ([a6460d2](https://github.com/meysam81/feedscan/commit/a6460d2e71bb43fb865dcd4c66ffbbfc4f7777e9))


### Tests

* **posts:** stop two tests racing their own fake servers ([#40](https://github.com/meysam81/feedscan/issues/40)) ([3d48133](https://github.com/meysam81/feedscan/commit/3d48133b2b2a337761c197e2dbaa5bbf388f073e))

## [0.0.7](https://github.com/meysam81/feedscan/compare/v0.0.6...v0.0.7) (2026-12-12)


### Bug Fixes

* **deps-security:** update module golang.org/x/net to v0.64.0 [security] ([#31](https://github.com/meysam81/feedscan/issues/31)) ([bb05e10](https://github.com/meysam81/feedscan/commit/bb05e1048b5aff7b17b44146cafdf42e6265f30f))


### CI

* **release:** skip brew and nix when the tap token is missing ([#32](https://github.com/meysam81/feedscan/issues/32)) ([6beeaa5](https://github.com/meysam81/feedscan/commit/6beeaa5f6904dab2f982c6dcbd6b32082b666658))

## [0.0.6](https://github.com/meysam81/feedscan/compare/v0.0.5...v0.0.6) (2026-12-10)


### Features

* **posts:** check posts against Hacker News and add a submit link ([#29](https://github.com/meysam81/feedscan/issues/29)) ([aefcf8a](https://github.com/meysam81/feedscan/commit/aefcf8a397a3f4aa2d8d8354775a517906b7799f))


### Chores

* **ci:** move DAG to release ([2e9043c](https://github.com/meysam81/feedscan/commit/2e9043c7c89aa35945e8127517097bc28889d9f5))
* **ci:** remove dependency from release-please job ([d078692](https://github.com/meysam81/feedscan/commit/d078692fd149107b14ceb03ce51656b5b5ca079f))
* prepare release 0.0.6 ([1859a58](https://github.com/meysam81/feedscan/commit/1859a5883bc8a1fbb0a8162d0662e9ede1845465))

## [0.0.5](https://github.com/meysam81/feedscan/compare/v0.0.4...v0.0.5) (2026-12-09)


### Features

* **posts:** cache the live list for a day ([#22](https://github.com/meysam81/feedscan/issues/22)) ([a7578e5](https://github.com/meysam81/feedscan/commit/a7578e5aae128dc06b112c93d9e03baf2e0ea7db))
* **posts:** fetch feeds live by default, --cached for saved posts ([#20](https://github.com/meysam81/feedscan/issues/20)) ([b0cbe4b](https://github.com/meysam81/feedscan/commit/b0cbe4b8f5e94058aef925f474b85a45f5edd051))


### Build & Dependencies

* **deps:** update actions/setup-go action to v7.1.0 ([#24](https://github.com/meysam81/feedscan/issues/24)) ([320a325](https://github.com/meysam81/feedscan/commit/320a3250af2af2ae308840cefed90ff6477b8b1f))
* **deps:** update non-major dependencies ([#25](https://github.com/meysam81/feedscan/issues/25)) ([f48d84f](https://github.com/meysam81/feedscan/commit/f48d84fde71d7c54314f07645a3ed6ba154551bb))
* **deps:** update pre-commit hook reteps/dockerfmt to v1 ([#23](https://github.com/meysam81/feedscan/issues/23)) ([c2fe1c3](https://github.com/meysam81/feedscan/commit/c2fe1c3e89eedab9ef6dbf014030d3aff0e9cdf4))
* **deps:** update pre-commit hooks ([#19](https://github.com/meysam81/feedscan/issues/19)) ([30317fe](https://github.com/meysam81/feedscan/commit/30317feb341573b82bc7b9a154e8e9b17c4cd9f7))
* **release:** every platform, SBOMs, signed checksums, provenance and a nix package ([#28](https://github.com/meysam81/feedscan/issues/28)) ([975d38d](https://github.com/meysam81/feedscan/commit/975d38dea2b8af4cbc951c4be9df42850f7b04e9))


### Documentation

* add a security policy ([#27](https://github.com/meysam81/feedscan/issues/27)) ([160c222](https://github.com/meysam81/feedscan/commit/160c22258fa100fc38bf7a8ad91be8d8079c8a28))
* **readme:** lead with the reason to use it, fix install and flag tables ([#26](https://github.com/meysam81/feedscan/issues/26)) ([9b2d70f](https://github.com/meysam81/feedscan/commit/9b2d70f21b704ac8f84641c0b698713b4c6c90e8))

## [0.0.4](https://github.com/meysam81/feedscan/compare/v0.0.3...v0.0.4) (2026-11-22)


### Bug Fixes

* **checkpoint:** make file lock build on windows ([#17](https://github.com/meysam81/feedscan/issues/17)) ([c4aac6b](https://github.com/meysam81/feedscan/commit/c4aac6b91b8dc72912c527e44a854c2ac919261c))

## [0.0.3](https://github.com/meysam81/feedscan/compare/v0.0.2...v0.0.3) (2026-11-22)


### ⚠ BREAKING CHANGES

* a bare `feedscan` lists posts instead of scanning, also when FEEDSCAN_URL is set. Use `feedscan scan` to scan.

### Features

* add cursor and move the logic to internal ([998d063](https://github.com/meysam81/feedscan/commit/998d06381b846593ae75493fc204b93c520cfb4b))
* custom http headers from cli and file ([86ff288](https://github.com/meysam81/feedscan/commit/86ff288f9323f7198a1a1dd32579dad24cfe25d4))
* list blog posts by default ([#16](https://github.com/meysam81/feedscan/issues/16)) ([305b6c3](https://github.com/meysam81/feedscan/commit/305b6c3bd381ca37244f54dd4897567e5e830ced))


### Bug Fixes

* **deps-security:** update module golang.org/x/net to v0.62.0 [security] ([#13](https://github.com/meysam81/feedscan/issues/13)) ([9251039](https://github.com/meysam81/feedscan/commit/92510393b8e39edf416cbbc2b5074f408e4603a3))
* do not track checkpoint files ([449b1af](https://github.com/meysam81/feedscan/commit/449b1afc21d1831172a9a91adc665e0631411eae))
* use dynamic domain name for checkpoint generation by default ([d89d175](https://github.com/meysam81/feedscan/commit/d89d17510e734862151905c442ce3fad058a546a))


### Build & Dependencies

* **deps:** update actions/checkout action to v7 ([#8](https://github.com/meysam81/feedscan/issues/8)) ([716dd3a](https://github.com/meysam81/feedscan/commit/716dd3a39de22bb375535cdd0e14f2ecb77c3c0f))
* **deps:** update actions/setup-go action to v7 ([#9](https://github.com/meysam81/feedscan/issues/9)) ([91778d7](https://github.com/meysam81/feedscan/commit/91778d7af3c2f817d8ba37a4eefe47e9c52834dc))
* **deps:** update goreleaser/goreleaser-action action to v7 ([#11](https://github.com/meysam81/feedscan/issues/11)) ([17eebfa](https://github.com/meysam81/feedscan/commit/17eebfa832a3f61c3d5c763ac3a63553d80b2f0b))
* **deps:** update non-major dependencies ([#4](https://github.com/meysam81/feedscan/issues/4)) ([4c0dca7](https://github.com/meysam81/feedscan/commit/4c0dca78a8eb6c7551f8fbd3de1f3d6575e0c3cd))


### Chores

* **pre-commit:** freeze hooks to commit SHAs ([#15](https://github.com/meysam81/feedscan/issues/15)) ([5ca4927](https://github.com/meysam81/feedscan/commit/5ca492735ea2f60cc70a7422e7e94f42010f53ff))


### CI

* pin actions to commit SHAs, release-please manifest config ([#12](https://github.com/meysam81/feedscan/issues/12)) ([1dd2246](https://github.com/meysam81/feedscan/commit/1dd2246d5db8c042044119bb2eac9512bbf527bc))

## [0.0.2](https://github.com/meysam81/feedscan/compare/v0.0.1...v0.0.2) (2026-05-09)


### Features

* **CI:** publish brew using casks ([379ede9](https://github.com/meysam81/feedscan/commit/379ede9b5d586fecb3a174f72e2ddc2007c110a5))

## 0.0.1 (2026-05-08)


### Features

* add max-urls and sort ([73afccb](https://github.com/meysam81/feedscan/commit/73afccb14fdb3867c000350a6ce056a0d3192e87))
* **CI:** add release job ([3a1b08f](https://github.com/meysam81/feedscan/commit/3a1b08f0a854720e0426fef4e5a06ec14b226475))
* initial commit ([05449bf](https://github.com/meysam81/feedscan/commit/05449bfa438f64674b9bd13b730de90fa5f0aa94))
* initial commit ([7e77315](https://github.com/meysam81/feedscan/commit/7e77315309a256db32fe55c9171959631d5e6870))
