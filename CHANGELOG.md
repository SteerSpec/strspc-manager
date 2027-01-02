# Changelog

## [1.78.0](https://github.com/SteerSpec/strspc-manager/compare/v1.77.0...v1.78.0) (2027-01-02)


### Features

* **realmresolve:** report a bare overrides target outside the Realm tree (RR031) ([#599](https://github.com/SteerSpec/strspc-manager/issues/599)) ([dedb0e2](https://github.com/SteerSpec/strspc-manager/commit/dedb0e21b6eea920f923e72eeee6481a80619e7d))
* **result:** list the core rules each diagnostic code decides ([#600](https://github.com/SteerSpec/strspc-manager/issues/600)) ([ff1107d](https://github.com/SteerSpec/strspc-manager/commit/ff1107d378c85c1077972979a0763a74849f91aa))

## [1.77.0](https://github.com/SteerSpec/strspc-manager/compare/v1.76.0...v1.77.0) (2026-12-17)


### Features

* **entityops:** let PromoteRuleWith terminate the Published rule a successor supersedes ([#592](https://github.com/SteerSpec/strspc-manager/issues/592)) ([1b99e90](https://github.com/SteerSpec/strspc-manager/commit/1b99e9036cef39b0cd8e269215e7aab391ee075d))
* **rulelint:** report an override whose target declares overrides (RL057) ([#591](https://github.com/SteerSpec/strspc-manager/issues/591)) ([4948777](https://github.com/SteerSpec/strspc-manager/commit/4948777f698ce9d2ec7ef7d26811fd986b1dd608))


### Bug Fixes

* **ruleeval:** cite SPCFGFAIL-005 for a rule a stopped run never sent (RE008) ([#595](https://github.com/SteerSpec/strspc-manager/issues/595)) ([6162a4d](https://github.com/SteerSpec/strspc-manager/commit/6162a4d1dba78078ed1e0025dc290c6b29926a89))


### Documentation

* **spec:** say strspc realm validate runs realm-resolve for a realm with a manifest ([#590](https://github.com/SteerSpec/strspc-manager/issues/590)) ([be1f23d](https://github.com/SteerSpec/strspc-manager/commit/be1f23db18080b8c6a4055926260f03db7ee73d8))

## [1.76.0](https://github.com/SteerSpec/strspc-manager/compare/v1.75.0...v1.76.0) (2026-12-16)


### Features

* **rulediff:** report a note left over 800 code points by a change (RD038) ([#587](https://github.com/SteerSpec/strspc-manager/issues/587)) ([c2a414c](https://github.com/SteerSpec/strspc-manager/commit/c2a414cab698096a9e61d26667fa6dbf4a45d3e5))
* **ruleeval:** openrouter and ollama providers (experimental) ([#584](https://github.com/SteerSpec/strspc-manager/issues/584)) ([3c448c9](https://github.com/SteerSpec/strspc-manager/commit/3c448c9d864beea13396edd578f09e795bfe1b71))


### Bug Fixes

* **rulelint:** check an inherits target qualified with a scanned Realm in RL016 and RL018 ([#585](https://github.com/SteerSpec/strspc-manager/issues/585)) ([b86ac91](https://github.com/SteerSpec/strspc-manager/commit/b86ac91b08e84d9ed454c3addec0d814c76d39bc))


### Documentation

* **ruleeval:** cite NTE-019/01 and NTE-039/01 for reference and structured Notes of edited Rules ([#586](https://github.com/SteerSpec/strspc-manager/issues/586)) ([d7929ed](https://github.com/SteerSpec/strspc-manager/commit/d7929edd30ca7415cc69d168d90167aa7a0936c0))

## [1.75.0](https://github.com/SteerSpec/strspc-manager/compare/v1.74.1...v1.75.0) (2026-12-16)


### Features

* **entityops:** resolve a Realm Note's Standard Realm pin as RM035 does ([#570](https://github.com/SteerSpec/strspc-manager/issues/570)) ([4135d63](https://github.com/SteerSpec/strspc-manager/commit/4135d63e6ac8e27fe5fc592a257f8d1f392d5bf3))
* **realmlint:** report a Realm manifest with no hash and write one ([#573](https://github.com/SteerSpec/strspc-manager/issues/573)) ([998a53a](https://github.com/SteerSpec/strspc-manager/commit/998a53afec11b98a4eed0a289550aaf9e31e8e70))
* **realmlint:** report when two contributor entries share a github_id ([#569](https://github.com/SteerSpec/strspc-manager/issues/569)) ([2a67b29](https://github.com/SteerSpec/strspc-manager/commit/2a67b29bf27ea75e7d1de021a0bdadef81d03822))
* **realmresolve:** report an override whose target itself declares overrides ([#576](https://github.com/SteerSpec/strspc-manager/issues/576)) ([5c30b2e](https://github.com/SteerSpec/strspc-manager/commit/5c30b2e0d4a56b3852ea0970e8a5b27b424a9f55))
* **ruleeval:** enforce scope local as a limit, not a prompt hint ([#577](https://github.com/SteerSpec/strspc-manager/issues/577)) ([818d114](https://github.com/SteerSpec/strspc-manager/commit/818d11418d6f62fc7102f9f61496abccf04c7d76))
* **ruleeval:** send the rules a diff edits as context with the diff ([#579](https://github.com/SteerSpec/strspc-manager/issues/579)) ([99b38f5](https://github.com/SteerSpec/strspc-manager/commit/99b38f571d32f8ce2a827dab87adbd1aba287031))
* **rulelint:** report supersedes naming a Draft or Abandoned rule, supersession loops and superseded Published rules ([#575](https://github.com/SteerSpec/strspc-manager/issues/575)) ([1dae288](https://github.com/SteerSpec/strspc-manager/commit/1dae288f90896215c76ba2a6829fc1700e84cc71))


### Bug Fixes

* **realmresolve:** fail a published override of a Draft rule (RUL-028) ([#571](https://github.com/SteerSpec/strspc-manager/issues/571)) ([c48d1e5](https://github.com/SteerSpec/strspc-manager/commit/c48d1e5d4add5b048c91e8faf40c1fdb5fcfbb3a))
* **realmresolve:** limit a local dependency source to a root directory ([#578](https://github.com/SteerSpec/strspc-manager/issues/578)) ([e407669](https://github.com/SteerSpec/strspc-manager/commit/e40766913c454a8cf2071c7838f80107f0a26efc))
* **realmresolve:** report RR030 when a named root meets an unresolved realm directory ([#580](https://github.com/SteerSpec/strspc-manager/issues/580)) ([979de19](https://github.com/SteerSpec/strspc-manager/commit/979de1953c097fb78d9d1a36d8d991f05eae247a))
* **ruleeval:** keep audit extraction requests within MaxInputTokens with framing counted ([#574](https://github.com/SteerSpec/strspc-manager/issues/574)) ([125a808](https://github.com/SteerSpec/strspc-manager/commit/125a808d9813f8e18b4ac29f0f613dc4ad0a0778))
* **rulelint:** treat qualified and unqualified override targets as one rule in RL017 ([#572](https://github.com/SteerSpec/strspc-manager/issues/572)) ([b831772](https://github.com/SteerSpec/strspc-manager/commit/b831772fe212b85bdbcdfa50c50d57b2c5cd23f0))

## [1.74.1](https://github.com/SteerSpec/strspc-manager/compare/v1.74.0...v1.74.1) (2026-12-15)


### Bug Fixes

* **realmresolve:** report an override whose target an ancestor already overrides as a warning ([#561](https://github.com/SteerSpec/strspc-manager/issues/561)) ([f90548d](https://github.com/SteerSpec/strspc-manager/commit/f90548d9c547f9706889b401c5f30a6393a62af6))
* **rulediff:** take RD037's contributor list from the base Realm that holds the file ([#560](https://github.com/SteerSpec/strspc-manager/issues/560)) ([8a1e97f](https://github.com/SteerSpec/strspc-manager/commit/8a1e97f6068f96930e05e47e4257b9ce08ec835d))
* **ruleeval:** group rules on verdict cost and check the detail cost per rule ([#562](https://github.com/SteerSpec/strspc-manager/issues/562)) ([88c9b77](https://github.com/SteerSpec/strspc-manager/commit/88c9b779371a1faa994989358ae1de1d987a8737))
* small fixes from the v1.74.0 review (RD037 new value, nil reader, docs) ([#564](https://github.com/SteerSpec/strspc-manager/issues/564)) ([221d722](https://github.com/SteerSpec/strspc-manager/commit/221d72219b2c17b44b2d6a801e49916aa91637d1))

## [1.74.0](https://github.com/SteerSpec/strspc-manager/compare/v1.73.0...v1.74.0) (2026-12-15)


### Features

* **realmlint:** report an exclusion naming a clause outside the linked clause list (RM035, STDREF-031) ([#551](https://github.com/SteerSpec/strspc-manager/issues/551)) ([1e77a3d](https://github.com/SteerSpec/strspc-manager/commit/1e77a3daa61f52d8772f85f75ff85ba38083049f))
* **realmresolve:** read every parsed rule file through a caller-supplied reader ([#556](https://github.com/SteerSpec/strspc-manager/issues/556)) ([4741592](https://github.com/SteerSpec/strspc-manager/commit/4741592a1d71e78d7f7dfeb50d52fb6c1bf98ce0))
* **rulediff:** refuse an added_by changed to another contributor and guard applies_to notes at write ([#552](https://github.com/SteerSpec/strspc-manager/issues/552)) ([1752bf3](https://github.com/SteerSpec/strspc-manager/commit/1752bf33527d63d3ef19d71e0a7f86ad680257a7))


### Bug Fixes

* **rulediff:** hold each manifest to its own base version for RD035, and read manifests once ([#553](https://github.com/SteerSpec/strspc-manager/issues/553)) ([cd5ccc2](https://github.com/SteerSpec/strspc-manager/commit/cd5ccc2d443f7cda3c8cd2cdb3a377e37de3af60))
* **rulediff:** report RD035 when the highest version of a realm ID goes down ([#557](https://github.com/SteerSpec/strspc-manager/issues/557)) ([c5b2ed5](https://github.com/SteerSpec/strspc-manager/commit/c5b2ed562fe169cec241e81b9dc401961b6cc6ac))
* **ruleeval:** count every schema copy and the detail request in request budgets ([#555](https://github.com/SteerSpec/strspc-manager/issues/555)) ([39a8e03](https://github.com/SteerSpec/strspc-manager/commit/39a8e0345878ff4a4c30ba69a2e451ee558ecd20))
* **ruleeval:** report rules a stopped run left unjudged (RE008, SPCFGFAIL-003) ([#550](https://github.com/SteerSpec/strspc-manager/issues/550)) ([635c7c7](https://github.com/SteerSpec/strspc-manager/commit/635c7c7ce2c44fc5ca5398dcc83443b62605a862))
* **rulelint:** judge override liveness by RUL-032, RUL-035 and RUL-037 ([#554](https://github.com/SteerSpec/strspc-manager/issues/554)) ([90efa8d](https://github.com/SteerSpec/strspc-manager/commit/90efa8d6410f66bcc1894884124e83f72b553792))

## [1.73.0](https://github.com/SteerSpec/strspc-manager/compare/v1.72.1...v1.73.0) (2026-12-14)


### Features

* **entity:** require a version on an implements Standard Reference (STDREF-032) ([#545](https://github.com/SteerSpec/strspc-manager/issues/545)) ([be1f5d2](https://github.com/SteerSpec/strspc-manager/commit/be1f5d234258d53faf9a7857ca519b1a18619803))
* **realmlint:** report a Realm without a core dependency (RM034) ([#542](https://github.com/SteerSpec/strspc-manager/issues/542)) ([f633e17](https://github.com/SteerSpec/strspc-manager/commit/f633e1762bb66a8a5f3bdb87f1ec5805a2074766))
* **rulediff:** refuse an applies_to note changed once its rule leaves draft (RD036) ([#546](https://github.com/SteerSpec/strspc-manager/issues/546)) ([246fd3a](https://github.com/SteerSpec/strspc-manager/commit/246fd3af88d1ca3ba9287969c3949737cb31f963))
* **rulelint:** report a rule set timestamp not written as YYYY-MM-DDThh:mm:ssZ (RL053, RSTVRS-006) ([#544](https://github.com/SteerSpec/strspc-manager/issues/544)) ([5030c2c](https://github.com/SteerSpec/strspc-manager/commit/5030c2c59c925712a06fe66aa88377996b9b95be))
* **rulelint:** report a rule with more than one applies_to note (RL052, NTE-047) ([#541](https://github.com/SteerSpec/strspc-manager/issues/541)) ([74ef01d](https://github.com/SteerSpec/strspc-manager/commit/74ef01de27801c7b2c03d7901629f17857d7f8e6))


### Bug Fixes

* **entity:** declare NoteTypeAppliesTo once so develop builds again ([#548](https://github.com/SteerSpec/strspc-manager/issues/548)) ([c7f6f79](https://github.com/SteerSpec/strspc-manager/commit/c7f6f795b3266ef78035d02dec224121b5fbb659))
* **rulediff:** check the version of each changed contained entity (RD007) ([#543](https://github.com/SteerSpec/strspc-manager/issues/543)) ([24e4f1d](https://github.com/SteerSpec/strspc-manager/commit/24e4f1d4f6355c3508db5135c889c838bd5733d7))
* **rulediff:** refuse an earlier timestamp when the rule set version rises (RD009) ([#540](https://github.com/SteerSpec/strspc-manager/issues/540)) ([1577ea0](https://github.com/SteerSpec/strspc-manager/commit/1577ea000fb5f3a29d7ceb878ed0fcf86b891f9f))
* **ruleeval:** read a fenced reply in an openai audit in parts ([#539](https://github.com/SteerSpec/strspc-manager/issues/539)) ([2022637](https://github.com/SteerSpec/strspc-manager/commit/2022637f30b9952c451ef28d27ddc5d4f4726ddd))

## [1.72.1](https://github.com/SteerSpec/strspc-manager/compare/v1.72.0...v1.72.1) (2026-12-13)


### Bug Fixes

* **remote:** accept a github:// repository name that starts with a dot ([#534](https://github.com/SteerSpec/strspc-manager/issues/534)) ([a7b980a](https://github.com/SteerSpec/strspc-manager/commit/a7b980a24e3d4d098114b33e4d74cbd056ca18b8))

## [1.72.0](https://github.com/SteerSpec/strspc-manager/compare/v1.71.0...v1.72.0) (2026-12-13)


### Features

* **rulediff:** export StandardRealmFile, the Standard Realm decision for one entity file ([#525](https://github.com/SteerSpec/strspc-manager/issues/525)) ([c92b784](https://github.com/SteerSpec/strspc-manager/commit/c92b784fe66ec7026e80d6bb543e34b6b6742a29))
* **ruleeval:** add the chat engine and an openai provider, not yet enabled ([#527](https://github.com/SteerSpec/strspc-manager/issues/527)) ([5dfcd68](https://github.com/SteerSpec/strspc-manager/commit/5dfcd681068d8c3d03dcea96bb8ed72340f0e4da))
* **ruleeval:** audit files with the chat engine and the openai provider ([#529](https://github.com/SteerSpec/strspc-manager/issues/529)) ([fe51491](https://github.com/SteerSpec/strspc-manager/commit/fe51491997bfcc3fd9a02f562d77b456bdf129ee))
* **ruleeval:** enable the openai provider, experimental, with gpt-6-luna by default ([#531](https://github.com/SteerSpec/strspc-manager/issues/531)) ([f8fc371](https://github.com/SteerSpec/strspc-manager/commit/f8fc371d511e5c37a5530d28b40815ab577d9b45))
* **ruleeval:** fail the run when a fail_on rule gets no verdict (RE002, SPCFGFAIL-003) ([#520](https://github.com/SteerSpec/strspc-manager/issues/520)) ([4947954](https://github.com/SteerSpec/strspc-manager/commit/4947954ab8f50f422062d5bb99657df4070c7770))
* **rulelint:** report a superseded rule still Implemented with no live successor (RL051, RULST-015) ([#521](https://github.com/SteerSpec/strspc-manager/issues/521)) ([873ca67](https://github.com/SteerSpec/strspc-manager/commit/873ca6707477e6ec7d3754d17bab7b944b4ee3e5))


### Bug Fixes

* **rulediff:** stop CompareRealms repeating RD000 and reporting RD031 for an unchanged source ([#522](https://github.com/SteerSpec/strspc-manager/issues/522)) ([6710308](https://github.com/SteerSpec/strspc-manager/commit/67103086d890eeedef44c60bd9ed7efcd920fffa))
* **rulelint:** report RL051 only for a rule superseded per RUL-032 ([#524](https://github.com/SteerSpec/strspc-manager/issues/524)) ([191d06b](https://github.com/SteerSpec/strspc-manager/commit/191d06b60e9c76a364c9b2d89921336aff2bdd71))
* **triage:** skip Jev for a diff too large for it and send every rule to the provider ([#532](https://github.com/SteerSpec/strspc-manager/issues/532)) ([9ee5709](https://github.com/SteerSpec/strspc-manager/commit/9ee570945176cc886d8a6803d82046c523c4c907))


### Refactoring

* **ruleeval:** move claude's audit in parts to internal/audit ([#528](https://github.com/SteerSpec/strspc-manager/issues/528)) ([c8a5bc6](https://github.com/SteerSpec/strspc-manager/commit/c8a5bc649478cd9c7a461e6ff8c2a280a70aa9ee))
* **ruleeval:** move the shared request planning out of the claude provider ([#526](https://github.com/SteerSpec/strspc-manager/issues/526)) ([ae607fe](https://github.com/SteerSpec/strspc-manager/commit/ae607fe1ea36af250340c7932aabf55a7a4d0e1c))

## [1.71.0](https://github.com/SteerSpec/strspc-manager/compare/v1.70.0...v1.71.0) (2026-12-11)


### Features

* **ruleeval:** only a null provider and static-only mean no evaluator ([#513](https://github.com/SteerSpec/strspc-manager/issues/513)) ([ea08d46](https://github.com/SteerSpec/strspc-manager/commit/ea08d46ace8eac5b56535a879bfe374ff0ec3c11))


### Bug Fixes

* **rulelint:** leave structured payloads out of the inline example scan ([#511](https://github.com/SteerSpec/strspc-manager/issues/511)) ([6d31c8b](https://github.com/SteerSpec/strspc-manager/commit/6d31c8ba602629049360bfe5972869f5266c6469))

## [1.70.0](https://github.com/SteerSpec/strspc-manager/compare/v1.69.0...v1.70.0) (2026-12-10)


### Features

* **ruleeval:** add a client for TypeSafe's Jev model ([#500](https://github.com/SteerSpec/strspc-manager/issues/500)) ([a09aa39](https://github.com/SteerSpec/strspc-manager/commit/a09aa39f9dbf2d84f8e5e8344cbf9c096e5f37cd))
* **ruleeval:** put Jev triage in front of the provider from evaluator.triage ([#503](https://github.com/SteerSpec/strspc-manager/issues/503)) ([38b157d](https://github.com/SteerSpec/strspc-manager/commit/38b157de34a407b09f6b489e3f4e415195f5c9ef))
* **ruleeval:** triage rules with Jev before Claude and probe its violations ([#501](https://github.com/SteerSpec/strspc-manager/issues/501)) ([a56a99a](https://github.com/SteerSpec/strspc-manager/commit/a56a99af821a498d8379facac4e60128ad2476a1))

## [1.69.0](https://github.com/SteerSpec/strspc-manager/compare/v1.68.0...v1.69.0) (2026-12-06)


### Features

* **realmlint:** RM015 warns on a _schema/ file the pinned core lacks ([#493](https://github.com/SteerSpec/strspc-manager/issues/493)) ([4ee4e23](https://github.com/SteerSpec/strspc-manager/commit/4ee4e238c6b5bb127b5f3f10b4439f8c27bf3e1f))
* **rulediff:** let a Standard Realm's Published rule end with no successor ([#494](https://github.com/SteerSpec/strspc-manager/issues/494)) ([e5de3f6](https://github.com/SteerSpec/strspc-manager/commit/e5de3f6cdb0265e3ea521382fbe73052fbc70061))


### Documentation

* **result:** say what the pinned core lacks in the RM015 summary ([#495](https://github.com/SteerSpec/strspc-manager/issues/495)) ([65b38ca](https://github.com/SteerSpec/strspc-manager/commit/65b38ca2e61c4fe69be45824a67bb3d4329c40dd))

## [1.68.0](https://github.com/SteerSpec/strspc-manager/compare/v1.67.0...v1.68.0) (2026-12-05)


### Features

* **lint:** report a number written with a sign (RL050, RM033, RSTHSH-008) ([#484](https://github.com/SteerSpec/strspc-manager/issues/484)) ([09ecdf2](https://github.com/SteerSpec/strspc-manager/commit/09ecdf205712a35f868fd5679b0b8771d53ad8dd))
* **rulelint:** report a Rule Set hash that is null (RL049, RSTHSH-007) ([#483](https://github.com/SteerSpec/strspc-manager/issues/483)) ([68bd5f5](https://github.com/SteerSpec/strspc-manager/commit/68bd5f5b61c25ef6d410f1f26abb29dfe3f25e71))


### Bug Fixes

* **inherit:** keep a Published override Published beside an Implemented sibling (RUL-021 r2) ([#487](https://github.com/SteerSpec/strspc-manager/issues/487)) ([e3e763a](https://github.com/SteerSpec/strspc-manager/commit/e3e763a9128d6eb74fb24e462e4a35a063e4c44b))
* **lint:** refuse a lower-case letter in an Entity ID (RL003, ENTUQID-004) ([#485](https://github.com/SteerSpec/strspc-manager/issues/485)) ([9d19f8c](https://github.com/SteerSpec/strspc-manager/commit/9d19f8c3672d09122b7628d008c3dc8fc3bc6a79))
* **result:** say a collision rename works only for an Entity the base lacks (RM012, RR005, RR011) ([#486](https://github.com/SteerSpec/strspc-manager/issues/486)) ([690b2e1](https://github.com/SteerSpec/strspc-manager/commit/690b2e1c03e12244aa340551b69dc4ae349ab252))
* **rulediff:** take a new sub-realm's list from its nearest ancestor in base (RD023, CTRB-006) ([#488](https://github.com/SteerSpec/strspc-manager/issues/488)) ([dbb81c3](https://github.com/SteerSpec/strspc-manager/commit/dbb81c3019cc2e92c035de7cd799c29f4e737ac1))


### Documentation

* **rulediff:** say WithContributors takes the base's list (RD023, CTRB-005) ([#482](https://github.com/SteerSpec/strspc-manager/issues/482)) ([af2b12f](https://github.com/SteerSpec/strspc-manager/commit/af2b12f672e201b8609f360335d3e4d3782f1426))

## [1.67.0](https://github.com/SteerSpec/strspc-manager/compare/v1.66.0...v1.67.0) (2026-12-04)


### Features

* **realmlint:** report a sub-realm dependency its parent also declares (RM032) ([#476](https://github.com/SteerSpec/strspc-manager/issues/476)) ([670ba8a](https://github.com/SteerSpec/strspc-manager/commit/670ba8a3d306a3f86e458aa310d65f6ef12844be))
* **rulediff:** report a Realm version that goes down (RD035) ([#477](https://github.com/SteerSpec/strspc-manager/issues/477)) ([180215f](https://github.com/SteerSpec/strspc-manager/commit/180215f8a2701cdf1ca96fe641114cd6c52b6c62))


### Bug Fixes

* **realmresolve:** let the parent's dependency win over a sub-realm's repeat ([#478](https://github.com/SteerSpec/strspc-manager/issues/478)) ([29520d4](https://github.com/SteerSpec/strspc-manager/commit/29520d46744605b1cf5bf01111712d6fc6b74be3))

## [1.66.0](https://github.com/SteerSpec/strspc-manager/compare/v1.65.1...v1.66.0) (2026-12-02)


### Features

* **rulelint:** report a note on a P/I rule that cites a Draft rule (NTE-045) ([#468](https://github.com/SteerSpec/strspc-manager/issues/468)) ([8010e17](https://github.com/SteerSpec/strspc-manager/commit/8010e17896b58269e1b35aff2d9373fdcae84a00))


### Bug Fixes

* **realmlint:** resolve a Standard Reference in the Realm that declares it (RM029) ([#467](https://github.com/SteerSpec/strspc-manager/issues/467)) ([3bb50aa](https://github.com/SteerSpec/strspc-manager/commit/3bb50aa16b596469ff400238bc156b44236b02bd))
* **rulerefs:** expand RUL-030 ranges and read realm-qualified citations ([#469](https://github.com/SteerSpec/strspc-manager/issues/469)) ([909d312](https://github.com/SteerSpec/strspc-manager/commit/909d312ce432c8308fd197aa2fa020cadb3863cd))


### Performance

* **rulediff:** look up a file's kind once per manifest on its path ([#470](https://github.com/SteerSpec/strspc-manager/issues/470)) ([9119876](https://github.com/SteerSpec/strspc-manager/commit/9119876a33f86fe93a42c46f583d12f850da7cee))

## [1.65.1](https://github.com/SteerSpec/strspc-manager/compare/v1.65.0...v1.65.1) (2026-12-02)


### Bug Fixes

* **rulelint:** check the hash of each contained Entity in RL011 and RD008 ([#464](https://github.com/SteerSpec/strspc-manager/issues/464)) ([a153c70](https://github.com/SteerSpec/strspc-manager/commit/a153c70eb0b042ce7bc1c2065b2d0ff3f140feb2))

## [1.65.0](https://github.com/SteerSpec/strspc-manager/compare/v1.64.0...v1.65.0) (2026-12-02)


### Features

* **rulediff:** cite RUL-031 for an edit in the change that leaves Draft and RUL-027 for revisions ([#455](https://github.com/SteerSpec/strspc-manager/issues/455)) ([731a09e](https://github.com/SteerSpec/strspc-manager/commit/731a09e1e4d476a3de79eacd97f6f7a2243913e7))
* **rulediff:** compare the entity files of the whole tree in CompareDir ([#447](https://github.com/SteerSpec/strspc-manager/issues/447)) ([f9c0125](https://github.com/SteerSpec/strspc-manager/commit/f9c0125a7684ee8eae4b343e6d226308cfcd254b))
* **rulediff:** every Draft rule edit moves the revision; supersedes can't change leaving Draft ([#446](https://github.com/SteerSpec/strspc-manager/issues/446)) ([99217bf](https://github.com/SteerSpec/strspc-manager/commit/99217bf788c6cf5d4fa02f47d8450b1ce7c47241))
* **ruleeval:** refuse a fail_on state that evaluate_on leaves out (SPCFG-013) ([#451](https://github.com/SteerSpec/strspc-manager/issues/451)) ([9fac53c](https://github.com/SteerSpec/strspc-manager/commit/9fac53c32746c0b8c5706be78a061310d6e82031))
* **rulelint:** report a Standard Realm rule that declares overrides (RL047, STDRLM-022) ([#456](https://github.com/SteerSpec/strspc-manager/issues/456)) ([61d2e8e](https://github.com/SteerSpec/strspc-manager/commit/61d2e8e3c8c78b138823eecb676e9a2bb9f9f3f2))

## [1.64.0](https://github.com/SteerSpec/strspc-manager/compare/v1.63.0...v1.64.0) (2026-11-29)


### Features

* **entityops:** promote in a Standard Realm with PromoteRuleWith (STDRLM-010, STDRLM-013) ([#438](https://github.com/SteerSpec/strspc-manager/issues/438)) ([0342a84](https://github.com/SteerSpec/strspc-manager/commit/0342a84438b2dc18ca3530d7fcf74e22a7b2408c))
* **realmlint:** check a Realm's license form and cite RLMMNFST-015 to 017 (RM031) ([#442](https://github.com/SteerSpec/strspc-manager/issues/442)) ([3ceeceb](https://github.com/SteerSpec/strspc-manager/commit/3ceeceb2ecf80c77641e9793c793faf1a4272021))
* **rulediff:** a Draft fix in a Standard Realm supersedes only a Published rule (STDRLM-017) ([#439](https://github.com/SteerSpec/strspc-manager/issues/439)) ([a250c15](https://github.com/SteerSpec/strspc-manager/commit/a250c15d121662b1549477cbaab638d771763000))
* **rulelint:** report a Published rule whose body cites a Draft rule of its Realm tree (RULST-013) ([#440](https://github.com/SteerSpec/strspc-manager/issues/440)) ([d2f5639](https://github.com/SteerSpec/strspc-manager/commit/d2f563950d3f92125e988928289f782dd30a5a62))

## [1.63.0](https://github.com/SteerSpec/strspc-manager/compare/v1.62.0...v1.63.0) (2026-11-29)


### Features

* **rulediff:** list unchanged notes and rule bodies that cite a changed rule (RD034) ([#435](https://github.com/SteerSpec/strspc-manager/issues/435)) ([95af31b](https://github.com/SteerSpec/strspc-manager/commit/95af31bdc4164ea1afffec21b576e19f6019f3c8))

## [1.62.0](https://github.com/SteerSpec/strspc-manager/compare/v1.61.0...v1.62.0) (2026-11-28)


### Features

* **rulelint:** report a live Standard Realm rule without profiles (RL045) ([#429](https://github.com/SteerSpec/strspc-manager/issues/429)) ([d75d67e](https://github.com/SteerSpec/strspc-manager/commit/d75d67e0a4d1958c5d80c70f8e29a1747c4cf25a))


### Bug Fixes

* **result:** clarify RL032, RM019 and RM026 summaries ([#421](https://github.com/SteerSpec/strspc-manager/issues/421)) ([6e909be](https://github.com/SteerSpec/strspc-manager/commit/6e909be45bdd8485dac13e67501ef1ef3ecf87bd))
* **rulediff:** say why RD028 and RD030 hold in surprising layouts ([#420](https://github.com/SteerSpec/strspc-manager/issues/420)) ([6ccfe79](https://github.com/SteerSpec/strspc-manager/commit/6ccfe792a630ac2d072d4391ed1badd4563f3d1b))
* **rulelint:** let a dead code-Realm rule keep its clause; supersede drops it ([#427](https://github.com/SteerSpec/strspc-manager/issues/427)) ([0ef2a91](https://github.com/SteerSpec/strspc-manager/commit/0ef2a91e7b94cb836a92b8964d392df6abde03fd))

## [1.61.0](https://github.com/SteerSpec/strspc-manager/compare/v1.60.1...v1.61.0) (2026-11-27)


### Features

* **rulediff:** report a file's rule codes before its rule set codes ([#417](https://github.com/SteerSpec/strspc-manager/issues/417)) ([1255c38](https://github.com/SteerSpec/strspc-manager/commit/1255c383d4218bbcd14e11041d328987dff34d93))


### Documentation

* **readme:** correct the statefulness note and move it under Behavior ([#415](https://github.com/SteerSpec/strspc-manager/issues/415)) ([2e3f264](https://github.com/SteerSpec/strspc-manager/commit/2e3f264248c0b376611915d4edc6eb04f8810bdb))

## [1.60.1](https://github.com/SteerSpec/strspc-manager/compare/v1.60.0...v1.60.1) (2026-11-27)


### Documentation

* **changelog:** drop the duplicate 1.60.0 entries ([36650cc](https://github.com/SteerSpec/strspc-manager/commit/36650cc64f7cf93a527796665d0082f0776c0be4))
* **changelog:** drop the duplicate 1.60.0 entries ([c426750](https://github.com/SteerSpec/strspc-manager/commit/c42675027be4b02e1c30d5104cc79aac295aa9e1))

## [1.60.0](https://github.com/SteerSpec/strspc-manager/compare/v1.59.0...v1.60.0) (2026-11-27)


### Features

* **rulerefs:** report uncited rules for a coverage set (RF008) ([#410](https://github.com/SteerSpec/strspc-manager/issues/410)) ([bfe061c](https://github.com/SteerSpec/strspc-manager/commit/bfe061c43bbdf4da7aea21671ae719e2ad5c9972))


### Bug Fixes

* **rulelint:** walk only sub_realms entries directly inside the Realm ([#412](https://github.com/SteerSpec/strspc-manager/issues/412)) ([4c3f9d4](https://github.com/SteerSpec/strspc-manager/commit/4c3f9d4fea2093cd0776c1376e82e1c4c96e83cc))

## [1.59.0](https://github.com/SteerSpec/strspc-manager/compare/v1.58.0...v1.59.0) (2026-11-27)


### Features

* keep override_ack notes unchanged in rewrites and diffs (NTE-044) ([#408](https://github.com/SteerSpec/strspc-manager/issues/408)) ([5a466c0](https://github.com/SteerSpec/strspc-manager/commit/5a466c033944e03e81bc37fa0628d56a419fb346))


### Bug Fixes

* **claude:** count the verdict schema in diff request budgets ([#404](https://github.com/SteerSpec/strspc-manager/issues/404)) ([8624e4f](https://github.com/SteerSpec/strspc-manager/commit/8624e4fb4e5495539dfb0722fd7ca982e5b1f7d0))


### Documentation

* **spec:** align revision semantics with RD001 and RD021 ([#403](https://github.com/SteerSpec/strspc-manager/issues/403)) ([8624e4f](https://github.com/SteerSpec/strspc-manager/commit/8624e4fb4e5495539dfb0722fd7ca982e5b1f7d0))

## [1.58.0](https://github.com/SteerSpec/strspc-manager/compare/v1.57.0...v1.58.0) (2026-11-27)


### Features

* **rulediff:** warn when an inherits edit can change an undeclared entity's visibility ([#400](https://github.com/SteerSpec/strspc-manager/issues/400)) ([2dd5a5f](https://github.com/SteerSpec/strspc-manager/commit/2dd5a5f600868dee1df21c8ebe7234bf14643310))

## [1.57.0](https://github.com/SteerSpec/strspc-manager/compare/v1.56.0...v1.57.0) (2026-11-27)


### Features

* **realmresolve:** default an undeclared entity's visibility through what it inherits (ENT-011 r1) ([#397](https://github.com/SteerSpec/strspc-manager/issues/397)) ([fe31e8e](https://github.com/SteerSpec/strspc-manager/commit/fe31e8e5a45705b6060b279677abf69bd1d66e12))

## [1.56.0](https://github.com/SteerSpec/strspc-manager/compare/v1.55.0...v1.56.0) (2026-11-26)


### Features

* **entity:** add the override_ack note type and require it to publish an override ([#390](https://github.com/SteerSpec/strspc-manager/issues/390)) ([d2e2712](https://github.com/SteerSpec/strspc-manager/commit/d2e2712f9d16ca02f6418b2da2ca7dd7825aa0b3))
* **inherit:** a Draft override replaces nothing, and a Published one is enforced as what it replaces ([#392](https://github.com/SteerSpec/strspc-manager/issues/392)) ([7a716c0](https://github.com/SteerSpec/strspc-manager/commit/7a716c026b0c6c98d7c323ed56bf9e85dffa59a7))
* **ruleeval:** evaluate overrides by their enforced state, with the inherited rule as context ([#393](https://github.com/SteerSpec/strspc-manager/issues/393)) ([7cfd356](https://github.com/SteerSpec/strspc-manager/commit/7cfd356cd296fbbc22a28ffbf740640d3d45d0cb))

## [1.55.0](https://github.com/SteerSpec/strspc-manager/compare/v1.54.0...v1.55.0) (2026-11-26)


### Features

* **ruleeval:** split a rule group whose output schema the API refuses as too large ([#384](https://github.com/SteerSpec/strspc-manager/issues/384)) ([09c0c0a](https://github.com/SteerSpec/strspc-manager/commit/09c0c0ae3f5e31c05917e4e1bf5c6a1d24552751))

## [1.54.0](https://github.com/SteerSpec/strspc-manager/compare/v1.53.0...v1.54.0) (2026-11-25)


### Features

* **rulediff:** freeze clause and profiles, flag a change of Realm kind ([#375](https://github.com/SteerSpec/strspc-manager/issues/375)) ([2dc6cb7](https://github.com/SteerSpec/strspc-manager/commit/2dc6cb721c38766ec6a3233a070a39d6119afd7e))


### Bug Fixes

* refuse links, manifest look-alikes and dependency repointing in Realm trees ([#378](https://github.com/SteerSpec/strspc-manager/issues/378)) ([472c8ce](https://github.com/SteerSpec/strspc-manager/commit/472c8ce3f457704be0504891390b520bf1835b51))
* **ruleresolve:** require a local source to be a local directory ([#377](https://github.com/SteerSpec/strspc-manager/issues/377)) ([9fa4792](https://github.com/SteerSpec/strspc-manager/commit/9fa47922b0485b8d876da1aba048b48aa5b6c4d2))

## [1.53.0](https://github.com/SteerSpec/strspc-manager/compare/v1.52.1...v1.53.0) (2026-11-22)


### Features

* **ruleeval:** skip Standard Realm rules and block relabeled ones ([#373](https://github.com/SteerSpec/strspc-manager/issues/373)) ([603beb0](https://github.com/SteerSpec/strspc-manager/commit/603beb0663ba20693284a2eca7bda9f49a65c58f))

## [1.52.1](https://github.com/SteerSpec/strspc-manager/compare/v1.52.0...v1.52.1) (2026-11-14)


### Bug Fixes

* **http:** connect over HTTPS only, except to loopback hosts ([9bf3194](https://github.com/SteerSpec/strspc-manager/commit/9bf31944dd3bb40ccc488c484ffec374c14a72a8))
* **http:** connect over HTTPS only, except to loopback hosts ([b3e505c](https://github.com/SteerSpec/strspc-manager/commit/b3e505c426fcdd481aaed2064a43f9888e607ab4))
* **httpsonly:** check the redirect target before the redirect limit ([cccf91a](https://github.com/SteerSpec/strspc-manager/commit/cccf91ad0611921c4424c303fa6c3fa5682573c6))
* **httpsonly:** recheck a redirect URL after the caller's CheckRedirect ([456204b](https://github.com/SteerSpec/strspc-manager/commit/456204b0f0ef61d5795b542e445c9125a16dfdf5))

## [1.52.0](https://github.com/SteerSpec/strspc-manager/compare/v1.51.0...v1.52.0) (2026-11-10)


### Features

* **entityops:** let a superseded Published rule go to Terminated (RULST-012) ([#364](https://github.com/SteerSpec/strspc-manager/issues/364)) ([b478c05](https://github.com/SteerSpec/strspc-manager/commit/b478c050b55f699e1c86757f8bc33636bccaa4c9))

## [1.51.0](https://github.com/SteerSpec/strspc-manager/compare/v1.50.0...v1.51.0) (2026-11-09)


### Features

* **rulelint:** skip RL021 and RL026 in Standard Realms, and read "e. g." and "eg." as abbreviations in RL022 ([#359](https://github.com/SteerSpec/strspc-manager/issues/359)) ([8453fbf](https://github.com/SteerSpec/strspc-manager/commit/8453fbf4bda93f38a891a0867f0dfd854f1401d2))

## [1.50.0](https://github.com/SteerSpec/strspc-manager/compare/v1.49.0...v1.50.0) (2026-11-09)


### Features

* **ruleeval:** default the claude provider to claude-haiku-5-5 ([#354](https://github.com/SteerSpec/strspc-manager/issues/354)) ([dbd0bee](https://github.com/SteerSpec/strspc-manager/commit/dbd0beeeb0a961465ced91ba77014561a3463c07))

## [1.49.0](https://github.com/SteerSpec/strspc-manager/compare/v1.48.0...v1.49.0) (2026-11-09)


### Features

* **entityops:** set clause and profiles on new rules, and keep them on supersede ([#349](https://github.com/SteerSpec/strspc-manager/issues/349)) ([3b78cbe](https://github.com/SteerSpec/strspc-manager/commit/3b78cbe7ba0c189d95875f80764c02dee3b4982b))

## [1.48.0](https://github.com/SteerSpec/strspc-manager/compare/v1.47.1...v1.48.0) (2026-11-08)


### Features

* **coverage:** compare two reports for regressions, and qualify clauses by realm ([#343](https://github.com/SteerSpec/strspc-manager/issues/343)) ([a2968d7](https://github.com/SteerSpec/strspc-manager/commit/a2968d7001cc4c523eb757c84526ad6241b799f8))

## [1.47.1](https://github.com/SteerSpec/strspc-manager/compare/v1.47.0...v1.47.1) (2026-11-08)


### Bug Fixes

* **ruleeval:** do not take or keep an empty audit judgement ([#339](https://github.com/SteerSpec/strspc-manager/issues/339)) ([a63f1d8](https://github.com/SteerSpec/strspc-manager/commit/a63f1d855e378310af3ce7806c1a76b0f206a706))

## [1.47.0](https://github.com/SteerSpec/strspc-manager/compare/v1.46.0...v1.47.0) (2026-11-08)


### Features

* **coverage:** count figures per status, name exclusions and declarers ([#334](https://github.com/SteerSpec/strspc-manager/issues/334)) ([006392a](https://github.com/SteerSpec/strspc-manager/commit/006392a59d948727f516b2a2d20058fd6a22b144))


### Documentation

* **spec:** say which references get a linked coverage figure ([#333](https://github.com/SteerSpec/strspc-manager/issues/333)) ([727aa3b](https://github.com/SteerSpec/strspc-manager/commit/727aa3be8a1547b4abdd304439f3b3ffb51b562d))

## [1.46.0](https://github.com/SteerSpec/strspc-manager/compare/v1.45.0...v1.46.0) (2026-11-08)


### Features

* **coverage:** measure against linked Standard Realms (x1r) ([#315](https://github.com/SteerSpec/strspc-manager/issues/315)) ([539d8f6](https://github.com/SteerSpec/strspc-manager/commit/539d8f63d8922a88cdea35b9882fee9081cd739e))
* **entity:** support the structured note type ([#322](https://github.com/SteerSpec/strspc-manager/issues/322)) ([05b484f](https://github.com/SteerSpec/strspc-manager/commit/05b484ff033e483b2b6508c40b51e6d6b3ec1a78))
* **lint:** check Standard References against the realm they link (18c.2) ([#314](https://github.com/SteerSpec/strspc-manager/issues/314)) ([40b1a7a](https://github.com/SteerSpec/strspc-manager/commit/40b1a7a388be2cbe5131a1a73c34e7b70a62655d))
* **ruleeval:** audit code as it stands, with numbered lines ([#324](https://github.com/SteerSpec/strspc-manager/issues/324)) ([d717f2b](https://github.com/SteerSpec/strspc-manager/commit/d717f2b59e278097ea065f1c6890672f5ea051de))
* **ruleeval:** audit large file sets in parts, judging their findings ([#326](https://github.com/SteerSpec/strspc-manager/issues/326)) ([0d2df22](https://github.com/SteerSpec/strspc-manager/commit/0d2df22607019a4622ec3809b87676f742eca0ae))
* **ruleeval:** keep what each file holds per rule, so audits rerun on changes ([#327](https://github.com/SteerSpec/strspc-manager/issues/327)) ([7429813](https://github.com/SteerSpec/strspc-manager/commit/74298133b4f6e4835888c5a9b166ff5dff0de577))
* **ruleeval:** opt-in reasons and evidence for compliant verdicts ([#319](https://github.com/SteerSpec/strspc-manager/issues/319)) ([5d42a14](https://github.com/SteerSpec/strspc-manager/commit/5d42a14c2c0c88afb3880a4d1f28aa83cac2d89c))


### Bug Fixes

* **ruleeval:** estimate 2 bytes per token, budget 100k per request ([#321](https://github.com/SteerSpec/strspc-manager/issues/321)) ([9c56d95](https://github.com/SteerSpec/strspc-manager/commit/9c56d95d45e3f35dade4abfd4915f1332d0c4edc))
* **rules:** exempt test functions from GOCONV-007 ([#325](https://github.com/SteerSpec/strspc-manager/issues/325)) ([33285b5](https://github.com/SteerSpec/strspc-manager/commit/33285b55e3e311814596f75044022167836e1bdb))

## [1.45.0](https://github.com/SteerSpec/strspc-manager/compare/v1.44.0...v1.45.0) (2026-11-07)


### Features

* **entityops:** add and update Realm Notes (core 1.21.0, 18c.5) ([#311](https://github.com/SteerSpec/strspc-manager/issues/311)) ([8894e6b](https://github.com/SteerSpec/strspc-manager/commit/8894e6bedf2b8fe822de6bb907c3b7f2506ae635))
* **lint:** check Standard Realm manifests and rules (core 1.21.0, 18c stage 1) ([#310](https://github.com/SteerSpec/strspc-manager/issues/310)) ([a624e68](https://github.com/SteerSpec/strspc-manager/commit/a624e68eb54f40b2ac10b8dc6bcf79e7bf06ba78))

## [1.44.0](https://github.com/SteerSpec/strspc-manager/compare/v1.43.0...v1.44.0) (2026-11-07)


### Features

* **entity:** preserve the core 1.21.0 fields ([#306](https://github.com/SteerSpec/strspc-manager/issues/306)) ([a6a04ae](https://github.com/SteerSpec/strspc-manager/commit/a6a04ae2c08b79d7c6af80d3a90ee4cc5b2d8e73))

## [1.43.0](https://github.com/SteerSpec/strspc-manager/compare/v1.42.0...v1.43.0) (2026-11-06)


### Features

* **rulediff:** add RD024, supersedes is immutable after Draft ([#284](https://github.com/SteerSpec/strspc-manager/issues/284)) ([07df7da](https://github.com/SteerSpec/strspc-manager/commit/07df7dad8794d1ca70017dc7cfd92bb610c1222d))
* **rules:** implement DOC-001 ([#282](https://github.com/SteerSpec/strspc-manager/issues/282)) ([56b41a3](https://github.com/SteerSpec/strspc-manager/commit/56b41a38a6838523ae1250cc4c64c575c8448866))
* **rules:** publish DOC-001 ([#281](https://github.com/SteerSpec/strspc-manager/issues/281)) ([0768520](https://github.com/SteerSpec/strspc-manager/commit/0768520fc7f0c4ea9dbb37076ba210f9540882eb))


### Bug Fixes

* **entity:** end the recursive walk on a wrapped fs.SkipAll ([#296](https://github.com/SteerSpec/strspc-manager/issues/296)) ([62b4cc9](https://github.com/SteerSpec/strspc-manager/commit/62b4cc9ef59bb1c935e054f81ed38ee2c56087c3))
* **entity:** hash numbers like Python's json.dumps ([#297](https://github.com/SteerSpec/strspc-manager/issues/297)) ([091cda8](https://github.com/SteerSpec/strspc-manager/commit/091cda81859ba61e6c3534e7299de0a2c0ec429b))
* **entityops:** compute the new version before editing the file ([#294](https://github.com/SteerSpec/strspc-manager/issues/294)) ([a68c7f5](https://github.com/SteerSpec/strspc-manager/commit/a68c7f586e893929ff69c8e374483d9c2aac9a73))
* **entityops:** reject a signed semver component ([#292](https://github.com/SteerSpec/strspc-manager/issues/292)) ([9a0f138](https://github.com/SteerSpec/strspc-manager/commit/9a0f13877285dd26c87b2d097dd34d620b6fc3b8))
* **rulediff:** validate only changed files in CompareDir, hash new files ([#289](https://github.com/SteerSpec/strspc-manager/issues/289)) ([91ccaf8](https://github.com/SteerSpec/strspc-manager/commit/91ccaf8b8cac12375a6dca8352b2f0792c33ccd3))
* **rulerefs:** do not judge the clauses of declared standards ([#287](https://github.com/SteerSpec/strspc-manager/issues/287)) ([193c7d8](https://github.com/SteerSpec/strspc-manager/commit/193c7d850b6a76056e99e4d97e9f883f4d613d9d))
* **ruleresolve:** reject an empty rule_set.hash in LocalSource ([#283](https://github.com/SteerSpec/strspc-manager/issues/283)) ([a749c28](https://github.com/SteerSpec/strspc-manager/commit/a749c28d0da04f9cc80b8c6204d7724349c06250))
* **ruleresolve:** report a cancelled GitHub fetch as RSV000 ([#290](https://github.com/SteerSpec/strspc-manager/issues/290)) ([1d4fa7c](https://github.com/SteerSpec/strspc-manager/commit/1d4fa7c2fdd552bd84be59986e13c0ea92ee1e39))


### Documentation

* **readme:** make the README a hub and align it with the brand rules ([#288](https://github.com/SteerSpec/strspc-manager/issues/288)) ([029886b](https://github.com/SteerSpec/strspc-manager/commit/029886ba9ad13a11cdadd9c90be3235c87aa43ec))
* **readme:** show the transparent logo ([#298](https://github.com/SteerSpec/strspc-manager/issues/298)) ([3070466](https://github.com/SteerSpec/strspc-manager/commit/3070466ae60111b84f3b98fe335cc0733a99973c))
* **spec:** add $schema to the sub-entity template of §5.2 ([#291](https://github.com/SteerSpec/strspc-manager/issues/291)) ([651c2ea](https://github.com/SteerSpec/strspc-manager/commit/651c2ea0e250aed1b207a27d12d7190c79fe2ce1))
* **spec:** cite the rules that replace RLM-009 and RUL-001 ([#286](https://github.com/SteerSpec/strspc-manager/issues/286)) ([0f73dad](https://github.com/SteerSpec/strspc-manager/commit/0f73dad0b1f73ec8db555e9cb307cd364246a6a8))

## [1.42.0](https://github.com/SteerSpec/strspc-manager/compare/v1.41.0...v1.42.0) (2026-11-06)


### Features

* **contributors:** make the added_by checks errors and retire RD019 ([#275](https://github.com/SteerSpec/strspc-manager/issues/275)) ([477425d](https://github.com/SteerSpec/strspc-manager/commit/477425da7f263f32e075d74221ba280ef9a3053a))


### Documentation

* **rules:** cite the rules that supersede RLM-009 and RUL-001 ([#273](https://github.com/SteerSpec/strspc-manager/issues/273)) ([a160803](https://github.com/SteerSpec/strspc-manager/commit/a1608038c547472365ea780e634fb7907b7e188b))

## [1.41.0](https://github.com/SteerSpec/strspc-manager/compare/v1.40.0...v1.41.0) (2026-11-03)


### Features

* **entityops:** check added_by against contributors and rewrite it ([#263](https://github.com/SteerSpec/strspc-manager/issues/263)) ([071272c](https://github.com/SteerSpec/strspc-manager/commit/071272c6c0bc8860342218e891eb193efc75ff12))
* **rulehistory:** derive entity and rule change history from file versions ([#261](https://github.com/SteerSpec/strspc-manager/issues/261)) ([47bf457](https://github.com/SteerSpec/strspc-manager/commit/47bf4579ac8e3b8bea29dd72ae18443717b43c3e))
* **rulelint:** report added_by values outside the contributor format and list ([#264](https://github.com/SteerSpec/strspc-manager/issues/264)) ([5217f62](https://github.com/SteerSpec/strspc-manager/commit/5217f629ff766959e862a4c616abedfafe7f396b))

## [1.40.0](https://github.com/SteerSpec/strspc-manager/compare/v1.39.0...v1.40.0) (2026-11-03)


### Features

* **entity:** keep realm.contributors in RealmMeta ([#258](https://github.com/SteerSpec/strspc-manager/issues/258)) ([96b816f](https://github.com/SteerSpec/strspc-manager/commit/96b816f760b775afc2a02fdd794b74dabbebe9d0))

## [1.39.0](https://github.com/SteerSpec/strspc-manager/compare/v1.38.0...v1.39.0) (2026-11-03)


### Features

* **rulediff:** accept github:&lt;login&gt; contributor identifiers in RD019 ([#253](https://github.com/SteerSpec/strspc-manager/issues/253)) ([b8c240c](https://github.com/SteerSpec/strspc-manager/commit/b8c240c20d0189a65837d1be294e88653168bbea))

## [1.38.0](https://github.com/SteerSpec/strspc-manager/compare/v1.37.0...v1.38.0) (2026-11-02)


### Features

* **rulelint:** lint each pinned sub-realm against its own core pin ([#242](https://github.com/SteerSpec/strspc-manager/issues/242)) ([28a168d](https://github.com/SteerSpec/strspc-manager/commit/28a168ddd0bf61b723ff0177c7aae36543a86230))

## [1.37.0](https://github.com/SteerSpec/strspc-manager/compare/v1.36.1...v1.37.0) (2026-11-02)


### Features

* **rulelint:** expose unresolved standard notes as structured data ([#235](https://github.com/SteerSpec/strspc-manager/issues/235)) ([56174be](https://github.com/SteerSpec/strspc-manager/commit/56174bee007998e89751d9536f29e7748373c294))


### Bug Fixes

* **entity:** match excluded sub-realm dirs from the realm root ([#236](https://github.com/SteerSpec/strspc-manager/issues/236)) ([cb63dc0](https://github.com/SteerSpec/strspc-manager/commit/cb63dc09c717b91adc065ab3a3f21fefdf81d9b5))
* **result:** list the standard note type in RL010's fix text ([#237](https://github.com/SteerSpec/strspc-manager/issues/237)) ([ccdf380](https://github.com/SteerSpec/strspc-manager/commit/ccdf380342be0cc102c6c3ca1acddc50b26838ad))

## [1.36.1](https://github.com/SteerSpec/strspc-manager/compare/v1.36.0...v1.36.1) (2026-11-01)


### Bug Fixes

* **schema:** keep cache paths inside the cache ([#227](https://github.com/SteerSpec/strspc-manager/issues/227)) ([bcf169d](https://github.com/SteerSpec/strspc-manager/commit/bcf169d4fd3130377116f89d6a6b41244486f97f))

## [1.36.0](https://github.com/SteerSpec/strspc-manager/compare/v1.35.1...v1.36.0) (2026-11-01)


### Features

* **coverage:** report how rules map to external standards ([#224](https://github.com/SteerSpec/strspc-manager/issues/224)) ([71ef4a4](https://github.com/SteerSpec/strspc-manager/commit/71ef4a4e6a0d7e1181b2feb495079e9a2f7636de))
* **entity:** add standards references and standard notes ([#221](https://github.com/SteerSpec/strspc-manager/issues/221)) ([375246b](https://github.com/SteerSpec/strspc-manager/commit/375246badd502b6035446f4aed0179f30fad3843))
* **rulelint:** report inline examples and likely two statements on Draft rules ([#223](https://github.com/SteerSpec/strspc-manager/issues/223)) ([d0ff0e7](https://github.com/SteerSpec/strspc-manager/commit/d0ff0e706c666ce749357358372fefa2a9955312))

## [1.35.1](https://github.com/SteerSpec/strspc-manager/compare/v1.35.0...v1.35.1) (2026-11-01)


### Bug Fixes

* **ruleeval:** tell the model when it sees only part of a diff ([#217](https://github.com/SteerSpec/strspc-manager/issues/217)) ([1b29312](https://github.com/SteerSpec/strspc-manager/commit/1b293128fc60f3e6610111627a19514653fe8e08))

## [1.35.0](https://github.com/SteerSpec/strspc-manager/compare/v1.34.0...v1.35.0) (2026-11-01)


### Features

* **rulerefs:** report text that copies a rule's body (RF007) ([#208](https://github.com/SteerSpec/strspc-manager/issues/208)) ([042c5f5](https://github.com/SteerSpec/strspc-manager/commit/042c5f58842e9e3643bf43703d66a902e08bd1a7))


### Bug Fixes

* **remote:** stop a crafted tar size overflowing the extraction cap ([#202](https://github.com/SteerSpec/strspc-manager/issues/202)) ([cb1ba94](https://github.com/SteerSpec/strspc-manager/commit/cb1ba9475252279dfdff6f1036c4912f6a149e30))

## [1.34.0](https://github.com/SteerSpec/strspc-manager/compare/v1.33.0...v1.34.0) (2026-10-31)


### Features

* **realm:** carry the realm language and reject it on sub-realms ([#199](https://github.com/SteerSpec/strspc-manager/issues/199)) ([e324949](https://github.com/SteerSpec/strspc-manager/commit/e3249490c759a9e85c6c4dcd6a53a1309ee092d8))
* **remote:** report what the cache holds without the network ([#197](https://github.com/SteerSpec/strspc-manager/issues/197)) ([7896096](https://github.com/SteerSpec/strspc-manager/commit/789609669a2a0cb4fc0d572c4154aa1a2ba318d7))

## [1.33.0](https://github.com/SteerSpec/strspc-manager/compare/v1.32.0...v1.33.0) (2026-10-31)


### Features

* **entity:** enforce entity visibility ([#191](https://github.com/SteerSpec/strspc-manager/issues/191)) ([cefb1f2](https://github.com/SteerSpec/strspc-manager/commit/cefb1f28d1c76000d33ba6c121e75d49375811d2))

## [1.32.0](https://github.com/SteerSpec/strspc-manager/compare/v1.31.0...v1.32.0) (2026-10-31)


### Features

* **result:** export a diagnostic code registry ([#186](https://github.com/SteerSpec/strspc-manager/issues/186)) ([54c92be](https://github.com/SteerSpec/strspc-manager/commit/54c92bed732b00ad9c991cac29d5d60f9cafe29f))
* **rulerefs:** validate rule-id citations in text files ([#184](https://github.com/SteerSpec/strspc-manager/issues/184)) ([0183467](https://github.com/SteerSpec/strspc-manager/commit/0183467199220f95a451bbe3d9077059508329ca))

## [1.31.0](https://github.com/SteerSpec/strspc-manager/compare/v1.30.0...v1.31.0) (2026-10-31)


### Features

* **realmresolve:** warn on dead targets and check qualified refs in bodies ([#180](https://github.com/SteerSpec/strspc-manager/issues/180)) ([7abd309](https://github.com/SteerSpec/strspc-manager/commit/7abd309c9c4f9b2c83509b5b59719a6af1e1205c))
* **ruleeval:** read the rules an extends note names with the rule ([#181](https://github.com/SteerSpec/strspc-manager/issues/181)) ([21cf1d8](https://github.com/SteerSpec/strspc-manager/commit/21cf1d8ae59729aa4c69862a5baa5f4ec1b9a116))

## [1.30.0](https://github.com/SteerSpec/strspc-manager/compare/v1.29.0...v1.30.0) (2026-10-31)


### Features

* **realmresolve:** validate qualified references in relation notes ([#175](https://github.com/SteerSpec/strspc-manager/issues/175)) ([e68579d](https://github.com/SteerSpec/strspc-manager/commit/e68579d8cab716e8859c4c13c05cb2973fcba151))


### Documentation

* polish the README and bring it up to date ([#174](https://github.com/SteerSpec/strspc-manager/issues/174)) ([fb2fdd0](https://github.com/SteerSpec/strspc-manager/commit/fb2fdd06502f836ec0eb7f9a6161e5916d4f803a))

## [1.29.0](https://github.com/SteerSpec/strspc-manager/compare/v1.28.1...v1.29.0) (2026-10-31)


### Features

* **remote:** limit the token to allowed owners ([#170](https://github.com/SteerSpec/strspc-manager/issues/170)) ([10ee7f6](https://github.com/SteerSpec/strspc-manager/commit/10ee7f6a6377d7d222dcebc6bc10373a6342498e))

## [1.28.1](https://github.com/SteerSpec/strspc-manager/compare/v1.28.0...v1.28.1) (2026-10-30)


### Documentation

* correct the 1.28.0 changelog ([e0b3967](https://github.com/SteerSpec/strspc-manager/commit/e0b39677e27dcb4d864d67f3f5b117655f024c81))
* correct the 1.28.0 changelog ([44c6d3b](https://github.com/SteerSpec/strspc-manager/commit/44c6d3bd60cfb1fcacdd06758c8f52038ed3b000))

## [1.28.0](https://github.com/SteerSpec/strspc-manager/compare/v1.27.0...v1.28.0) (2026-10-30)


### Features

* **schema:** resolve schemas from the realm's pinned core version ([db426b9](https://github.com/SteerSpec/strspc-manager/commit/db426b9b995d53d1620c9a2860a17561d2e2cc7b))


### Bug Fixes

* **schema:** stop a schema reading files through $ref ([ed6ccbb](https://github.com/SteerSpec/strspc-manager/commit/ed6ccbb5af699bb7e53d17f8ae43c72cf6fe0749))

## [1.27.0](https://github.com/SteerSpec/strspc-manager/compare/v1.26.0...v1.27.0) (2026-10-30)


### Features

* **realmlint:** check dependency pins and schema drift (RM014-RM016) ([336c8eb](https://github.com/SteerSpec/strspc-manager/commit/336c8ebf71b637f7056d80b758650f6942111c2d))
* **realmlint:** check dependency pins and schema drift (RM014-RM016) ([197735e](https://github.com/SteerSpec/strspc-manager/commit/197735ece76ac8975885e59b3f20625f577f269a))
* **rulediff:** reject a malformed added_by (RD019) ([55b6872](https://github.com/SteerSpec/strspc-manager/commit/55b6872c08dd966ec2fe7618019e42ac4e66a79c))
* **rulediff:** reject a malformed added_by (RD019) ([c0bf37f](https://github.com/SteerSpec/strspc-manager/commit/c0bf37ffddb53886f7bc2a0bab6dccf76689ffdc))
* **rulelint:** check rule bodies (RL019-RL022) ([571ecfa](https://github.com/SteerSpec/strspc-manager/commit/571ecfac412243b4f8223af318028b4029c4b6f7))
* **rulelint:** check rule bodies (RL019-RL022) ([a742dbd](https://github.com/SteerSpec/strspc-manager/commit/a742dbd89354b9e1d5c67880223baa2151cca60f))


### Bug Fixes

* **realmlint:** compare _schema only with the core that was pinned ([1df1aff](https://github.com/SteerSpec/strspc-manager/commit/1df1affa294f6d95f7c04ca5d6e692f5d673f647))
* **rulediff:** enforce DNS length limits on an added_by domain ([d48fec5](https://github.com/SteerSpec/strspc-manager/commit/d48fec514018bb5c7f01691aa3c12c829375550b))
* **rulediff:** validate added_by with stricter grammars ([b55b2cb](https://github.com/SteerSpec/strspc-manager/commit/b55b2cb94891946b32622ee74966cb0602cd1211))
* **rulediff:** validate the domain labels of an added_by address ([25c3306](https://github.com/SteerSpec/strspc-manager/commit/25c33064513b7e61a8fc196c41a90466270efb38))
* **rulelint:** see a sentence ending in a closing quote or bracket ([acdd9d4](https://github.com/SteerSpec/strspc-manager/commit/acdd9d473dc7c150fbd5ef4c85b406b834f95e63))
* **rulelint:** tighten the RL021 and RL022 detectors ([78dfb25](https://github.com/SteerSpec/strspc-manager/commit/78dfb25597b2917edf82b3cd3e15bed70728038f))
* **rulelint:** treat initialisms as abbreviations in RL022 ([546f2fe](https://github.com/SteerSpec/strspc-manager/commit/546f2fe5ca68d65a21484be225612f1beb502fc6))


### Documentation

* **spec:** list the body checks in the format linter workflow ([eb47057](https://github.com/SteerSpec/strspc-manager/commit/eb4705722ecd3b55b838b899ecc690cbe67fd71e))

## [1.26.0](https://github.com/SteerSpec/strspc-manager/compare/v1.25.0...v1.26.0) (2026-10-29)


### Features

* **render:** list inherited rules with WithInheritance ([f8ef4b7](https://github.com/SteerSpec/strspc-manager/commit/f8ef4b748af74ffe63c04bd71b30af5b85a0cd3b))

## [1.25.0](https://github.com/SteerSpec/strspc-manager/compare/v1.24.0...v1.25.0) (2026-10-29)


### Features

* **ruleeval:** carry inheritance into the evaluator prompt and cache key ([2e9c467](https://github.com/SteerSpec/strspc-manager/commit/2e9c46786558f34548d68df116219cf9bf4b90f4))
* **ruleeval:** carry inheritance into the evaluator prompt and cache key ([57e90e0](https://github.com/SteerSpec/strspc-manager/commit/57e90e0a3f143d47b7d45b13a7ddea2344642834))


### Bug Fixes

* **ruleeval:** name the inheriting entity for inherited replacements; key cache by entity ([b3e9c8c](https://github.com/SteerSpec/strspc-manager/commit/b3e9c8cd574ecffc7b4067bc4e3d3335e3fc2831))
* **ruleeval:** name the overriding entity in overridden-by markers ([bded9d2](https://github.com/SteerSpec/strspc-manager/commit/bded9d2b2fa55b69a859733990dbc45473dda3d9))

## [1.24.0](https://github.com/SteerSpec/strspc-manager/compare/v1.23.0...v1.24.0) (2026-10-29)


### Features

* **realmresolve:** resolve inheritance chains across realms with RR013-RR016 ([74de352](https://github.com/SteerSpec/strspc-manager/commit/74de3525a92bf050842bf10d75e24743796dc787))
* **realmresolve:** resolve inheritance chains across realms with RR013-RR016 ([6fe8985](https://github.com/SteerSpec/strspc-manager/commit/6fe898534117486963d5062b2035519c4075921f))


### Bug Fixes

* **realmresolve:** report a failed dependency for its sub-realm qualifiers ([1b61b74](https://github.com/SteerSpec/strspc-manager/commit/1b61b7491a8fbdc0c54f9afb1cbe6394b07765d3))
* **realmresolve:** use manifest sub-realms, skip superseded overrides, share failed loads ([639eab8](https://github.com/SteerSpec/strspc-manager/commit/639eab8295364d6f8074bd353a73c2b33ab98801))

## [1.23.0](https://github.com/SteerSpec/strspc-manager/compare/v1.22.0...v1.23.0) (2026-10-29)


### Features

* **entity:** add inherits and overrides fields with RL016-RL018, RD017-RD018 ([8ee610c](https://github.com/SteerSpec/strspc-manager/commit/8ee610c4cba0699de564c89c946822299c348963))
* **entity:** add inherits and overrides fields with RL016-RL018, RD017-RD018 ([06cb975](https://github.com/SteerSpec/strspc-manager/commit/06cb975bea53089622ec9a747b2a4754e2ca801d))


### Bug Fixes

* **realmlint:** lint a directory's entity files together for RL017 ([d24c22c](https://github.com/SteerSpec/strspc-manager/commit/d24c22c8c38c1a16bf0c21d57f27641cdb7e55fd))
* **rulelint:** index superseders across the scan for RL017 ([535643d](https://github.com/SteerSpec/strspc-manager/commit/535643d59c27a43ff0da6cc9e0253de32e0e8548))
* **rulelint:** keep rules live under abandoned superseders and check chains in single files ([b3c8983](https://github.com/SteerSpec/strspc-manager/commit/b3c8983289042aa8ce7b7ec534caf1320e071236))

## [1.22.0](https://github.com/SteerSpec/strspc-manager/compare/v1.21.0...v1.22.0) (2026-10-28)


### Features

* **realmlint:** reject a sub-realm rule_identifier_format (RM013) ([069f3de](https://github.com/SteerSpec/strspc-manager/commit/069f3deff0992af7a2244b0d190267dd4b040acd))
* **render:** honour a realm's rule_identifier_format ([4634334](https://github.com/SteerSpec/strspc-manager/commit/4634334ea175a77c0b506da67d0d1eef7457fdc8))
* **render:** honour a realm's rule_identifier_format ([3338bf6](https://github.com/SteerSpec/strspc-manager/commit/3338bf636e4c94f80729f36676ceae81363acd60))

## [1.21.0](https://github.com/SteerSpec/strspc-manager/compare/v1.20.0...v1.21.0) (2026-10-28)


### Features

* **entityops:** add UpdateNote to change a note's content and/or type ([60e3f1a](https://github.com/SteerSpec/strspc-manager/commit/60e3f1a88fbf547f0cd3b89ddb4f2dc63bd90fba))
* **entityops:** add UpdateNote to change a note's content and/or type ([4374aa0](https://github.com/SteerSpec/strspc-manager/commit/4374aa0f571f5a60b1e7372685a0e3f256b77804))


### Bug Fixes

* **entityops:** keep UpdateNoteContent error order for empty content ([d2be66d](https://github.com/SteerSpec/strspc-manager/commit/d2be66d4a978e295fc6d04ac4841a6aee33a6cde))
* **entityops:** validate only an explicitly supplied note type ([3806460](https://github.com/SteerSpec/strspc-manager/commit/38064602a006c231f61f9e3c449a0badedce9a5f))


### Documentation

* **readme:** describe render without a configurable rule-ID format ([c64970f](https://github.com/SteerSpec/strspc-manager/commit/c64970f4fbd8898eaf2fbe676f518a6a424ba557))
* **readme:** document entityops, remote, render and evalcache packages ([8e92999](https://github.com/SteerSpec/strspc-manager/commit/8e92999beb3f7589e438c7d73c027a9ca83c9226))
* **readme:** document entityops, remote, render and evalcache packages ([52554fc](https://github.com/SteerSpec/strspc-manager/commit/52554fc46d2ba8bfaf832dfdcb0aceae80920d5f))
* **readme:** exclude NewFile from the entityops version-bump sentence ([f83048b](https://github.com/SteerSpec/strspc-manager/commit/f83048b75203614ae808cfaf90f11b420ed5c741))

## [1.20.0](https://github.com/SteerSpec/strspc-manager/compare/v1.19.0...v1.20.0) (2026-10-28)


### Features

* **notes:** enforce note versioning contract (NTE-008..011) ([ef6227f](https://github.com/SteerSpec/strspc-manager/commit/ef6227f7afddf8ea0642451dbf903e2247b24509))
* **notes:** enforce note versioning contract (NTE-008..011) ([7ef9dcd](https://github.com/SteerSpec/strspc-manager/commit/7ef9dcd8f031a5e5678dc8994fab9de088416336)), closes [#123](https://github.com/SteerSpec/strspc-manager/issues/123)


### Bug Fixes

* **rulediff:** report revision drift on append-only notes (RD013) ([62570cb](https://github.com/SteerSpec/strspc-manager/commit/62570cb39b81bbd0b2fff6f1c505ec9d9487b0ab))
* **rulelint:** reject note number 00 (RL015) ([09d7200](https://github.com/SteerSpec/strspc-manager/commit/09d72008ac61be711ddacaa6d39191463500755b))
* **rulelint:** reject rule number 000 (RL005) ([0702c11](https://github.com/SteerSpec/strspc-manager/commit/0702c114ca1d420dc963e0da627c54e233d120fd))
* **rulelint:** reject rule number 000 (RL005) ([3720ffd](https://github.com/SteerSpec/strspc-manager/commit/3720ffd9bed179d00d55e462d3acf3886b007f79))

## [1.19.0](https://github.com/SteerSpec/strspc-manager/compare/v1.18.1...v1.19.0) (2026-10-24)


### Features

* **lint:** enforce MOD-001 and MOD-005 with forbidigo and depguard ([b72af12](https://github.com/SteerSpec/strspc-manager/commit/b72af12e450b195511222800aa6f7de343f308fc))
* **rules:** promote MOD-001..005 to Implemented ([5b1c29e](https://github.com/SteerSpec/strspc-manager/commit/5b1c29eabdf5cf0b85584e6c614c410a122e4e7e))
* **rules:** promote MOD-001..005 to Implemented with deterministic enforcement ([9025f94](https://github.com/SteerSpec/strspc-manager/commit/9025f945e31912cd66ae0b61c370d1a668436c40))

## [1.18.1](https://github.com/SteerSpec/strspc-manager/compare/v1.18.0...v1.18.1) (2026-10-22)


### Bug Fixes

* **entity:** honour a wrapped fs.SkipAll in walkShallow; enable errorlint ([7935d2d](https://github.com/SteerSpec/strspc-manager/commit/7935d2ddf2d83202d20017c72a8233536ec290dd))
* **entity:** honour a wrapped fs.SkipAll in walkShallow; enable errorlint; GOCONV-004/007 → Implemented ([7542bff](https://github.com/SteerSpec/strspc-manager/commit/7542bff8ed8d76d7fcb252aeda2f83c081eecc46))

## [1.18.0](https://github.com/SteerSpec/strspc-manager/compare/v1.17.0...v1.18.0) (2026-10-21)


### Features

* **evalcache:** accept a context in Open and enforce GOCONV-005 ([3e2da82](https://github.com/SteerSpec/strspc-manager/commit/3e2da8290681ffa2edfb71bca61a7e9b7047089b))
* **evalcache:** accept a context in Open and enforce GOCONV-005 with contextcheck and noctx ([a2f077a](https://github.com/SteerSpec/strspc-manager/commit/a2f077a99ae4e2d473d28b539efa22a0482aff84))

## [1.17.0](https://github.com/SteerSpec/strspc-manager/compare/v1.16.5...v1.17.0) (2026-10-21)


### Features

* **rulelint,realmlint:** accept a context in the lint entry points ([dd11bcc](https://github.com/SteerSpec/strspc-manager/commit/dd11bccc645f69f2cf5c7b169f3c8174b4658bfe))
* **rulelint,realmlint:** accept a context in the lint entry points ([b8aedee](https://github.com/SteerSpec/strspc-manager/commit/b8aedee11157d7abc96a24aa5b3163c38b2f1ba1))

## [1.16.5](https://github.com/SteerSpec/strspc-manager/compare/v1.16.4...v1.16.5) (2026-10-21)


### Bug Fixes

* **claude:** keep the SDK error reachable behind ErrUnavailable for 401/403/404 ([a91b67e](https://github.com/SteerSpec/strspc-manager/commit/a91b67e948f0835d99372af4595bd81804d0a7bd))
* **claude:** keep the SDK error reachable behind ErrUnavailable for 401/403/404 ([e11581a](https://github.com/SteerSpec/strspc-manager/commit/e11581aa5ed8e35162c21c6c4d4255f4e9777ac0)), closes [#82](https://github.com/SteerSpec/strspc-manager/issues/82)
* **evalcache:** close the replacement before renaming; lost reopen is ErrLocked ([32218e6](https://github.com/SteerSpec/strspc-manager/commit/32218e63d048223407cc460e7851722201d71063))
* **evalcache:** recreate a corrupt cache through a temp file and rename ([d473d64](https://github.com/SteerSpec/strspc-manager/commit/d473d64b15db1b427fda2b179dc34d54a4d5103e))
* **evalcache:** recreate a corrupt cache through a temp file and rename ([aafe4df](https://github.com/SteerSpec/strspc-manager/commit/aafe4df8ca64bdc2c97d112ee140c125f934f78c)), closes [#98](https://github.com/SteerSpec/strspc-manager/issues/98)

## [1.16.4](https://github.com/SteerSpec/strspc-manager/compare/v1.16.3...v1.16.4) (2026-10-21)


### Documentation

* **code:** document interface methods and anonymous struct fields ([8a2600a](https://github.com/SteerSpec/strspc-manager/commit/8a2600a0f6e744dd93492f121c1f17ed3794a784))
* **code:** give every exported constant and field a doc comment ([6519945](https://github.com/SteerSpec/strspc-manager/commit/651994527e4600cb818cd29e38632436d49ee35a))
* **code:** give every exported constant and field a doc comment ([fe6489f](https://github.com/SteerSpec/strspc-manager/commit/fe6489f57da860b88911bd23f0127afc1db255e3)), closes [#82](https://github.com/SteerSpec/strspc-manager/issues/82)
* **code:** make every field comment leading; fix two inaccurate comments ([1189b3f](https://github.com/SteerSpec/strspc-manager/commit/1189b3fbadab2574d125b2265064b541b17ba10a)), closes [#82](https://github.com/SteerSpec/strspc-manager/issues/82)

## [1.16.3](https://github.com/SteerSpec/strspc-manager/compare/v1.16.2...v1.16.3) (2026-10-21)


### Documentation

* **spec:** describe every diagnostic code and test that none is missing ([795f09b](https://github.com/SteerSpec/strspc-manager/commit/795f09b0682a7c7bddad69a235f926c95026ee9e))
* **spec:** describe every diagnostic code and test that none is missing ([5a8f5eb](https://github.com/SteerSpec/strspc-manager/commit/5a8f5eb6d2a2d4b10327c5b0939f085eda0546ce)), closes [#81](https://github.com/SteerSpec/strspc-manager/issues/81)
* **spec:** document the eval-cache EC001 diagnostic ([0a11224](https://github.com/SteerSpec/strspc-manager/commit/0a1122481a58522b2760a0bf752405259fe617de))
* **spec:** point the dependencies row at the renumbered Remote Sources section ([6fa33e6](https://github.com/SteerSpec/strspc-manager/commit/6fa33e61c1cc3d5662428f08eed84d323e3c2eae))

## [1.16.2](https://github.com/SteerSpec/strspc-manager/compare/v1.16.1...v1.16.2) (2026-10-20)


### Bug Fixes

* **claude:** let the detail step withdraw a verdict; name lifecycle states and fixtures in the prompt ([e2de160](https://github.com/SteerSpec/strspc-manager/commit/e2de1602d6e427b2d44c339a73ef064b2618dca9))
* **claude:** let the detail step withdraw a verdict; name lifecycle states and fixtures in the prompt ([d1e6878](https://github.com/SteerSpec/strspc-manager/commit/d1e68781b8ca9c230fbe5626a389a0089fdd2008)), closes [#87](https://github.com/SteerSpec/strspc-manager/issues/87)
* **claude:** reject a detail without a verdict; keep withdrawal details across chunks ([7de2a89](https://github.com/SteerSpec/strspc-manager/commit/7de2a895be27ebb6db5849a9243b9f2699a6f62e))

## [1.16.1](https://github.com/SteerSpec/strspc-manager/compare/v1.16.0...v1.16.1) (2026-10-20)


### Bug Fixes

* **claude:** keep the decode and SDK errors reachable as wrapped causes ([2d8c7c5](https://github.com/SteerSpec/strspc-manager/commit/2d8c7c59edecef028371b2fb47672066ea989f05))
* **claude:** keep the decode and SDK errors reachable as wrapped causes ([d64f943](https://github.com/SteerSpec/strspc-manager/commit/d64f9437f41190c573b92e9273f6f8aa458db613)), closes [#82](https://github.com/SteerSpec/strspc-manager/issues/82)
* **realmlint:** validate sub-realm manifests and _schema/ like the parent ([7418c56](https://github.com/SteerSpec/strspc-manager/commit/7418c56b37e8d8fdd62a5c6f87651e6e18c7c870))
* **realmlint:** validate sub-realm manifests and _schema/ like the parent ([74a8013](https://github.com/SteerSpec/strspc-manager/commit/74a8013374580f34a7ab2c6b6f08039568b784b6)), closes [#83](https://github.com/SteerSpec/strspc-manager/issues/83)

## [1.16.0](https://github.com/SteerSpec/strspc-manager/compare/v1.15.1...v1.16.0) (2026-10-20)


### Features

* **rules:** add the dev.steerspec.manager realm and dogfood CI ([#76](https://github.com/SteerSpec/strspc-manager/issues/76)) ([2874aff](https://github.com/SteerSpec/strspc-manager/commit/2874aff2a21d75cb305aadb6c515bcef7fecb3d6))


### Bug Fixes

* **ruleeval:** key verdicts by rule id so every rule gets one ([#78](https://github.com/SteerSpec/strspc-manager/issues/78)) ([7e4574c](https://github.com/SteerSpec/strspc-manager/commit/7e4574c606540e7fa846469497b389d307875c2b))

## [1.15.1](https://github.com/SteerSpec/strspc-manager/compare/v1.15.0...v1.15.1) (2026-10-19)


### Bug Fixes

* **realmresolve:** rebase relative dependencies of remote realms onto their origin ([#74](https://github.com/SteerSpec/strspc-manager/issues/74)) ([9b0f02f](https://github.com/SteerSpec/strspc-manager/commit/9b0f02f32ff57fce3ff5daa0066e26247c8b0805))

## [1.15.0](https://github.com/SteerSpec/strspc-manager/compare/v1.14.1...v1.15.0) (2026-10-18)


### Features

* **resolve:** github:// rule sources and remote realm dependencies ([#70](https://github.com/SteerSpec/strspc-manager/issues/70)) ([778e056](https://github.com/SteerSpec/strspc-manager/commit/778e056abf70f9ad668fd2271e8bf560ab17dd6e))
* **ruleeval:** Claude evaluator, batching, evaluation cache ([#71](https://github.com/SteerSpec/strspc-manager/issues/71)) ([cba41c4](https://github.com/SteerSpec/strspc-manager/commit/cba41c446bd067c008c359d85f76d568ede41939))

## [1.14.1](https://github.com/SteerSpec/strspc-manager/compare/v1.14.0...v1.14.1) (2026-03-28)


### Bug Fixes

* match Python canonical JSON in Blake3 hash computation ([a42423c](https://github.com/SteerSpec/strspc-manager/commit/a42423c25350038829fe3dd292755c67e2af97b5))

## [1.14.0](https://github.com/SteerSpec/strspc-manager/compare/v1.13.0...v1.14.0) (2026-03-26)


### Features

* **realmresolve:** add sub-realm discovery and resolution ([28f0678](https://github.com/SteerSpec/strspc-manager/commit/28f0678926d7ba3092f4681372190ac3d808deb3))
* **rulelint:** make LintRealm sub-realm-aware with global cross-refs ([11060f9](https://github.com/SteerSpec/strspc-manager/commit/11060f9d643c1a3bf3164550ec59b8e3d4fff177))
* **rulelint:** make LintRealm sub-realm-aware with global cross-refs ([5cd7ad5](https://github.com/SteerSpec/strspc-manager/commit/5cd7ad5e025a343507d88d56d6a86bb052f9fc6a))


### Bug Fixes

* **realmresolve:** absolute subDir path, richer collision messages, traversal test ([5ec8188](https://github.com/SteerSpec/strspc-manager/commit/5ec8188ba0a95cda075d528e5b496ae0c7c09ed4))
* **realmresolve:** address PR review — WithExcludeDirs, path traversal, testdata ([2523673](https://github.com/SteerSpec/strspc-manager/commit/25236734c3d371733d84d1a7ac0516cb7e33bdf4))
* **realmresolve:** reject volume-prefixed names, fix sibling EUID tracking ([36e1a32](https://github.com/SteerSpec/strspc-manager/commit/36e1a321b68f75499cd7a2dcc259fceefd92f7ae))
* **rulelint:** deduplicate lintDir via lintDirCollect, remove misleading test ([ac59ec7](https://github.com/SteerSpec/strspc-manager/commit/ac59ec7558d898e58dae497ec25437a9f9b783f7))

## [1.13.0](https://github.com/SteerSpec/strspc-manager/compare/v1.12.0...v1.13.0) (2026-03-26)


### Features

* **realmlint:** add WithExcludeDirs walker option and sub-realm validation ([fb5f8fa](https://github.com/SteerSpec/strspc-manager/commit/fb5f8fa2cae224e55fd0befd9e523c62963bbea6))


### Bug Fixes

* **realmlint:** address PR review — path traversal, error detail, EUID scoping ([58be9de](https://github.com/SteerSpec/strspc-manager/commit/58be9de6f6e9f64502d23cbfab7ebd3e215e2599))
* **realmlint:** distinguish ENOENT from other errors in RM008 ([397fb3e](https://github.com/SteerSpec/strspc-manager/commit/397fb3efb6812286b91e234a89f1b7c611e79621))

## [1.12.0](https://github.com/SteerSpec/strspc-manager/compare/v1.11.0...v1.12.0) (2026-03-26)


### Features

* **entity:** add SubRealms field and spec sub-realm section ([1496322](https://github.com/SteerSpec/strspc-manager/commit/1496322b6eefe8315a59f92e4ee815889b90a532))
* **entity:** add SubRealms field and spec sub-realm section ([4236eed](https://github.com/SteerSpec/strspc-manager/commit/4236eed37b75def72ce3a67fccf070f2bac40ba1))

## [1.11.0](https://github.com/SteerSpec/strspc-manager/compare/v1.10.2...v1.11.0) (2026-03-25)


### Features

* **realmresolve:** implement local path dependency resolution ([999482f](https://github.com/SteerSpec/strspc-manager/commit/999482f9ee7fd00295a50de0938f2703afcf267c))
* **rulelint:** add LintRealm for recursive cross-entity validation ([1f80312](https://github.com/SteerSpec/strspc-manager/commit/1f80312893890574763e7ed89653221c54da4493))
* **rulelint:** add LintRealm for recursive cross-entity validation ([9bf24ec](https://github.com/SteerSpec/strspc-manager/commit/9bf24ec1182ede25c18b490564d220046fa8b33d))


### Bug Fixes

* **realmresolve:** address PR [#56](https://github.com/SteerSpec/strspc-manager/issues/56) review — security, correctness, completeness ([39f34a1](https://github.com/SteerSpec/strspc-manager/commit/39f34a1efd89ac97c8050aa0ac5a5b4bc48f5c65))
* **realmresolve:** early ctx check and stricter cancellation test ([78e69db](https://github.com/SteerSpec/strspc-manager/commit/78e69db4e733560896c1ce5e98b126a41a0bf63d))
* **rulelint:** address PR [#57](https://github.com/SteerSpec/strspc-manager/issues/57) review comments ([713f773](https://github.com/SteerSpec/strspc-manager/commit/713f773455a4b355edbd99ecdc53513bdd022462))


### Documentation

* **realmresolve:** fix EUIDs comment to reflect absolute paths ([c243399](https://github.com/SteerSpec/strspc-manager/commit/c243399a8e659b6c683eeae102a39ea851250e51))

## [1.10.2](https://github.com/SteerSpec/strspc-manager/compare/v1.10.1...v1.10.2) (2026-03-25)


### Bug Fixes

* **entity:** address PR [#50](https://github.com/SteerSpec/strspc-manager/issues/50) review comments ([c37038e](https://github.com/SteerSpec/strspc-manager/commit/c37038efae7f66e4a5e7e1dfd900b6520eaea894))
* **entity:** address PR [#50](https://github.com/SteerSpec/strspc-manager/issues/50) review round 2 ([1b24a37](https://github.com/SteerSpec/strspc-manager/commit/1b24a377ef6dc0a0ec9bd3fd9d744b1a1c848074))


### Refactoring

* **entity:** extract shared WalkEntityFiles utility ([92b08bf](https://github.com/SteerSpec/strspc-manager/commit/92b08bf2f24735e570286ce0334c96f574b9631b))
* **entity:** extract shared WalkEntityFiles utility ([a308132](https://github.com/SteerSpec/strspc-manager/commit/a308132675d9725d42da43129d66a41338f5bf57))

## [1.10.1](https://github.com/SteerSpec/strspc-manager/compare/v1.10.0...v1.10.1) (2026-03-25)


### Refactoring

* **entity:** move state constants and transition logic from entityops to entity ([58d50c6](https://github.com/SteerSpec/strspc-manager/commit/58d50c63a38ce78533f535634643a41db249acf2)), closes [#45](https://github.com/SteerSpec/strspc-manager/issues/45)
* **entity:** move state constants from entityops to entity ([5a3d413](https://github.com/SteerSpec/strspc-manager/commit/5a3d413ffd30ed520e9f1cb89701a4057dada82f))


### Documentation

* design spec for moving state constants to entity package ([4d78461](https://github.com/SteerSpec/strspc-manager/commit/4d784618fbead9a7bf1cdf16e74e248dfc7ef110))

## [1.10.0](https://github.com/SteerSpec/strspc-manager/compare/v1.9.0...v1.10.0) (2026-03-25)


### Features

* **ruleeval:** implement evaluation loop with pluggable AI providers ([44e25f5](https://github.com/SteerSpec/strspc-manager/commit/44e25f58ad49446b0b843368d83356da68ebe3bf))
* **ruleeval:** implement evaluation loop with pluggable AI providers ([618b101](https://github.com/SteerSpec/strspc-manager/commit/618b1015924a1fad991522da75bce312c6ea3e50)), closes [#3](https://github.com/SteerSpec/strspc-manager/issues/3)


### Bug Fixes

* **ruleeval:** address Copilot review — nil guard, unknown verdict, message fix ([3f55a0e](https://github.com/SteerSpec/strspc-manager/commit/3f55a0eb6038df61796ddcc50f265317706849ae))


### Refactoring

* **ruleeval:** use entityops state constants instead of string literals ([d68587d](https://github.com/SteerSpec/strspc-manager/commit/d68587d3b664d69bab9f5b2877661a52ae283bc1))

## [1.9.0](https://github.com/SteerSpec/strspc-manager/compare/v1.8.0...v1.9.0) (2026-03-25)


### Features

* **ruleresolve:** implement local-path rule resolution (MVP) ([9d01ec2](https://github.com/SteerSpec/strspc-manager/commit/9d01ec253a77bf969828cdd91dd9067867adebee))
* **ruleresolve:** implement local-path rule resolution (MVP) ([b54e341](https://github.com/SteerSpec/strspc-manager/commit/b54e341a46fcda106d02ae977af72120ea3f3497)), closes [#4](https://github.com/SteerSpec/strspc-manager/issues/4)


### Bug Fixes

* **ruleresolve:** address PR review feedback ([ad403de](https://github.com/SteerSpec/strspc-manager/commit/ad403de944848f424a3841fd653098488df3f083))
* **ruleresolve:** address PR review feedback (round 2) ([0fb837b](https://github.com/SteerSpec/strspc-manager/commit/0fb837bcc249ba99b189f765b6d77d0fb5abf5e4))
* **ruleresolve:** address PR review feedback (round 3) ([6248caf](https://github.com/SteerSpec/strspc-manager/commit/6248caf71e7361632d0636a2a4152a65e0e7bd37))
* **ruleresolve:** canonicalize ResolvedSource for collision detection ([aa1eefe](https://github.com/SteerSpec/strspc-manager/commit/aa1eefe1f03398a7c0a6384e40aa32cfe471dbec))
* **ruleresolve:** clean up RSV000 message and assert code in test ([abf21f4](https://github.com/SteerSpec/strspc-manager/commit/abf21f451ee400c8f695b53880b6d569d49ba5da))
* **ruleresolve:** resolve BaseDir at construction, use file path in RSV005 ([963f170](https://github.com/SteerSpec/strspc-manager/commit/963f1706fb338d7b100649cb853ca96c0f50eebc))

## [1.8.0](https://github.com/SteerSpec/strspc-manager/compare/v1.7.1...v1.8.0) (2026-03-24)


### Features

* **rulediff:** add Compare/CompareNew/CompareDir package-level API ([0706f16](https://github.com/SteerSpec/strspc-manager/commit/0706f16b9fd144eeb8dcb3a6b9cc5a8fde6af0cf))
* **rulediff:** implement 12 lifecycle checks (§7.2) ([d0cd9e7](https://github.com/SteerSpec/strspc-manager/commit/d0cd9e7f646525a4a8aebf456e1acaae39f1d0c7))
* **rulediff:** implement 12 lifecycle checks (§7.2) ([781e315](https://github.com/SteerSpec/strspc-manager/commit/781e315f1b2bd955dc4fd52ce3e3cea61e2365ae)), closes [#2](https://github.com/SteerSpec/strspc-manager/issues/2)


### Bug Fixes

* **rulediff:** address second-round Copilot review comments ([66dadf7](https://github.com/SteerSpec/strspc-manager/commit/66dadf75e27120d07e37f13b1e6574bf0df62c23))
* **rulediff:** address three Copilot PR review comments ([4e7e56f](https://github.com/SteerSpec/strspc-manager/commit/4e7e56f06f4c1be62223f2c1b70f0d5d84cfd601))
* **rulediff:** scope RD006 to transition and add RD008 positive test ([85b54bc](https://github.com/SteerSpec/strspc-manager/commit/85b54bc5c3d424736c9b40490ac97f47265276af))
* **rulediff:** scope RD007/RD009 to root entity and clarify error message ([213b1af](https://github.com/SteerSpec/strspc-manager/commit/213b1af047f07a5c9655256cae045823fa514b04))

## [1.7.1](https://github.com/SteerSpec/strspc-manager/compare/v1.7.0...v1.7.1) (2026-03-23)


### Bug Fixes

* address PR review comments in CLAUDE.md ([adf8c1f](https://github.com/SteerSpec/strspc-manager/commit/adf8c1f19689455e89a18f0f46e6af9400b8a348))


### Documentation

* add Rule Manager Spec and CLAUDE.md ([e1509af](https://github.com/SteerSpec/strspc-manager/commit/e1509af3b342256aeb9b53f96d27fa97a44191fa))
* add Rule Manager Spec and CLAUDE.md ([cd7a59f](https://github.com/SteerSpec/strspc-manager/commit/cd7a59fb448c4c13d77c5617663fae80236e39a4))

## [1.7.0](https://github.com/SteerSpec/strspc-manager/compare/v1.6.0...v1.7.0) (2026-03-23)


### Features

* **entityops:** add entity/rule mutation logic ([a0fe296](https://github.com/SteerSpec/strspc-manager/commit/a0fe29692fb5712b3f7f0704c4beb5025c73e61b))
* **entityops:** add entity/rule mutation logic ([806a6fb](https://github.com/SteerSpec/strspc-manager/commit/806a6fb59d8feb576d0967cd4de2fc16abe05409)), closes [#22](https://github.com/SteerSpec/strspc-manager/issues/22)


### Bug Fixes

* **entityops:** address PR review comments ([c44f63d](https://github.com/SteerSpec/strspc-manager/commit/c44f63d97d8399152ff7ed87479d6a173d8971f4))
* **entityops:** filter NextRuleNumber by entity ID, improve semver errors ([3e6021f](https://github.com/SteerSpec/strspc-manager/commit/3e6021f99650335acc1b41ca3d5d4ec2907fbfad))
* **entityops:** nil-check ordering and doc clarity ([ffe7487](https://github.com/SteerSpec/strspc-manager/commit/ffe748767f182dceab7ca28701fcee37f3293627))
* **entityops:** strict semver parsing, validate entity ID before mutations ([78aa543](https://github.com/SteerSpec/strspc-manager/commit/78aa54397b4cd695bcd430d578acf80cdf813c8a))

## [1.6.0](https://github.com/SteerSpec/strspc-manager/compare/v1.5.0...v1.6.0) (2026-03-23)


### Features

* **entity:** export hash computation for reuse ([cd664f7](https://github.com/SteerSpec/strspc-manager/commit/cd664f742957ba84f0e1ef87a3430cf7bc025af2))
* **entity:** export hash computation for reuse ([2b72833](https://github.com/SteerSpec/strspc-manager/commit/2b728337954e029aee104764be4e3e6cd4f67d05)), closes [#23](https://github.com/SteerSpec/strspc-manager/issues/23)


### Bug Fixes

* **entity:** check ComputeHash errors in all test subtests ([fdd9220](https://github.com/SteerSpec/strspc-manager/commit/fdd9220ea9b8c57b2e1f910dc58e5c9a87d4e76e))

## [1.5.0](https://github.com/SteerSpec/strspc-manager/compare/v1.4.0...v1.5.0) (2026-03-23)


### Features

* **realmlint:** recursive entity scanning via filepath.WalkDir ([89b147c](https://github.com/SteerSpec/strspc-manager/commit/89b147c9159b8d178724d8c867971e91c2ceb7f7))
* **realmlint:** recursive entity scanning via filepath.WalkDir ([0d11417](https://github.com/SteerSpec/strspc-manager/commit/0d114176695908f497dbb19907e764143d52ae08)), closes [#27](https://github.com/SteerSpec/strspc-manager/issues/27)


### Bug Fixes

* **realmlint:** address PR review comments ([4169712](https://github.com/SteerSpec/strspc-manager/commit/4169712f94ab7b5a6e580e1308432f7e376fe70d))
* **realmlint:** address second round of PR review comments ([f6e1c4b](https://github.com/SteerSpec/strspc-manager/commit/f6e1c4b2c6fd1d529839e1243d8c7950ee1c39e5))
* **realmlint:** address third round of PR review comments ([1d211ef](https://github.com/SteerSpec/strspc-manager/commit/1d211eff523f1250c033ad93ffafffe8df7e0e04))
* **realmlint:** assert nested entity was actually processed ([353c1cd](https://github.com/SteerSpec/strspc-manager/commit/353c1cdf01b856b357bd02e7e71e515e5231c7f3))

## [1.4.0](https://github.com/SteerSpec/strspc-manager/compare/v1.3.0...v1.4.0) (2026-03-22)


### Features

* add Source field to RealmDep for dependency resolution ([7c419fc](https://github.com/SteerSpec/strspc-manager/commit/7c419fc759d5d74b811c465039b541f9b5e38bdd))

## [1.3.0](https://github.com/SteerSpec/strspc-manager/compare/v1.2.0...v1.3.0) (2026-03-22)


### Features

* **realmlint:** implement Realm directory validation ([1480248](https://github.com/SteerSpec/strspc-manager/commit/1480248d4b97bcf8a4d23f1e18b85ef55535b024))
* **realmlint:** implement Realm directory validation (RM001-RM007) ([fc3a4de](https://github.com/SteerSpec/strspc-manager/commit/fc3a4dea213a226c6243646dfec43674b96ddb2f)), closes [#8](https://github.com/SteerSpec/strspc-manager/issues/8)
* **schema:** add entity schema detection API ([0d09a6f](https://github.com/SteerSpec/strspc-manager/commit/0d09a6f375c2570506706377d14a39536220dbaa))
* **schema:** add entity schema detection API ([485cb99](https://github.com/SteerSpec/strspc-manager/commit/485cb9961a642cf8d59689830c0bf1b9281b10ab)), closes [#24](https://github.com/SteerSpec/strspc-manager/issues/24)


### Bug Fixes

* **realmlint:** address CI failures — gofmt, unused func, missing _schema gitkeep ([2cbf2cd](https://github.com/SteerSpec/strspc-manager/commit/2cbf2cd67617684d54f76d7559345cec3c068a50))
* **realmlint:** address PR review comments ([e46c286](https://github.com/SteerSpec/strspc-manager/commit/e46c286d21a1333bbd8dbd1980957f8cf4ddc4b6))
* **realmlint:** address second round of PR review comments ([2f5f1d2](https://github.com/SteerSpec/strspc-manager/commit/2f5f1d2eb8d2e15d7de47cd6199a06ca089a0c7d))
* **realmlint:** address third round of PR review comments ([fc3c051](https://github.com/SteerSpec/strspc-manager/commit/fc3c051316ff5dd5a0899a82e98570b95c2b5269))
* **realmlint:** clarify package doc re optional entity validation ([997eeee](https://github.com/SteerSpec/strspc-manager/commit/997eeee1b5b105ce746a914b91cf2cd0271fc18e))
* **realmlint:** use explicit Severity.String() in diagnostic output ([7e0f49c](https://github.com/SteerSpec/strspc-manager/commit/7e0f49ce08875febc7eeb5d602795e56412efefa))
* **schema:** nil guard, tighten IsEntitySchemaAnyVersion matching ([f6b6b75](https://github.com/SteerSpec/strspc-manager/commit/f6b6b75fe54a646b4f45f3970c7451c67cdda5dc))
* **schema:** reject empty version in IsEntitySchemaAnyVersion URL branch ([723c3e3](https://github.com/SteerSpec/strspc-manager/commit/723c3e328e8824a4694f71caefcb7d0a5c908f1c))
* **schema:** tighten IsEntitySchema matching and clean up tests ([db4f3d4](https://github.com/SteerSpec/strspc-manager/commit/db4f3d41525d6fe8f99c465c56a153a522c621c3))

## [1.2.0](https://github.com/SteerSpec/strspc-manager/compare/v1.1.0...v1.2.0) (2026-03-22)


### Features

* **rulelint:** implement all 13 business-rule checks ([e8c8dad](https://github.com/SteerSpec/strspc-manager/commit/e8c8dadf864e093377e29106d7b85ce8df91cb0d))
* **rulelint:** implement all 13 business-rule checks from §7.1 ([62b6643](https://github.com/SteerSpec/strspc-manager/commit/62b66439ea3b68fd987dee749ed5af0b00189f2f)), closes [#1](https://github.com/SteerSpec/strspc-manager/issues/1)


### Bug Fixes

* **rulelint:** address fourth round of PR review comments ([5cfe3bf](https://github.com/SteerSpec/strspc-manager/commit/5cfe3bf5e450624da0e4fc4161b0e23d3ab2c078))
* **rulelint:** address PR review comments ([580e61d](https://github.com/SteerSpec/strspc-manager/commit/580e61d3acab1b23040bf131a72ca0c6830e6b9b))
* **rulelint:** address second round of PR review comments ([65458d8](https://github.com/SteerSpec/strspc-manager/commit/65458d8fa3f8788bcec200f2a572b73ad3cc63e2))
* **rulelint:** address third round of PR review comments ([a892e31](https://github.com/SteerSpec/strspc-manager/commit/a892e319e31ca2ec3c85de089dc1638ec6171f57))
* **rulelint:** check fmt.Fprint return value in test helper ([eee0599](https://github.com/SteerSpec/strspc-manager/commit/eee05991aea546af8f95759b1bb859d499619ad9))
* **rulelint:** correct gofmt alignment in var block and Config struct ([7beccf5](https://github.com/SteerSpec/strspc-manager/commit/7beccf551bab7004e5fe443edcffccdf486e3991))
* **rulelint:** lint all JSON files in LintDir, use RL000 for nil input ([3962f7c](https://github.com/SteerSpec/strspc-manager/commit/3962f7c59149bd67872521541256155b7d0ad759))
* **rulelint:** replace sync.Once with sync.Mutex for thread-safe schema caching ([3b93013](https://github.com/SteerSpec/strspc-manager/commit/3b93013fbe9d57bc16d14108a93cf74cf6962814))

## [1.1.0](https://github.com/SteerSpec/strspc-manager/compare/v1.0.0...v1.1.0) (2026-03-22)


### Features

* add src/render package for markdown rendering ([d66270b](https://github.com/SteerSpec/strspc-manager/commit/d66270bd60b235c1b423b9ecf48f86f07232f93b)), closes [#16](https://github.com/SteerSpec/strspc-manager/issues/16)


### Bug Fixes

* add export comment for FormatMarkdown const block ([b31bd75](https://github.com/SteerSpec/strspc-manager/commit/b31bd750dacab639d8d9cc1f830d3de049101e36))
* clamp heading depth minimum to 1 to prevent panic ([5d9a4f0](https://github.com/SteerSpec/strspc-manager/commit/5d9a4f0bc14a95a6e70a4bd69800b20488cdc8ad))

## 1.0.0 (2026-03-22)


### Features

* add make setup target for dev environment ([b05d0f6](https://github.com/SteerSpec/strspc-manager/commit/b05d0f6bae42433359f41e2768449263c0d673b0))
* bootstrap Go project with CLI skeleton and CI/CD ([c4b320e](https://github.com/SteerSpec/strspc-manager/commit/c4b320e3710e5560d906a31f1c3c77515dc80d7d))
* bootstrap Go project with CLI skeleton and CI/CD ([8b229ff](https://github.com/SteerSpec/strspc-manager/commit/8b229ffc2c252c1a6fc123b1eb80df01391d080f)), closes [#5](https://github.com/SteerSpec/strspc-manager/issues/5)
* scaffold public Go packages for CLI and Cloud integration ([3e5228b](https://github.com/SteerSpec/strspc-manager/commit/3e5228bf3fb5e6dcd4e836a9ba469c8d3d47b52c))
* scaffold public Go packages for CLI and Cloud integration ([a806e1e](https://github.com/SteerSpec/strspc-manager/commit/a806e1e843a1c532262cef7dcd61b22321965d09)), closes [#12](https://github.com/SteerSpec/strspc-manager/issues/12)


### Bug Fixes

* address PR [#13](https://github.com/SteerSpec/strspc-manager/issues/13) review comments ([71a3cfb](https://github.com/SteerSpec/strspc-manager/commit/71a3cfb0f4c4ecb475e419ac6a177da93f6202c6))
* address PR [#7](https://github.com/SteerSpec/strspc-manager/issues/7) review comments ([c56cbc0](https://github.com/SteerSpec/strspc-manager/commit/c56cbc08def4b887806e60dad38db2f2f1278232))
* address PR review feedback ([8b3d00e](https://github.com/SteerSpec/strspc-manager/commit/8b3d00e17ffabecca3fe670fc88b1942cd7da362))
* address second round of PR [#13](https://github.com/SteerSpec/strspc-manager/issues/13) review comments ([3fd4660](https://github.com/SteerSpec/strspc-manager/commit/3fd46609093631db4f63f3e7641471ae39b37e62))
* address second round of PR review feedback ([0a52704](https://github.com/SteerSpec/strspc-manager/commit/0a52704bcfa92d60193906b3716bb899e1e7eb19))
* clarify Date doc comment wording ([4cf0fd1](https://github.com/SteerSpec/strspc-manager/commit/4cf0fd1b0314b4179aa4d3d2cc3ee9c57f89675b))
* include CLI entry point missed by overly broad gitignore ([2e1fdee](https://github.com/SteerSpec/strspc-manager/commit/2e1fdee44e1cc64d966f1a0aef9d547d2fa859b9))
* pin goimports version for reproducible formatting ([da090b4](https://github.com/SteerSpec/strspc-manager/commit/da090b44313edfc8f0b03c48924ec061985804df))
* reject backslashes and add cache path containment check ([78feff5](https://github.com/SteerSpec/strspc-manager/commit/78feff5e30330157a1774648d595c251406144a9))
* reject empty/dot schema paths, Windows rename compat, path validation tests ([744ce26](https://github.com/SteerSpec/strspc-manager/commit/744ce268d2c69d7ecc8aa9049951d49ea381072e))
* reject symlinks in cache reads, add ruleeval.New validation tests ([8d02fb3](https://github.com/SteerSpec/strspc-manager/commit/8d02fb3576939d1bdaadd1ef72874f4c0630a44b))
* symlink-aware containment, return error from New, nil client guard ([b2b8258](https://github.com/SteerSpec/strspc-manager/commit/b2b8258f04f897123393cb507b3efe403ba5c6a0))
* untrack beads credential key and add to gitignore ([404bb3e](https://github.com/SteerSpec/strspc-manager/commit/404bb3e73efb08b1d447a01119fd8e5cf2a6723e))
* use filepath.Rel containment check, enforce provider requirement ([546716c](https://github.com/SteerSpec/strspc-manager/commit/546716cdcb742db70c4acb569d3d515863e36984))
* use PAT for release-please to trigger GoReleaser workflow ([ab6e7f8](https://github.com/SteerSpec/strspc-manager/commit/ab6e7f83fcca0ace6ac5a61cdbcc34c29f4b93f3))
* use v2 config key linters.settings instead of linters-settings ([3fabdbf](https://github.com/SteerSpec/strspc-manager/commit/3fabdbf78bb0123c4486ec1f2917910d79bb091e))


### Documentation

* add architecture and Realm sections to README ([513f224](https://github.com/SteerSpec/strspc-manager/commit/513f2240b167ca90f4d961e56dbb8e28f770ecb2))
* add architecture, modules, and Realm sections to README ([e90d4f4](https://github.com/SteerSpec/strspc-manager/commit/e90d4f4efad45a758213938cee4a5ca1cd5f1b6e))
* add rule sources section with steerspec.dev URLs ([63333ad](https://github.com/SteerSpec/strspc-manager/commit/63333ad1fbc18372fdba68fafdb3431e6f3e8bc6))
* update README with mermaid diagram, packages, and realm schema ([1860826](https://github.com/SteerSpec/strspc-manager/commit/186082614975fac568a9c05b3230bafcf9ee1152))
