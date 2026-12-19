# Changelog

## [0.9.0](https://github.com/diegomarino/kravis/compare/v0.8.0...v0.9.0) (2026-12-19)


### Features

* tags on people and organizations, inherited on read ([#145](https://github.com/diegomarino/kravis/issues/145)) ([2f06bc3](https://github.com/diegomarino/kravis/commit/2f06bc364ca9c06fc548aed58982a188e51e177c))

## [0.8.0](https://github.com/diegomarino/kravis/compare/v0.7.0...v0.8.0) (2026-12-03)


### Features

* **cli:** kravis daily reports the day of a human or the team ([#134](https://github.com/diegomarino/kravis/issues/134)) ([eff28c3](https://github.com/diegomarino/kravis/commit/eff28c3545a823f48d7da375e1f3c525714524fa))
* creates inherit their parents' tags by prefix ([#135](https://github.com/diegomarino/kravis/issues/135)) ([1732651](https://github.com/diegomarino/kravis/commit/1732651b9bf479559208d7220099fa2cf9a24dfe))

## [0.7.0](https://github.com/diegomarino/kravis/compare/v0.6.0...v0.7.0) (2026-12-01)


### Features

* **cli:** --count on every list returns only the total ([#131](https://github.com/diegomarino/kravis/issues/131)) ([2714467](https://github.com/diegomarino/kravis/commit/27144677cb31ec751ac282b9341229ba1004f55e))
* **deal:** set a deal's ID with deal create --slug ([#129](https://github.com/diegomarino/kravis/issues/129)) ([be6e97b](https://github.com/diegomarino/kravis/commit/be6e97b02109ae9170202494747c48d2833e593e))
* **interaction:** the compact view shows an excerpt of the summary ([#132](https://github.com/diegomarino/kravis/issues/132)) ([08fd6d4](https://github.com/diegomarino/kravis/commit/08fd6d41be6e45fbf0c10fe74de320c0a4c4fdbb))
* **search:** an empty multi-word search counts each word's matches ([#133](https://github.com/diegomarino/kravis/issues/133)) ([d2ecfb4](https://github.com/diegomarino/kravis/commit/d2ecfb4e73c818602585ce77b2225b79d35bef5c))

## [0.6.0](https://github.com/diegomarino/kravis/compare/v0.5.0...v0.6.0) (2026-12-01)


### Features

* **deal:** name a deal's managers, the default assignee of its tasks ([#122](https://github.com/diegomarino/kravis/issues/122)) ([a53a9a7](https://github.com/diegomarino/kravis/commit/a53a9a75553df6091ca29aa8e3c9786efe779eee))

## [0.5.0](https://github.com/diegomarino/kravis/compare/v0.4.0...v0.5.0) (2026-11-30)


### Features

* a change log of immutable events, and kravis log ([#116](https://github.com/diegomarino/kravis/issues/116)) ([0c0ac9d](https://github.com/diegomarino/kravis/commit/0c0ac9d852ef11592bdec26a678a2fb27b4441b6))
* a workspace in an S3-compatible bucket such as Tigris ([#106](https://github.com/diegomarino/kravis/issues/106)) ([683bca0](https://github.com/diegomarino/kravis/commit/683bca0dbd38266aa4c366fb2c5a8f34a49551a3))
* **cli:** choose the workspace with --workspace and show it ([#109](https://github.com/diegomarino/kravis/issues/109)) ([f5f3053](https://github.com/diegomarino/kravis/commit/f5f30539096a9c97e1dd758bf9c61ec5a52f6d86))
* filter lists by change time and author, and kravis changes ([#110](https://github.com/diegomarino/kravis/issues/110)) ([a54b860](https://github.com/diegomarino/kravis/commit/a54b8602a9a6ba3640abd250dfe2b8b8f3704ac6))
* free tags on tasks, projects, deals, interactions and notes ([#112](https://github.com/diegomarino/kravis/issues/112)) ([ab92684](https://github.com/diegomarino/kravis/commit/ab92684fc01ab533b8fd3fcf972222d6ef8b25cf))
* list projects and deals with no recent activity ([#113](https://github.com/diegomarino/kravis/issues/113)) ([0410f11](https://github.com/diegomarino/kravis/commit/0410f11a175de8102631d0afaefa8815ea533339))
* **task:** recurring tasks as RRULEs: closing one creates the next ([#115](https://github.com/diegomarino/kravis/issues/115)) ([6ee9150](https://github.com/diegomarino/kravis/commit/6ee91501f5d5440c7d4d02d69d01f4851e21be94))


### Fixes

* **cli:** kravis log repair closes the gaps check reports ([#120](https://github.com/diegomarino/kravis/issues/120)) ([9633393](https://github.com/diegomarino/kravis/commit/9633393c4e0647e5459f4e39225ff02762ec0d3b))
* publish the link preview image with the site ([#103](https://github.com/diegomarino/kravis/issues/103)) ([e403e76](https://github.com/diegomarino/kravis/commit/e403e762be4cb1aa310ada30689cd5dce4fc2a1b))
* **storage:** a retried S3 PUT that failed against itself succeeds ([#119](https://github.com/diegomarino/kravis/issues/119)) ([108d6b8](https://github.com/diegomarino/kravis/commit/108d6b8b0938d1809974d446e99f7410481a98aa))
* **storage:** lock the local folder while a write checks and renames ([#117](https://github.com/diegomarino/kravis/issues/117)) ([f5c491a](https://github.com/diegomarino/kravis/commit/f5c491a730c5e720bf2ab2cdf713fbfc4cddb81f))
* **storage:** refuse writes only on mounted buckets, not all FUSE ([#121](https://github.com/diegomarino/kravis/issues/121)) ([9e1bf0a](https://github.com/diegomarino/kravis/commit/9e1bf0aba6d68bfff33b41d2486346ae08e922f7))


### Documentation

* a documentation site, a generated CLI reference and a new README ([#100](https://github.com/diegomarino/kravis/issues/100)) ([4fde9df](https://github.com/diegomarino/kravis/commit/4fde9dfe1fa0cf0b1303c2a3e8c685ac729f0c2d))
* a link preview card of its own instead of the hero ([#105](https://github.com/diegomarino/kravis/issues/105)) ([40d0409](https://github.com/diegomarino/kravis/commit/40d04094c9bf8d84ae750ebee0455e955df5877a))
* fix docs left wrong by the change log and S3 work ([#118](https://github.com/diegomarino/kravis/issues/118)) ([4beff2d](https://github.com/diegomarino/kravis/commit/4beff2d7be4ef767c248dd238f9aab3c0d11c7e7))
* the README hero at the top of the site home ([#102](https://github.com/diegomarino/kravis/issues/102)) ([094e03f](https://github.com/diegomarino/kravis/commit/094e03f3e518d2ab7bbfb35cfbce3021e49b3edf))

## [0.4.0](https://github.com/diegomarino/kravis/compare/v0.3.1...v0.4.0) (2026-11-27)


### Features

* init links the first user to a person ([#89](https://github.com/diegomarino/kravis/issues/89)) ([a507314](https://github.com/diegomarino/kravis/commit/a507314005c8932742407b0ace8194fd71b94056))
* text search ([#90](https://github.com/diegomarino/kravis/issues/90)) ([9456768](https://github.com/diegomarino/kravis/commit/945676855d97bba257d472a5a42deba2925d5c17))


### Fixes

* search hints, write responses and skill lines from the third e2e ([#95](https://github.com/diegomarino/kravis/issues/95)) ([273e323](https://github.com/diegomarino/kravis/commit/273e3231ae4738cdd9ba32d144592d73793d10f4))
* the briefing recipe asks for a person's affiliations ([#98](https://github.com/diegomarino/kravis/issues/98)) ([6bb1a0c](https://github.com/diegomarino/kravis/commit/6bb1a0ce1ada467f97ac3ac2b4df2f7e15f02d00))


### Documentation

* the closing check of increment 3 ([#92](https://github.com/diegomarino/kravis/issues/92)) ([5bebff8](https://github.com/diegomarino/kravis/commit/5bebff8afbc8350ae2d8cd9fcf40cfad0c07403d))
* the contract of text search ([#87](https://github.com/diegomarino/kravis/issues/87)) ([a202480](https://github.com/diegomarino/kravis/commit/a2024807a3f8db9a3c086be3586b6a69b3918929))

## [0.3.1](https://github.com/diegomarino/kravis/compare/v0.3.0...v0.3.1) (2026-11-25)


### Fixes

* skill and CLI edges found by the second end-to-end run ([#85](https://github.com/diegomarino/kravis/issues/85)) ([a387444](https://github.com/diegomarino/kravis/commit/a387444328116e57956ff581456a6e150400c3d0))


### Documentation

* the MVP and the license in the changelog ([#79](https://github.com/diegomarino/kravis/issues/79)) ([024ba8e](https://github.com/diegomarino/kravis/commit/024ba8e6b94fe586568bf581c5e7ff8e6d9b1230))

## [0.3.0](https://github.com/diegomarino/kravis/compare/v0.2.0...v0.3.0) (2026-11-25)


### Features

* person briefings include follow-ups, and lists echo every filter ([#72](https://github.com/diegomarino/kravis/issues/72)) ([5b354a4](https://github.com/diegomarino/kravis/commit/5b354a4c03ed5853afffd422624b406f1cf9ecaf))


### Fixes

* a delete cannot erase what a concurrent re-create wrote ([#78](https://github.com/diegomarino/kravis/issues/78)) ([c186b62](https://github.com/diegomarino/kravis/commit/c186b6292d6c6c4c58b75723287ae56e5f3c48dd))
* guards fail closed, terminal lists show scope, small input fixes ([#75](https://github.com/diegomarino/kravis/issues/75)) ([1b16460](https://github.com/diegomarino/kravis/commit/1b164600e647185acc98c7030b9c22b0452927e3))
* last live user, nested unknown fields, metadata, unsluggable names ([#77](https://github.com/diegomarino/kravis/issues/77)) ([882a292](https://github.com/diegomarino/kravis/commit/882a2923c36a9533707f4293adce45fec4a8feea))
* schema shows default catalogs; skill covers the e2e gaps ([#71](https://github.com/diegomarino/kravis/issues/71)) ([0c3dc0c](https://github.com/diegomarino/kravis/commit/0c3dc0ce8aca25c6cb0f7a28b97911443767986a))


### Documentation

* a better README ([#69](https://github.com/diegomarino/kravis/issues/69)) ([39c73d1](https://github.com/diegomarino/kravis/commit/39c73d14f5fd24f90a69a1e8c7c0bc0db2334fa9))
* contract, help and skill match the CLI ([#74](https://github.com/diegomarino/kravis/issues/74)) ([a32cdd5](https://github.com/diegomarino/kravis/commit/a32cdd506b7756dd5634200cb80a70ca20556ac0))
* install the skill from the release tag, state platforms ([#76](https://github.com/diegomarino/kravis/issues/76)) ([fb1f835](https://github.com/diegomarino/kravis/commit/fb1f8359385502679ae2bb261dd73755caddc3ff))


### Miscellaneous

* MIT license; release archives include LICENSE and THIRD_PARTY_NOTICES.md ([#73](https://github.com/diegomarino/kravis/issues/73))

## [0.2.0](https://github.com/diegomarino/kravis/releases/tag/v0.2.0) (2026-11-25)

The MVP. Earlier work was never released on its own; this entry sums it up.

### Features

* **Workspace:** `kravis init` creates a workspace in a folder you own, with your organization as the holder and you as its first user. One JSON file per record, long text in a Markdown file next to it.
* **Users and agents:** humans and agents are users; each agent works under a human, its handler, and every record says who wrote it (`--actor`, `KRAVIS_ACTOR`, `kravis whoami`).
* **Directory:** people (found by email) and organizations (found by domain), shared by every holder; a person can be affiliated with several organizations.
* **Interactions:** emails, meetings and calls with their participants, direction and initiator; an email recorded with its Message-ID is recorded once, so repeating it returns the existing one.
* **Tasks:** assigned to a human and optionally one of their agents, with statuses, due dates and follow-ups created from an interaction, safe to repeat.
* **Deals:** any number of parties, people or organizations, each with any number of party roles; the holder records its own party role; stages from a built-in pipeline, and losing a deal needs a lost reason.
* **Projects:** optionally tied to a deal; closing one with live tasks is refused, or `--cancel-tasks` cancels them first.
* **Notes:** about one or more people, organizations, deals and projects.
* **Briefings and outreach:** `--related-to` on tasks and notes, and interaction filters by direction, initiator and dates.
* **Built for agents:** every command prints one JSON object off a terminal; errors carry a code, `details` and a hint; `kravis schema <type>` describes each type; `kravis check` validates a workspace.
* **Skill:** `npx skills add diegomarino/kravis --skill kravis` teaches an agent the commands and workflows.
* **Releases:** binaries for macOS and Linux.
