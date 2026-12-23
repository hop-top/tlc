# Changelog

## 0.1.0-alpha.0 (2026-12-23)


### ⚠ BREAKING CHANGES

* **init:** init without flags no longer uses the global database.
* **cli:** project export|list --output-format and task list --aps-profile removed
* **cli:** flags above renamed or dropped
* **cli:** --format <dot|ascii|mermaid|mcp|openai|anthropic> removed from task graph, track graph, schema; use --style / --dialect.
* **config:** no generated default_status, undeclared default_status fails with a clear error
* **cli:** status verbs submit, cancel, release; block as status
* **core:** seven default statuses, transition guards, role constants

### Features

* **audit:** external-tool run ledger ([9246730](https://github.com/hop-top/tlc/commit/9246730662ae858189c6e69148158db0c7e97625))
* **auth:** add kit/storage/secret backend; default keyring preserves behaviour ([cb5d1ab](https://github.com/hop-top/tlc/commit/cb5d1ab7a975f98806a8204d2c2740c9acaf32c7))
* **cli:** --format vtodo for task and track export (vtodo) ([9b6c3f2](https://github.com/hop-top/tlc/commit/9b6c3f2f290dfd3abb2406bf479db7448671f4d5))
* **cli:** --rrule flag replaces --remind-every (vtodo) ([1724d42](https://github.com/hop-top/tlc/commit/1724d42bf60d4598493c7a42eb60415ba06abede))
* **cli:** -C/--chdir fuzzy-matches registered projects ([#103](https://github.com/hop-top/tlc/issues/103)) ([814c397](https://github.com/hop-top/tlc/commit/814c39755fe61194a56f9e1e95d9d242d5e66163))
* **cli,displaytime:** humanize temporal columns in table format (T-1384) ([#132](https://github.com/hop-top/tlc/issues/132)) ([e6b630e](https://github.com/hop-top/tlc/commit/e6b630e21faba1d1952201f03c21f3b8adeb5a27))
* **cli:** accept TypeID + alias forms in task subcommands (T-0819) ([b30cd53](https://github.com/hop-top/tlc/commit/b30cd53019a87f8f361d45cb75866ae9e7756836))
* **cli:** accept TypeID + slug forms in track subcommands (T-0820) ([84bf046](https://github.com/hop-top/tlc/commit/84bf0462a4f0abbe2d29b1c968e8c2a39e2eb6f6))
* **cli:** add --amend to task update (T-0865) ([#118](https://github.com/hop-top/tlc/issues/118)) ([e2c0c1a](https://github.com/hop-top/tlc/commit/e2c0c1a73231239e85816c0d6a9d32a0f5bb93e5))
* **cli:** add --note|-n to state-changing task subcommands (T-1178) ([4c51466](https://github.com/hop-top/tlc/commit/4c51466c56639081f6a8e8d92f7d364058605404))
* **cli:** add --offline, --profile, --instance global flags ([6d18c6f](https://github.com/hop-top/tlc/commit/6d18c6f8fef973e99db3cd59bd464e0ff3d2f2f0))
* **cli:** add serve subcommand for HTTP API + event bus access ([#150](https://github.com/hop-top/tlc/issues/150)) ([cdbcc52](https://github.com/hop-top/tlc/commit/cdbcc52bd815322872230aac8e37c021ce403bd2))
* **cli:** add temporal filters to task list (T-0908) ([#127](https://github.com/hop-top/tlc/issues/127)) ([a2dddd6](https://github.com/hop-top/tlc/commit/a2dddd62874e85d10e54206407138723e8545852))
* **cli:** bind temporal display to kit LoadTimezone/FormatInZone (T-0907) ([#126](https://github.com/hop-top/tlc/issues/126)) ([e66a736](https://github.com/hop-top/tlc/commit/e66a73682b7af88825b8daeb84eb1835ea2d72e0))
* **cli:** config-driven task effort vocabulary ([bf1062c](https://github.com/hop-top/tlc/commit/bf1062c0081ce3a0a04f57c882dce735765263e8))
* **cli:** config-driven task priority vocabulary ([366db79](https://github.com/hop-top/tlc/commit/366db79ea4a614343467226a3445416131a2e2fa))
* **cli:** config-driven task status vocabulary ([ce97791](https://github.com/hop-top/tlc/commit/ce977918ca33da61e2f89730df49fcef1245ba4d))
* **cli:** configurable list columns + per-command config defaults ([#151](https://github.com/hop-top/tlc/issues/151)) ([59b04e9](https://github.com/hop-top/tlc/commit/59b04e99fa3783718e354d06eeadf14b1e0bb392))
* **cli:** fuzzy project refs + cross-DB task lookup for blocked-by ([d5554b0](https://github.com/hop-top/tlc/commit/d5554b0cf61a484f52207badc56f50d0acd91f10))
* **cli:** group top-level commands via cli.HelpConfig.Groups ([06e7d02](https://github.com/hop-top/tlc/commit/06e7d024e3ed46b1db3ad8b32fd51f3cdfe3b0b3))
* **cli:** migrate alias to kit/console/alias (YAML store) ([3db16b3](https://github.com/hop-top/tlc/commit/3db16b341ba018e41960b98a0da332aaf6226133))
* **cli:** refactor `tlc task exec` flag surface ([#112](https://github.com/hop-top/tlc/issues/112)) ([ab3f4d7](https://github.com/hop-top/tlc/commit/ab3f4d716946e979b5fca7a90930b920c47a4e9f))
* **cli:** render display alias by default; typeid via -V or machine formats (T-0821) ([8bd072e](https://github.com/hop-top/tlc/commit/8bd072e3986a453eb09bd36b89a7138cfad8bf2a))
* **cli:** richer exit codes — 3=not-found, 4=conflict, 5=unauthorized ([#106](https://github.com/hop-top/tlc/issues/106)) ([d0e3ce6](https://github.com/hop-top/tlc/commit/d0e3ce608b5050bf77b7c2b514e7f4274d1b78d1))
* **cli:** status verbs submit, cancel, release; block as status ([73769b0](https://github.com/hop-top/tlc/commit/73769b0d8645ba453cfc8086db44b6f2b778ba2b))
* **cli:** surface unmet blockers in task list and show --format json ([597e983](https://github.com/hop-top/tlc/commit/597e983900bd629fd8dd523a27dcd71a0cd43812))
* **cli:** task skip, block and unblock commands ([4cbc911](https://github.com/hop-top/tlc/commit/4cbc9114cf4a0cb47fab958b2709b6348e21b3b7))
* **cli:** uniform task/track records with --json field selection ([d7d1596](https://github.com/hop-top/tlc/commit/d7d1596dda33f1d6fda831d9ea136ff1d3ff8686))
* **cli:** wire verbs through guard-aware transitions ([d7da501](https://github.com/hop-top/tlc/commit/d7da501d2c42fa58b3f7833021c836dccc29f0a6))
* **config:** adopt shared kit 'config path[s]' subcommands ([d6154fd](https://github.com/hop-top/tlc/commit/d6154fdd791dcd63686239ebd20b46a5d172d422))
* **config:** config-driven task vocabularies and label templates ([1809b5d](https://github.com/hop-top/tlc/commit/1809b5deb13e8bd839de29a062b1eb2a11569e5d))
* **config:** no generated default_status, undeclared default_status fails with a clear error ([4aaee4a](https://github.com/hop-top/tlc/commit/4aaee4a523f46aa1fe0683a6a2b9a02b8aec4771))
* **config:** tag policy with composed vocabulary ([db7a3cb](https://github.com/hop-top/tlc/commit/db7a3cb4ef5d978e012f7367e6a41b0e20a05ab7))
* **core,cli:** add DueAt to Track model (T-0904) ([#125](https://github.com/hop-top/tlc/issues/125)) ([b20c495](https://github.com/hop-top/tlc/commit/b20c49562c11fd386036b2a20051466adc33115e))
* **core:** add Task.Seq + Track.Slug; rename ValidateTrackID -&gt; ValidateTrackSlug (T-0814) ([085563f](https://github.com/hop-top/tlc/commit/085563f19ed50b04b5bceab630622bc75a43b744))
* **core:** ParseTaskRef + ParseTrackRef helpers (T-0818) ([7d7b762](https://github.com/hop-top/tlc/commit/7d7b762736ac03f226c7778b4e709c43c5a828bf))
* **core:** per-tag workflow overrides govern transitions ([295b35b](https://github.com/hop-top/tlc/commit/295b35b374ba8f31c9be847c827f423ddae2f664))
* **core:** plan/flow paths emit TypeIDs; logs persist TypeID TaskID (T-0816, T-0817, T-0824) ([ec84b6f](https://github.com/hop-top/tlc/commit/ec84b6f9da3297e5fbc00ad22aef126cee9c9cdd))
* **core:** replace Task.RemindEvery with Task.RRule (vtodo) ([e13dd64](https://github.com/hop-top/tlc/commit/e13dd64af10f687a9922b3f02c1e2a19494f1aca))
* **core:** seven default statuses, transition guards, role constants ([d5f8556](https://github.com/hop-top/tlc/commit/d5f85563571b350c50d95dc03a9612f77a76f145))
* **core:** TypeID generation helpers (T-0810, T-0811) ([269974d](https://github.com/hop-top/tlc/commit/269974d4322cf2aff2d2852b9d260fb985b9d19d))
* **events:** per-entity state-machine transition topics (T-1127) ([b8886f2](https://github.com/hop-top/tlc/commit/b8886f243a231dfff664b7774228f078cf065b8b))
* **events:** publish tlc.task.* / tlc.track.* / tlc.flow.* via WithTopics ([e7eb09f](https://github.com/hop-top/tlc/commit/e7eb09f274dadb1dab13dfaf5d1fcf02072515be))
* group task list output by track, assignee, tag and more ([#173](https://github.com/hop-top/tlc/issues/173)) ([2ec818a](https://github.com/hop-top/tlc/commit/2ec818ac9c1d50a954781646f2a4b985e761dae1))
* **init:** local database by default, --global/-g selects the global one ([054ea0d](https://github.com/hop-top/tlc/commit/054ea0dae7c9ce7830336572ec969a5ded7318bb))
* **labels:** generate priority, effort and status axes from config ([25bf97e](https://github.com/hop-top/tlc/commit/25bf97e62b28eea6697454a961cacbaccd2afb72))
* **labels:** label init seeds domain vocabulary into config ([5a7fda9](https://github.com/hop-top/tlc/commit/5a7fda960bcc3fa697ca73a37dcdef7ffe41e8a6))
* **labels:** node-backend, library, monorepo and infra templates ([319eeb8](https://github.com/hop-top/tlc/commit/319eeb8bc2210a7ab4ba84f5c03a9934d3e31d27))
* **plugins:** mappers preserve tlc TypeID across sync round-trip (T-0823) ([0d29958](https://github.com/hop-top/tlc/commit/0d299584fbcc327573000f5330ae43831325b9b5))
* **plugins:** vtodo-sync plugin (file mode) (vtodo) ([df2bfa3](https://github.com/hop-top/tlc/commit/df2bfa3e8d1e20fa5de031514b4fc5cdef54c299))
* **policy:** adopt kit/runtime/policy with delete-requires-note default (T-1192) ([0ca0df9](https://github.com/hop-top/tlc/commit/0ca0df9304a46ea2e1e2e20bbe62c63b2df4968f))
* **project:** export and import track documents ([e927ad0](https://github.com/hop-top/tlc/commit/e927ad08a226b70ff7ccfd5a24bbb587b50e89da))
* **project:** export carries project config; init --from-export ([ef2fa6e](https://github.com/hop-top/tlc/commit/ef2fa6edd906fe382d6041bd9485c63bb3d7694b))
* **project:** register, update, rm registry rows ([59c1bb1](https://github.com/hop-top/tlc/commit/59c1bb1afdce9b2da50471249fc61fb50b27e056))
* **project:** repair --adopt-local folds stray projects rows into the registry ([42b7124](https://github.com/hop-top/tlc/commit/42b71247cc3169f8343f49552816e03179ca23d2))
* **project:** repair registry rows pointing at the wrong database ([f0a8c1c](https://github.com/hop-top/tlc/commit/f0a8c1c0ddd1c3da7b8d1cedc67ab826c38f67d7))
* **recipe:** add decision-record built-in ([74d81e2](https://github.com/hop-top/tlc/commit/74d81e29611a56b1499f4f61c3389c2db3a95144))
* **recipe:** embed built-in recipe set; add track-consolidate ([307822d](https://github.com/hop-top/tlc/commit/307822db947a97d5127d63eaf8a8b77710f4e0cc))
* **recipe:** evaluate when against vars at materialize time ([960371e](https://github.com/hop-top/tlc/commit/960371e27dc6135d6c417fb79bbd62349cdce0fe))
* **recipe:** per-step tags, meta and priority; track meta ([a60e8e3](https://github.com/hop-top/tlc/commit/a60e8e3c9d6e3369853b0781e25bbfd99d5fc7f1))
* recipes replace flows ([#176](https://github.com/hop-top/tlc/issues/176)) ([58c89ac](https://github.com/hop-top/tlc/commit/58c89acd993bc50b5aaf5984e439db685d59d310))
* **recipe:** script human gate decisions in recipe test fixtures ([7debf71](https://github.com/hop-top/tlc/commit/7debf711679fb280d3cd379699d58b6242c2a794))
* **serve:** create tracks from a recipe ([188b029](https://github.com/hop-top/tlc/commit/188b029ed0f8da407c5844b4fd72f1638f5d7d96))
* short track IDs and bounded slugs ([#172](https://github.com/hop-top/tlc/issues/172)) ([9d4b833](https://github.com/hop-top/tlc/commit/9d4b83380756f81b19a2a67c940e19bd76a92f44))
* **status:** role-based surfaces for the seven default statuses ([45acc5c](https://github.com/hop-top/tlc/commit/45acc5c3a005c7ae60e94a20e826b16341d740c1))
* **storage:** atomic seq allocation in task INSERT path (T-0815) ([02ff4a5](https://github.com/hop-top/tlc/commit/02ff4a5f3dd73abaee94847bccc4d01696f85380))
* **storage:** migration v13 — typeid PKs + seq/slug aliases (T-0812, T-0813) ([326bef2](https://github.com/hop-top/tlc/commit/326bef2307dbe5f69b9be35093f625f84235bc5c))
* **storage:** normalise legacy status labels on read, reject undeclared on write ([15ef058](https://github.com/hop-top/tlc/commit/15ef058d64e0ea65d13277466cfeaed87951292d))
* **storage:** warn on foreign key violations after migrating ([22b9cfb](https://github.com/hop-top/tlc/commit/22b9cfb15d5b7c91162050d9c2286031d345e716))
* **storage:** write DB backups to &lt;dbDir&gt;/.dbs/ + migrate existing ([6270f47](https://github.com/hop-top/tlc/commit/6270f47e636fd8ad848b641bfab59a741b6b45eb))
* **sync:** carry effective task vocabulary over the plugin protocol ([2beea9f](https://github.com/hop-top/tlc/commit/2beea9fee87302eacdc7fcc772775369f1063367))
* **task:** add task move across projects ([74d468d](https://github.com/hop-top/tlc/commit/74d468ddf4d9f5744068512ad31edfee7c98df6c))
* **task:** config-driven priority derivation ([416b25d](https://github.com/hop-top/tlc/commit/416b25deddc3dc913c6114698508ad12ca3e00a4))
* **task:** journal task move, resume then revert ([c5b3fac](https://github.com/hop-top/tlc/commit/c5b3fac99099b296d8be29ede2036ee844d257a2))
* **task:** record human decisions in the task result ([8308dfd](https://github.com/hop-top/tlc/commit/8308dfd5ff6eb183985dadc6cd2ba95fca918f3b))
* **task:** resume and abort flags for move journals ([58fab56](https://github.com/hop-top/tlc/commit/58fab561f89b96c802eb2046c0f135a01c22034c))
* **task:** write meta via --meta/--unset-meta and REST merge ([acdb04a](https://github.com/hop-top/tlc/commit/acdb04ac1cda89a5163d928c7434f3c55e76b652))
* **tlc:** adopt kit/core/stage — gate track/task creation by scope Stage (T-1313) ([#109](https://github.com/hop-top/tlc/issues/109)) ([0254504](https://github.com/hop-top/tlc/commit/025450418a895246b2e683bf1b7aa76d501402d1))
* **track:** write and filter meta via CLI and REST ([a168b1b](https://github.com/hop-top/tlc/commit/a168b1b1fdd6eb53f02a3a586ddbd60cb166b65c))
* **tui:** config-driven status vocabulary seam ([e2229f5](https://github.com/hop-top/tlc/commit/e2229f50ce0f974eac166c17a6cb6311f5c8e23f))
* **tui:** hide kanban columns that do not fit; hint names them ([294f1e4](https://github.com/hop-top/tlc/commit/294f1e4433a197e634fb434bf9bf4e3f2adf6d37))
* **tui:** kanban hint names only non-empty hidden columns ([7724e07](https://github.com/hop-top/tlc/commit/7724e076da0609f0999de3c47678b2db2d8676ce))
* **tui:** TypeID for storage, alias for display (T-0822) ([6240584](https://github.com/hop-top/tlc/commit/624058493517e89da449971f22f140306e79cac3))
* **ui:** honour ui.theme and ui.table_style ([0348de0](https://github.com/hop-top/tlc/commit/0348de0649f5d0c5a906a91bfd28ec90e61bf3e1))
* **vtodo:** adopt vstar concept mapping for VTODO export and sync ([4a180bf](https://github.com/hop-top/tlc/commit/4a180bfbb1bd4c2cae002b88550615810335abb7))
* **vtodo:** decode VTODO/VJOURNAL into Task/LogEntry (vtodo) ([5745d52](https://github.com/hop-top/tlc/commit/5745d528dc6c10869f251226debe6234815acde4))
* **vtodo:** encode Task/Track/LogEntry to RFC 5545 (vtodo) ([893b7d5](https://github.com/hop-top/tlc/commit/893b7d56d0517edc60ceea0b2182ad39f814c1cf))


### Bug Fixes

* **build:** build nested plugin modules and fail on plugin build errors ([#159](https://github.com/hop-top/tlc/issues/159)) ([fdfb844](https://github.com/hop-top/tlc/commit/fdfb844d1ef698fdd619f658d706f18ac7f1d41a))
* **build:** clean shim bin dir before rebuild ([6da1507](https://github.com/hop-top/tlc/commit/6da15074a181abb4692d12df46ded38c6b628f56))
* **build:** stop embedding bookkeeping dotfiles as shims ([#167](https://github.com/hop-top/tlc/issues/167)) ([aee64f6](https://github.com/hop-top/tlc/commit/aee64f69054856d63d4a3fb0d6700f3d939f93e5))
* **ci,test:** address PR [#136](https://github.com/hop-top/tlc/issues/136) code-review feedback (3 minor cleanups) ([77baa54](https://github.com/hop-top/tlc/commit/77baa545e5b764e5dbb5e7817ac91b855b9514de))
* **cli:** --infer help says it errors when set ([1b06f9c](https://github.com/hop-top/tlc/commit/1b06f9cd7e196a68ceb4ed52171b06c0337937df))
* **cli:** -C / --chdir now switches project context (pre-parse os.Args) ([2b9335e](https://github.com/hop-top/tlc/commit/2b9335e98f6ca640f6858b0722e491e2eee1367c))
* **cli:** -c/--config reaches the help flag-enum restamp ([20b5840](https://github.com/hop-top/tlc/commit/20b5840aa366057ec77329015e085ef7eb941c99))
* **cli,storage:** task create no longer mints empty T-NNNN mirror row ([dd74ce4](https://github.com/hop-top/tlc/commit/dd74ce477a8b9caa5adebabbeff215a6e1ffd221))
* **cli:** aggregate counts reflect the full match set ([#157](https://github.com/hop-top/tlc/issues/157)) ([8938ad0](https://github.com/hop-top/tlc/commit/8938ad0655b1f4c631ccc3c4c342ce43e9e70810))
* **cli:** auto-strip deprecated aliases: key from config.yaml after migration ([#104](https://github.com/hop-top/tlc/issues/104)) ([f349da3](https://github.com/hop-top/tlc/commit/f349da36df3bc4dfbe436b46687cbecf930cfb1b))
* **cli:** blocker flags accept display task IDs (T-0620) ([#116](https://github.com/hop-top/tlc/issues/116)) ([8e6183e](https://github.com/hop-top/tlc/commit/8e6183e762622f71cbfe5222421833a1d0d1be7f))
* **cli:** case-insensitive create + update for status/priority/effort ([#114](https://github.com/hop-top/tlc/issues/114)) ([d099475](https://github.com/hop-top/tlc/commit/d09947583a4bc9d61a1904d28e625e60b2031553))
* **cli:** case-insensitive T-NNNN task ID matching ([56fc9f1](https://github.com/hop-top/tlc/commit/56fc9f1d2b9261e2f17505690d848deea2311a58))
* **cli:** config pre-parse no longer reads flag values as -c ([bb98cc6](https://github.com/hop-top/tlc/commit/bb98cc6fd6f379f081bb37dbcb8342606f5ac839))
* **cli:** config-driven vocabularies in interactive create form ([18016f5](https://github.com/hop-top/tlc/commit/18016f558b1a0a4bc6a2e074ddf9159efd230bc0))
* **cli:** create dry-run returns kit plan under structured formats ([fcf62c3](https://github.com/hop-top/tlc/commit/fcf62c3112c3729180a86e758a87f24b678e523c))
* **cli:** decode task config from merged snapshot so -c overrides keep declared statuses ([e7487b0](https://github.com/hop-top/tlc/commit/e7487b0908208af4a46dc921dc995df9e9027d0e))
* **cli:** decouple typeid display from --verbose; adopt kit -c/--config ([#110](https://github.com/hop-top/tlc/issues/110)) ([b1dc473](https://github.com/hop-top/tlc/commit/b1dc473709044fa9feb15ac30a8b3cc91f46310f))
* **cli:** derive default status filter from vocabulary roles ([47bc978](https://github.com/hop-top/tlc/commit/47bc978a24941b96edc2116545cae6d8f420d20d))
* **cli:** derive stale, status and tag filters from vocabulary roles ([6c7cd4a](https://github.com/hop-top/tlc/commit/6c7cd4a334dd97c920bf40f56a228e55bfd9a9ff))
* **cli:** describe --infer as reserved, no effect ([413fc50](https://github.com/hop-top/tlc/commit/413fc5078e3263160665cc8202e1470aea3ebfd3))
* **cli:** drop tlc-owned --verbose flag (kit/console/cli registers it) ([1f0962b](https://github.com/hop-top/tlc/commit/1f0962b3cfd29b81c83dcd2bd1bf4cde8f3e72b1))
* **cli:** flow step --agent-local now actually dispatches the agent (T-0948) ([#121](https://github.com/hop-top/tlc/issues/121)) ([2734594](https://github.com/hop-top/tlc/commit/2734594ace7234ec1d6b5a40e80cfacf4215dec3))
* **cli:** fold aps profile filter into --assigned-to; project format via root --format ([58c0a71](https://github.com/hop-top/tlc/commit/58c0a71e33a42a7b2947a04f1ae077527bd1b973))
* **cli:** gate all huh dialogs behind shared /dev/tty probe ([a03ad74](https://github.com/hop-top/tlc/commit/a03ad7423b8b9d5e553e3f346f418ac8ce595f02))
* **cli:** gate all huh dialogs behind shared /dev/tty probe ([27417ea](https://github.com/hop-top/tlc/commit/27417eafd4b01b15a9cc191a70ae125de28a4576))
* **cli:** hide typeid in dep renderers and per-row error/log lines ([#111](https://github.com/hop-top/tlc/issues/111)) ([768164f](https://github.com/hop-top/tlc/commit/768164fc00d45347542db1388b70e5730f96e990))
* **cli:** honor --cols/--columns on list commands ([#174](https://github.com/hop-top/tlc/issues/174)) ([a999f8d](https://github.com/hop-top/tlc/commit/a999f8dc6f4d5aefca63e31f6a8380283683cd5c))
* **cli:** honor --dry-run across task lifecycle commands ([ecc3701](https://github.com/hop-top/tlc/commit/ecc37010288b65b165fb753569a1cee0e00b5cc1))
* **cli:** honor --dry-run across track lifecycle verbs ([4c9526a](https://github.com/hop-top/tlc/commit/4c9526a166fbee9472f43f727ad510ee737e2f45))
* **cli:** honor --dry-run in task create without --recipe ([6f3f2d3](https://github.com/hop-top/tlc/commit/6f3f2d32be74dd8596d6c0503091085255b982cb))
* **cli:** honor --dry-run in task delete ([83aec90](https://github.com/hop-top/tlc/commit/83aec905c0520993498a33c87d6cb47934c0e5a9))
* **cli:** keep command help free of work references ([bc05fa0](https://github.com/hop-top/tlc/commit/bc05fa0601c46440483ba5be8014a1f6dd24244d))
* **cli:** load standalone config under hop mode; refuse ambiguous or repeated init ([d2f1e1f](https://github.com/hop-top/tlc/commit/d2f1e1fb6d383934d6c0126024a75a61f621648e))
* **cli:** log --since/--until flags silently ignored (T-1381) ([#131](https://github.com/hop-top/tlc/issues/131)) ([4e75d8b](https://github.com/hop-top/tlc/commit/4e75d8bfc12defed16ce1d4dc45844a9712e96ab))
* **cli:** make tty gate Windows-aware + close stdout-redirect gaps ([8401189](https://github.com/hop-top/tlc/commit/84011898b2d5788ec22d5dddd7ef24b0e0dbfc1e))
* **cli:** move graph/schema choices off local --format ([80be2ec](https://github.com/hop-top/tlc/commit/80be2ececf95e27e00d1d2ee2d2fea5fc2aa9c43))
* **cli:** per-source aliases migration to prevent scope drift (T-1343) ([#107](https://github.com/hop-top/tlc/issues/107)) ([703f08a](https://github.com/hop-top/tlc/commit/703f08a1e2c4011282073d77083b78323a5a94c4))
* **cli:** persist --note on non-transition task updates ([#153](https://github.com/hop-top/tlc/issues/153)) ([1a35436](https://github.com/hop-top/tlc/commit/1a35436b635ef85243dad99c709563e0fa473c93))
* **cli:** probe /dev/tty before huh confirm dialog (T-0072) ([304be82](https://github.com/hop-top/tlc/commit/304be825f1de9d6cabcc13aaac93eba894c2972b))
* **cli:** projection ingest no longer overwrites DB from stale file (T-1285) ([a2f1dcb](https://github.com/hop-top/tlc/commit/a2f1dcbe173458c3d483bff12750f40564ac7423))
* **cli:** render empty JSON lists as [] not null ([#170](https://github.com/hop-top/tlc/issues/170)) ([c1b573d](https://github.com/hop-top/tlc/commit/c1b573db5438e12d33dd44528d04f78da321818d))
* **cli:** resolve absolute task.todo_file without nesting it ([cc0c332](https://github.com/hop-top/tlc/commit/cc0c3326569cde261e91e35daf73307e8bb88289))
* **cli:** resolve task display aliases and TypeIDs in tag command ([8d44f7e](https://github.com/hop-top/tlc/commit/8d44f7eb0f9f1cf6b6625298806e73497a727b53))
* **cli:** restore -c &lt;dir&gt; -&gt; &lt;dir&gt;/&lt;localConfig&gt;/config.yaml under kit v0.4 (T-0006) ([be8289c](https://github.com/hop-top/tlc/commit/be8289c8a22a93138078c857c4a06666ddcb8213))
* **cli:** structured output shapes for show, audit, project, tag ([7d66033](https://github.com/hop-top/tlc/commit/7d66033b2b2ab25c039eb5c3f79f3db6f3764590))
* **cli:** tag id columns so terminals never ellipsize them ([be35159](https://github.com/hop-top/tlc/commit/be35159c88c7f149e1609ba8bae8748b7b500918))
* **cli:** task create honours --format ([312695b](https://github.com/hop-top/tlc/commit/312695ba7f107bc7cfcdc59fca917a5b7d406073))
* **cli:** task create honours configured default status ([f8b547f](https://github.com/hop-top/tlc/commit/f8b547fc7ce7c34163e4d920044e587a4c6b7d77))
* **cli:** task show renders BlockedBy/Blocking with display IDs (T-1382) ([#128](https://github.com/hop-top/tlc/issues/128)) ([56969c4](https://github.com/hop-top/tlc/commit/56969c48e83baee5db439cfe6815789a22fa89da))
* **cli:** task write verbs honour --format ([9981679](https://github.com/hop-top/tlc/commit/998167973a0c9fddac7149c54bec9b1a3182d572))
* **cli:** TLS parser recognises full label vocabulary ([5d2b6df](https://github.com/hop-top/tlc/commit/5d2b6df664b8f833d6fe7dfc41880e1d48160c82))
* **cli:** track create honours --format ([e3da42b](https://github.com/hop-top/tlc/commit/e3da42be412423b565c415b1cf9dc91762668044))
* **cli:** track update --add-plan honors target track id (T-0857) ([#119](https://github.com/hop-top/tlc/issues/119)) ([57c13af](https://github.com/hop-top/tlc/commit/57c13afd223544cbd49716c5cd50caeba59723df))
* **cli:** unblock annotated write-local, not destructive ([5a16803](https://github.com/hop-top/tlc/commit/5a16803b1104ab14d87eee8f09fc7c66684304bd))
* **cli:** use TypeID as durable Task.ID, not seq alias ([5193684](https://github.com/hop-top/tlc/commit/5193684f84c9a679a21d1dbc026b45d9c9ac862e))
* **cli:** wrap external errors at file, alias and prompt boundaries ([76d3f24](https://github.com/hop-top/tlc/commit/76d3f244ac7451fc67687eafe99796706a1c43f4))
* **cli:** wrap plan render error, preallocate scaffold effects ([64c5b16](https://github.com/hop-top/tlc/commit/64c5b163a0d5b084e62719645e818d3d6aeb6fb9))
* **config:** decode snake_case config keys via yaml tag ([35d9504](https://github.com/hop-top/tlc/commit/35d9504c59b54445f8077c869eecb8d449a96052))
* **config:** env and -c db_path keep cwd meaning; init registers anchored path ([6674d51](https://github.com/hop-top/tlc/commit/6674d51c7b8060cc4349fa8efe42e6ae06564de2))
* **config:** honor project.id and storage.db_path of a standalone project below a hop hub ([53433a6](https://github.com/hop-top/tlc/commit/53433a648b6b1c87eab2b79aed4938a2ee905ed8))
* **config:** normalize state-machine keys on every decode path ([24febd5](https://github.com/hop-top/tlc/commit/24febd53014f5d07cdc3d02fcac69f2a80f9826e))
* **config:** pre-run check covers default_status only ([4440772](https://github.com/hop-top/tlc/commit/4440772d25214aa56b87ee194412b45d1f06ce85))
* **config:** reject state machine rules out of terminal statuses ([2effc63](https://github.com/hop-top/tlc/commit/2effc630205cc97c3a876f91e0267cc9f57fd5de))
* **config:** require a hop config before entering hop mode ([6282ff1](https://github.com/hop-top/tlc/commit/6282ff15f965d6635db34474616d7e3ef5501245))
* **config:** resolve project config dir at command entry ([806b10a](https://github.com/hop-top/tlc/commit/806b10a7d665f9d2c8c7c249cd278bba614e29dc))
* **config:** work around kit/xdg StateDir darwin regression (T-0798) ([b0595fb](https://github.com/hop-top/tlc/commit/b0595fb1f9624c4c874c86f92d8890f485f89c4a))
* **core:** admit seeded needs and domain tags under a closed policy ([96084be](https://github.com/hop-top/tlc/commit/96084bef33bc6f6f917b93b1664e88ce762f231c))
* **core:** attribute actor to active aps profile ([#166](https://github.com/hop-top/tlc/issues/166)) ([56cee83](https://github.com/hop-top/tlc/commit/56cee83eb49e5b88505280b5f9e0ff19b8b9c078))
* **core:** honor cross-mode existing config in CreateConfigWithInferredID (T-1303) ([36c112e](https://github.com/hop-top/tlc/commit/36c112efc69e1caffae119fd863af1035597a2f0))
* **core:** include archived tasks in track linkage accounting ([c1bf269](https://github.com/hop-top/tlc/commit/c1bf269971ebcbb9b1c63d5685bc6a0b13b1ade0))
* **core:** include archived tasks in track linkage accounting ([cf6341f](https://github.com/hop-top/tlc/commit/cf6341f00382d452a471cad1947fd154a32d960b))
* **core:** match missing agent config via errors.Is ([9fcbf37](https://github.com/hop-top/tlc/commit/9fcbf371a1d800556a4fa214023a5a2325ccad68))
* **core:** move aps LookPath out of testable cores; skip race flake in CI ([8ac6593](https://github.com/hop-top/tlc/commit/8ac6593edf1c9c2b9e88d3e406d78f59d0352357))
* **core:** plan reconciliation preserves new tasks + keeps unrelated tasks separate (T-0947) ([#120](https://github.com/hop-top/tlc/issues/120)) ([25a70bf](https://github.com/hop-top/tlc/commit/25a70bf177af2f73ba094c8d0cd13ccac3c02028))
* **core:** project detection preserves merged config cascade ([ef2565c](https://github.com/hop-top/tlc/commit/ef2565c16519561b9cce035e3e038aab365763f0))
* **core:** read aps profiles from structured output ([a438a09](https://github.com/hop-top/tlc/commit/a438a096c687baa0cd8f902cee1038318606bd8e))
* **core:** read aps squad members from structured json ([9d3a65a](https://github.com/hop-top/tlc/commit/9d3a65a497e2cb15d2f3dff089509558dbc67358))
* **core:** reserve blocked_from meta key ([bac8d31](https://github.com/hop-top/tlc/commit/bac8d3147c250bf1f5513348b0be3ff8ac8835c2))
* **core:** status validator reads effective vocabulary ([042bcc3](https://github.com/hop-top/tlc/commit/042bcc31034a3b8a4fe03a474e130ddb9cb47758))
* **core:** terminality decides age-nudge and reminder exemption ([1bab952](https://github.com/hop-top/tlc/commit/1bab9523fa798dc70920c4b6b755770ea49c2c4c))
* **core:** update old-vocabulary tests, reject guards keyed on terminal status, sweep uppercase status literals ([56e7fc6](https://github.com/hop-top/tlc/commit/56e7fc6cf56eb2108e8fd26acd6ed8e00f094ded))
* **core:** wire loaded user config into the workflow ([4f04f97](https://github.com/hop-top/tlc/commit/4f04f97c62585829f06908f0ad2538c860bd9d93))
* **core:** wrap external errors at file, webhook and exec boundaries ([ec00f73](https://github.com/hop-top/tlc/commit/ec00f731513cfb4af6804a10c7b0c33784d29096))
* **events:** prefix agent.* topics with tlc. so audit subscriber sees them ([4886484](https://github.com/hop-top/tlc/commit/48864848f115ca20cd566bdcd6f0c9b0458b4d3b))
* **flow:** correct exec cassette replay + passthrough shim build ([#152](https://github.com/hop-top/tlc/issues/152)) ([d1d1a8e](https://github.com/hop-top/tlc/commit/d1d1a8eec4d6822cd3e0b061c79fb073f1fdb0ff))
* **flowtest:** kill exec-runner child process groups via Setpgid (T-0071) ([5ba5274](https://github.com/hop-top/tlc/commit/5ba52744426003ab095b16f2c3144e7a94d46d80))
* **flowtest:** suppress noctx + errcheck on intentional exec-runner sites (T-0071) ([2616598](https://github.com/hop-top/tlc/commit/26165987f9122b538c0f8e18f0adc41bda1e2ce4))
* **github-sync:** built-in vocabulary labels backlog and in_review ([16ddf25](https://github.com/hop-top/tlc/commit/16ddf2584010b8d3f4ade9f7c61ac6c30915ea8a))
* hide typeid from default human output (tlc-typeid-display-hygiene) ([#102](https://github.com/hop-top/tlc/issues/102)) ([be8dfa7](https://github.com/hop-top/tlc/commit/be8dfa7c26a2b5bcb6729a9f8bb1e686d56cef87))
* **inbox:** resolve create default status through core ([6363aa3](https://github.com/hop-top/tlc/commit/6363aa3f2794c3b718393c3aac74c60e11d0bee1))
* **inbox:** validate status against configured vocabulary ([a573232](https://github.com/hop-top/tlc/commit/a573232cb644315d171a6b54a96452579ed7c80f))
* **init:** --from-export takes a closed allowlist of keys ([3c3bf2d](https://github.com/hop-top/tlc/commit/3c3bf2d0b4a680bcd991864f1018b3d530c326a8))
* **init:** create database before registering, write config last, undo on failure ([1ed46fd](https://github.com/hop-top/tlc/commit/1ed46fd7641a4909a9e27387744cb813770a95bb))
* **init:** dry run previews --from-export values ([685bd28](https://github.com/hop-top/tlc/commit/685bd281f61ca5d53272c139f1fdee2bab720ac7))
* **init:** dry-run storage line names new config's database ([e5b9887](https://github.com/hop-top/tlc/commit/e5b9887c7d225d25ef91d10c8385b10a6ffb0fe2))
* **init:** honor --dry-run ([f5bda15](https://github.com/hop-top/tlc/commit/f5bda15ff113e64576f3c7d4840912baf92cb3a7))
* **init:** ignore database files, refuse symlinked export db_path, fail on database create error ([bfad558](https://github.com/hop-top/tlc/commit/bfad558576bedba906d53f1a62b5b4cfee27c2cf))
* **init:** register the resolved db_path, not the local one ([7ec471e](https://github.com/hop-top/tlc/commit/7ec471e6378ec6444c140a1ea980347bedc178a6))
* **init:** reject database URI syntax in export db_path ([49d3786](https://github.com/hop-top/tlc/commit/49d3786480fd1b83d01064021fab5e80e9a94bb8))
* **internal:** wrap external errors in config, uri, workspace and shims ([dd45c6b](https://github.com/hop-top/tlc/commit/dd45c6b3028b511f2f06b9a76f24a83aa4abcca6))
* **labels:** dedupe generated axes by label name ([083b5f5](https://github.com/hop-top/tlc/commit/083b5f52ecbb9d7019912502315abf4fcf4bab70))
* **labels:** dimension-prefixed type axis, effort axis in templates ([d5efbfc](https://github.com/hop-top/tlc/commit/d5efbfccd8036a83fc4055ffd8b3a73adcfc69ef))
* **labels:** distinct swatches for status:blocked and needs:* ([e90e96d](https://github.com/hop-top/tlc/commit/e90e96d1c8c9b0f2a4666f0c9459d47b6c531ffa))
* **labels:** resolve phantom project types in label templates ([5c8170c](https://github.com/hop-top/tlc/commit/5c8170c549357e63a14fcfe5b447aca3eb918ce1))
* **labels:** restore built-in priority forge swatches ([b52708b](https://github.com/hop-top/tlc/commit/b52708bb4a364c29e758f1ecb10d43c74896ee16))
* **lint:** deprecated pflag field, dead directive, intentional discards ([1d120c7](https://github.com/hop-top/tlc/commit/1d120c73698a1abd6ce89e42cd7e768bc1716f5e))
* **lint:** keep tag-policy rejection message unwrapped ([c4b7d11](https://github.com/hop-top/tlc/commit/c4b7d114c239e5e8ea5abd4fccbae7eeb273c167))
* **output:** write structured records past kit unrendered-output guard ([92bebc8](https://github.com/hop-top/tlc/commit/92bebc86d824863c33cdf18f920255cc6e805c6e))
* **plan:** accept canonical slash cross-project refs, stop dropping them ([821db18](https://github.com/hop-top/tlc/commit/821db18513d6239c9452b38be343a7e692993dfd))
* **plan:** resolve "T-NNNN" blocked-by refs to durable task IDs ([d100f4e](https://github.com/hop-top/tlc/commit/d100f4e7c2043523b16a70740e17fc51a6f3691a))
* **plan:** resolve blocked-by display aliases via seq lookup ([9ad86ec](https://github.com/hop-top/tlc/commit/9ad86ec82eba2f05c7fe4e08df08b54d7a76193a))
* **plan:** resolve blocked-by refs and stop --add-plan wiping manual edges ([3cd5a5f](https://github.com/hop-top/tlc/commit/3cd5a5f6caa2aa976fa52a9a97dd046578b23270))
* **plan:** stop --add-plan wiping blocked-by edges it did not author ([3f5cbb6](https://github.com/hop-top/tlc/commit/3f5cbb656c0c5ffa54e9b502b3f693af9f59220e))
* **plugins:** wrap file errors in vtodo-sync ([cfd74c9](https://github.com/hop-top/tlc/commit/cfd74c920667beb58543df8e56cacdfb54969b31))
* **policy:** opt in to env principal on local cli ([3d337bd](https://github.com/hop-top/tlc/commit/3d337bdf83ec39f25003c7cd3da42e824715419f))
* **project:** confine track documents to the tracks directory ([17132b4](https://github.com/hop-top/tlc/commit/17132b42f586fef5b887941e086e225279959415))
* **project:** export and import tracks and sequence counters ([9970f0c](https://github.com/hop-top/tlc/commit/9970f0cf5cf3cbf1f06d2b04776d79e58f20900a))
* **project:** import keeps each task's log order ([a71e620](https://github.com/hop-top/tlc/commit/a71e62033f48bd4cb4136ae38159e5ee30747e6b))
* **project:** import rebuilds tracks/tracks.md ([c3cbf7c](https://github.com/hop-top/tlc/commit/c3cbf7ce7bab87e46d81c66198d7948c4e834e11))
* **project:** import refusal hints --from-export only for files with config ([f68443d](https://github.com/hop-top/tlc/commit/f68443dfe6bfbec64de0086361587fce963a54e1))
* **project:** import refuses a file from another project id ([0a0dfb6](https://github.com/hop-top/tlc/commit/0a0dfb6ff8d2c73357d3aa6e5c665ba317855fd1))
* **projection:** skip already-existing task IDs in ingestTODO without warnings (T-1234) ([44c594e](https://github.com/hop-top/tlc/commit/44c594e6e13c7c1cfc411cd6b6cb07b1e2f9ceb1))
* **project:** lint findings on registry update and cross-project lookup ([2ce92b5](https://github.com/hop-top/tlc/commit/2ce92b502639fd0b29b675c37f490227b5bf5306))
* **project:** read and write the projects registry in the global database ([a91b6c8](https://github.com/hop-top/tlc/commit/a91b6c873bd29c6f1fe2222da72385be0d3d862d))
* **project:** repair --adopt-local removes stale rows ([4535d1f](https://github.com/hop-top/tlc/commit/4535d1fdcf3ce5b2d1e6f20391a8c9bcf2107474))
* **project:** repair hint follows what was applied ([3d5f301](https://github.com/hop-top/tlc/commit/3d5f301577252b1c761250f156074cd8da379901))
* **recipe:** apply human.assignee to materialized tasks ([be06af1](https://github.com/hop-top/tlc/commit/be06af1085bc418ded367959bf129aaed8ab5a00))
* **recipe:** fold tlc keys on every locate path ([77bdded](https://github.com/hop-top/tlc/commit/77bdded6cb808bb5353f7cd298f016746eb712dd))
* **recipe:** grade when-skipped steps as passed in recipe test ([17b8629](https://github.com/hop-top/tlc/commit/17b8629b1c2b38558cc30d86347ea71870b90ff1))
* **schema:** drop task_logs cascade so notes survive task delete (T-1232) ([18a3e29](https://github.com/hop-top/tlc/commit/18a3e29a966c3cd39028ba4eb5f6aa9eb8e5da7c))
* **serve:** HTTP create default status from configured vocabulary ([0cb090c](https://github.com/hop-top/tlc/commit/0cb090c8e3d8a987d999fc032a772142eddcd1db))
* **status:** lipgloss v2 color type for status colors ([062c7c5](https://github.com/hop-top/tlc/commit/062c7c50fc7d22777312e12115e528e881f8b7d2))
* **storage:** bounded retry on first WAL switch; skip when already WAL ([c5fd2fc](https://github.com/hop-top/tlc/commit/c5fd2fc7b443702e572ac1350bad7fad4bd93ede))
* **storage:** break task_logs timestamp ties by id ([#154](https://github.com/hop-top/tlc/issues/154)) ([f1ff264](https://github.com/hop-top/tlc/commit/f1ff264fda60ab409cc476898cea2be54949d67b))
* **storage:** classify busy by driver code; ctx-aware WAL backoff ([fb4898a](https://github.com/hop-top/tlc/commit/fb4898a3f28e6ae1b0ba7173951f63bd31c55430))
* **storage:** drop half-built status data migration ([6e1e622](https://github.com/hop-top/tlc/commit/6e1e622207fe304553a19a9aee5a6619139feadf))
* **storage:** migration version read errors abort; rollback survives ctx cancel ([1affc73](https://github.com/hop-top/tlc/commit/1affc73eeb3c0898d09c843fb17fd211422573c7))
* **storage:** overdue predicate excludes configured terminal statuses ([42c17ee](https://github.com/hop-top/tlc/commit/42c17ee8440720365a9e3763796840c5a0594294))
* **storage:** renumber dup-fix cleanup migration to v17 ([f21e109](https://github.com/hop-top/tlc/commit/f21e1093e0de5436a9073835d25bc534707e73c6))
* **storage:** status filters match legacy labels for every operator form ([4f2000a](https://github.com/hop-top/tlc/commit/4f2000a02dbfb4766aed03779f83950026fcb7f3))
* **storage:** stop a nil context deadlocking the connection pool ([0c3f479](https://github.com/hop-top/tlc/commit/0c3f479a1685b7c9123cbe31d06504b0b59416d1))
* **storage:** Task temporal write+read normalise to UTC via kit util (T-1383) ([#133](https://github.com/hop-top/tlc/issues/133)) ([c50d4c7](https://github.com/hop-top/tlc/commit/c50d4c7e617247e137878374f199bbb4797a359a))
* **storage:** validate task sort keys and filter fields against an allowlist ([4999330](https://github.com/hop-top/tlc/commit/4999330952e27306b4d42268e436262de5d809e8))
* **storage:** wrap external errors at filesystem and sql boundaries ([137d27a](https://github.com/hop-top/tlc/commit/137d27a15519a2507a53ea3a1885003ab2843d0f))
* **sync:** github direction key matches documented spelling ([4dbcbbb](https://github.com/hop-top/tlc/commit/4dbcbbb441951d1ac72e2b34434fdd2537606b85))
* **sync:** route auto-config write through writable config path ([2e35ed6](https://github.com/hop-top/tlc/commit/2e35ed66e403f6c24e07d638c65aa17a6e74797d))
* **task:** normalize --remove-blocked-by refs like --add-blocked-by ([941a95c](https://github.com/hop-top/tlc/commit/941a95c420c789ba0ba8ef7bf0790c82d8ee0358))
* **task:** rename journal format field ([368d46f](https://github.com/hop-top/tlc/commit/368d46fe4862e12fb0dc213a5a5bff39590f25e2))
* **test:** pin TLC_MODE in TestFindAllConfigs (T-1379) ([#123](https://github.com/hop-top/tlc/issues/123)) ([4a1b4e9](https://github.com/hop-top/tlc/commit/4a1b4e9b2d883eb6bb8fa6c452ce2de3de50ebc8))
* **tui:** backlog off the board; distinct backlog label swatch ([d7d9125](https://github.com/hop-top/tlc/commit/d7d9125cb0303863e53aa4b18b59243e9c112dd1))
* **tui:** kanban columns and grouping follow config ([7e92fc6](https://github.com/hop-top/tlc/commit/7e92fc6fc59225c373a8d37dbf25031cd9558687))
* **tui:** rotate ring and create default follow config ([a0a4c37](https://github.com/hop-top/tlc/commit/a0a4c373694196971f7e84fd2e54e7d398234199))
* **tui:** sort rank and kanban move follow config ([0335145](https://github.com/hop-top/tlc/commit/03351451a5425e913742b777bca27d6039f6a8f1))
* **tui:** status cell reads configured marker ([ec85122](https://github.com/hop-top/tlc/commit/ec85122be133a7cc26c23c3e6ef40015ddcdd885))
* **ui:** seed ui.theme default so key search can find it ([978aa90](https://github.com/hop-top/tlc/commit/978aa906450e1aa91aa539cb54a015d495cd68ba))
* **uri:** cross-project refs fall back to the project's configured db ([03075a5](https://github.com/hop-top/tlc/commit/03075a55d907203fbfab4ba91d40c7d62b094b1b))
* **uri:** resolve T-NNNN display ids in the target project's seq ([ca642d0](https://github.com/hop-top/tlc/commit/ca642d059778179f97e98f736f31ebcbd8a793e2))
* **vtodo,cli,core:** address Copilot review on PR [#96](https://github.com/hop-top/tlc/issues/96) ([f2935b1](https://github.com/hop-top/tlc/commit/f2935b13987b6bcb806ffb6c1bcb78730cb7b8f5))
* **workflow:** empty state machine rules no longer install built-in ones ([bcfa253](https://github.com/hop-top/tlc/commit/bcfa25350e7e797ed038c12a4c202025c3427d2b))
* **workflow:** match task.workflows override tags case-insensitively ([fda66e8](https://github.com/hop-top/tlc/commit/fda66e88c53af231af9a63c139e00bc300ef316b))
* **workspace:** rank unranked vocabulary values after ranked ones ([e18b5c6](https://github.com/hop-top/tlc/commit/e18b5c66fce22eefaf48819120e1c45101d75558))
* wrap external errors across internal and plugin layers ([0512060](https://github.com/hop-top/tlc/commit/05120607883e407fa3c2faef77acc7426f11d64d))


### Performance

* **cli:** run subprocess e2e tests in parallel ([c6ac061](https://github.com/hop-top/tlc/commit/c6ac061d5d2f34fa5aa9e8db00094d70107d694e))
* **storage:** apply pending migrations in one transaction ([5ad783c](https://github.com/hop-top/tlc/commit/5ad783cbda7f922ca5dd65d50516b3ee797db5fd))


### Refactoring

* **cli:** stop shadowing kit root globals ([941084e](https://github.com/hop-top/tlc/commit/941084e008e7ed2bebcd140dd87b701a7ee51492))

## Changelog

## Unreleased

### Added

- Built-in recipes: an embedded set compiled into tlc, searched after
  `recipe.dir`, `.tlc/recipes` and the user recipes dir, so any same-name
  recipe shadows it. First entry: `track-consolidate`, which audits a
  set of tracks against the code and ends with fewer tracks, read-only
  until a human approves the generated apply script.
- Built-in recipe `decision-record`: options with trade-offs, a
  recommendation, the owner's decision as a human gate, then a numbered
  record in `docs/decisions` and a `decision:<record>` tag on every
  affected task.
- Root `tlc status` subcommand: read-only project + caller snapshot
  (detected project, caller identity, in-progress/TODO task counts,
  overdue items). Satisfies kit's `checkReservedStatus` shape rule
  and gives users a short health view at the root. (T-1394)
- Kit 12fcc command-surface annotations on every cobra leaf:
  `kit/side-effect` (86 leaves), `kit/idempotent` (61),
  `kit/top-level-verb` (8), plus `Long:` descriptions on 48 leaves
  that previously had none. See
  [`docs/12fcc-conformance-split-plan.md`](docs/12fcc-conformance-split-plan.md)
  for the full contract. (T-1389 — umbrella)
- `--note|-n` flag on `tlc task update` (when `--status` is set) and
  `tlc task delete` (T-1178). Note text is recorded on the
  STATUS_CHANGED / DELETED `task_logs` entry, mirroring the existing
  `tlc task complete --note` pattern.
- `tlc/runtime/policy` adoption: declarative policy YAML at
  `$XDG_CONFIG_HOME/tlc/policies.yaml`, evaluated against state
  changes via kit's policy engine. First boot seeds the file from
  a bundled default; existing user files are never overwritten.
  Default policy: `delete-requires-note`. See
  [`docs/policies.md`](docs/policies.md). (T-1192)

### Fixed

- `task show A B` with `--format json|yaml|csv` (or `--json`, `--jq`,
  `--template`) emits one document, an array of the single-id records;
  a single id keeps its object.
- `audit list` and `project export` print `[]` instead of `null` when
  empty; `workspace list` prints `spaces: []` for a workspace with none.
- `project list`, `workspace list` and `recipe materialize` yaml keys
  match their json keys (`project_id`, `db_path`, ...); `recipe
  materialize` yaml no longer nests the result under one key.
- `tag <tag...>` honours `--format` like `task list`.
- `task create` honours `--format json|yaml|csv` and `--template`: one
  record with the fields of a `task list` row. `--dry-run` with a
  structured format returns kit's plan document (`command`, `effects`,
  `warnings`, `generated_at`): an effect for the task row, preceded by
  one for a track the run would auto-create; nothing is written and no
  `seq` is consumed. Default text output is unchanged.
- `task create --dry-run --track <new>` no longer creates the track.
- `track create` honours `--format json|yaml|csv`
  and `--template` the same way: one record with the fields of a
  `track list` row plus `scaffolded` (project-relative paths) and
  `warnings`. `--dry-run` with a structured format returns kit's plan
  document: an effect for the track row and one per file the scaffold
  would write (project-relative paths); nothing is scaffolded.
- Task write verbs (`assign`, `claim`, `unclaim`, `unassign`, `block`,
  `unblock`, `complete`, `reopen`, `cancel`, `submit`, `approve`,
  `reject`, `delete`, `update`, `sync-projection`, `execute`) honour
  `--format json|yaml|csv` and `--template`: one array of task records
  (the `task list` fields), one element per task changed, whatever the
  number of ids. `--dry-run` with json|yaml returns kit's plan with one
  effect per task. Output goes through the command's writer. Default
  text output is unchanged.
- `task remind` with json|yaml prints one object with `overdue`,
  `due_today`, `upcoming` (task records) and `age_nudges`, each always
  present. `task stale` prints `[]` when nothing is stale. `task move`
  and `task reprioritise` render yaml as well as json; `task move`
  json no longer ends in an error after a successful write.

### Changed

- Bumped `hop.top/kit` to the 12fcc-leak branch tip (strict
  command-surface validation: `Root.Validate()` fires at boot and
  rejects unannotated leaves). Boot now fails loud if any leaf is
  missing a required annotation — the new `TestStrictValidationPasses`
  regression test guards this contract in CI. (T-1389)
- Destructive commands (`task delete`, `task unassign`, `task unclaim`,
  `track abandon`, `track archive`, `track delete`, `agent cancel`,
  `flow cancel`, `flow reject`, `project prune`, `alias remove`,
  `auth logout` — 12 in total) now require `--confirm=yes` from kit's
  persistent flag in non-TTY contexts. The
  pre-existing local flags (`--force`, `--yes`, `--no-prompt`) continue
  to work as bridges: when any local skip flag is true the bridge sets
  the inherited `--confirm` to `yes` before the kit gate runs. No
  user-facing CLI change unless scripts run destructive commands
  without any skip flag in a pipe. (T-1392)
- Schema migration v15: `task_logs` rebuilt without
  `ON DELETE CASCADE` on `task_id` so transition notes — including
  delete reasons recorded via `--note` — survive task deletion.
  Migration applies automatically on first run; existing rows are
  preserved. (T-1232)

### Deprecated

- Legacy `aliases:` key in `config.yaml` is now auto-removed after a one-time
  migration to `<config-dir>/aliases.yaml`. The deprecation warning that
  previously fired on every tlc invocation is now a single one-time message;
  on subsequent runs, no warning. No user action required — migration is
  defensive (won't strip the legacy key unless the YAML store has every
  legacy entry first). User-level + project-level configs both covered;
  system config (`/etc/tlc/`) intentionally untouched (root-only). (T-1339)

### Note for operators

- `tlc task delete <id>` without `--note` now exits 4 with a
  `policy "delete-requires-note" denied: ...` error. Update scripts
  to pass `--note "<reason>"`. To restore the pre-T-1192 behavior
  temporarily, edit `$XDG_CONFIG_HOME/tlc/policies.yaml` and remove
  the `delete-requires-note` rule.

### chore
- kit: migrate to role-based hierarchy (`hop.top/kit/go/<role>/<pkg>`).
  All 16 kit packages tlc imports moved from flat to role-based paths
  (e.g. `hop.top/kit/log` → `hop.top/kit/go/console/log`). Replace
  directive in `go.mod` carries the local kit + hdl worktrees until
  upstream tags publish. See `docs/kit-migration-playbook.md` for
  the migration procedure other consumers can reuse. Refs: T-0757,
  T-0794, PR #92.

### feat
- Plan ingestion: two-phase cross-track ref resolution handles
  circular plan references. Phase 1 creates tasks and captures
  any ref whose target track/plan/task is missing in
  `Meta["blocked_by_unresolved"]` instead of hard-failing.
  Phase 2 runs project-wide after every `track update
  --add-plan`, promotes newly resolvable refs into `blocked_by`,
  and rewrites plan.md files whose refs are now all concrete.
  A set of mutually-referencing plans can now be ingested in any
  order without the chicken-and-egg deadlock from T-0434. Hard
  errors (index out of range, title ambiguity) still fail the
  ingest immediately. (T-0435, story 076 scenarios 10-12)
- Plan ingestion: `blocked-by` frontmatter now accepts mixed entries:
  integer indices (intra-track, existing behaviour), concrete
  `"T-NNNN"` task IDs, and `"<track-id>#<N>"` cross-track refs
  (1-based into target track's linked plan). On success the
  source plan.md is rewritten on disk so subsequent ingestions
  read stable `T-NNNN` IDs. (T-0434, story 076)
- Cross-domain NL classifier: track/flow/project prompts now resolve without LLM
  - Keyword tokenizer + vocabulary layer (verbs, nouns, modifiers)
  - Fuzzy noun/verb matching via Levenshtein distance (typo-tolerant, distance ≤2)
  - Confidence scoring: exact match=1.0, distance-1=0.9, distance-2=0.8
  - Aggregate patterns: "count active tracks" → `track list --status active`
  - Pipeline: regex classifier → cross-domain classifier → LLM (LLM only as last resort)

### Added

- **Track registry** — first-class work stream entity grouping tasks with
  lifecycle management, computed health state, and phase progress:
  - `tlc track create/list/show/update/archive/abandon/delete` commands
  - `tlc track summary` project health pulse view
  - Track status machine: pending → active → completed/abandoned → archived
  - Computed state flags: stale, unlinked, blocked, healthy
  - Phase progress from task `phase:N` tags (format: `5/8 (P2/3)`)
  - `--track` flag on `tlc task create/update/list` for linking
  - Auto-transition: pending → active on first linked task claim
  - `--add-plan` flag with frontmatter task extraction and blocked-by
    resolution
  - Configurable plan-extractor command support
  - Cross-project qualified track IDs (`org_repo--track-id`)
  - `--all-projects` flag on `tlc track list`
  - Health thresholds in config: `tracks.stale_threshold`,
    `tracks.health.max_active`, `tracks.health.min_progress_to_start`
  - Overcommit warning when active tracks exceed threshold
- `--blocked <reason>` on `tlc task update`: set blocked reason on a task.
- `--unblock` on `tlc task update`: clear blocked reason.
- `--timeout <duration>` on `tlc task update` and `tlc task create`: set per-task
  stale timeout (e.g. `2h`, `30m`). Resets stale-crossing state on update.
- `effort` field on tasks: set sizing estimate (XS/S/M/L/XL) via
  `tlc task create --effort` or `tlc task update --effort`.
  Shown in `tlc task show`; serialized in JSON/YAML/TLS formats.

### Changed

- `tlc task list` now defaults to showing `IN_PROGRESS` and `TODO` tasks only (instead of all statuses), with `IN_PROGRESS` tasks sorted first. Use `--status` to override.

### Fixed

- config discovery now uses the OS user config directory for user config lookup
- config writes now target the active local config or the user config path; they no
  longer fall back to `/etc/tlc/config.yaml` when no writable config exists
- global TODO ingest now preserves `project_id` metadata and ignores foreign
  same-ID task lines instead of overwriting tasks in the current project
