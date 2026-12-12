# Changelog

## [5.0.0](https://github.com/secondshift-labs/gadfly/compare/v4.2.0...v5.0.0) (2026-12-12)


### ⚠ BREAKING CHANGES

* gadfly 5 loads only a flavor whose `supports` is 5. A flavor that says `supports: 4` stops every review that loads it, with "supports gadfly 4, and this is gadfly 5", until it says 5 or, as an extension can, writes the major of the gadfly that asks. `update.auto` installs 5 on its own within a day, so such a flavor moves before the release. `gadfly bot` is gone since 4.2.0, and orca-bots runs the review bot.

### Features

* release gadfly 5, which flavors must declare as supports 5 ([#75](https://github.com/secondshift-labs/gadfly/issues/75)) ([5262a0a](https://github.com/secondshift-labs/gadfly/commit/5262a0aaf5ee6de3dab318deb03bf24ed773f339))


### Bug Fixes

* **update:** close the last gaps in the mise advice ([#76](https://github.com/secondshift-labs/gadfly/issues/76)) ([de25056](https://github.com/secondshift-labs/gadfly/commit/de2505687b13621f0c28b7593675bef3625f8bc8))
* **update:** name the mise or brew command in the release notice ([#71](https://github.com/secondshift-labs/gadfly/issues/71)) ([4d4db6a](https://github.com/secondshift-labs/gadfly/commit/4d4db6acae4ed6d7c32df5ae07d602348236a570))

## [4.2.0](https://github.com/secondshift-labs/gadfly/compare/v4.2.0...v4.2.0) (2026-12-12)


### Bug Fixes

* **update:** name the mise or brew command in the release notice ([#71](https://github.com/secondshift-labs/gadfly/issues/71)) ([4d4db6a](https://github.com/secondshift-labs/gadfly/commit/4d4db6acae4ed6d7c32df5ae07d602348236a570))

## [4.2.0](https://github.com/secondshift-labs/gadfly/compare/v4.1.0...v4.2.0) (2026-12-12)


### ⚠ BREAKING CHANGES

* gadfly bot and gadfly doctor --for bot are gone. Use orca-bots gadfly-review and orca-bots doctor --for gadfly-review.

### Features

* remove gadfly bot, which moved to orca-bots ([8f739ed](https://github.com/secondshift-labs/gadfly/commit/8f739ed4d62fb67ab60c170389ab55b87bfd6185))
* **review-local:** show which lenses found each finding ([e073428](https://github.com/secondshift-labs/gadfly/commit/e07342899c29026645e0781557274ffc0e64425a))
* **review-pr:** send each finding's lenses to loupe ([8edc6d5](https://github.com/secondshift-labs/gadfly/commit/8edc6d52bfe0e9da00fbb999d96e978a23f07d11))
* **review-pr:** send the recommended action as loupe's verdict ([#60](https://github.com/secondshift-labs/gadfly/issues/60)) ([d354a3a](https://github.com/secondshift-labs/gadfly/commit/d354a3a4ea6f0c7d8a1d642a720089d245a3dc11))
* **reviewer:** tag each team-review finding with its lens ([0d91069](https://github.com/secondshift-labs/gadfly/commit/0d91069cabecce94335ccc06647e009cb2b2d144))
* **risk:** rate risk low, medium or high ([#67](https://github.com/secondshift-labs/gadfly/issues/67)) ([2103706](https://github.com/secondshift-labs/gadfly/commit/2103706c1a20dda6bae0a855a543c67e3f8955ef))
* **routing:** give each review a risk verdict ([#38](https://github.com/secondshift-labs/gadfly/issues/38)) ([42c0d93](https://github.com/secondshift-labs/gadfly/commit/42c0d9387eb65c81c6c29596644bf13b9f46a7ca))
* **settings:** keep the bot's keys for orca-bots and refuse to set them ([869769b](https://github.com/secondshift-labs/gadfly/commit/869769b65ca5bc2324ed72b5cea48753db42f88b))
* **update:** say an update that nobody watched, with the handover ([fdfe1b1](https://github.com/secondshift-labs/gadfly/commit/fdfe1b130499725fcb1f41e0ec80be7fccebe161))
* **update:** say what to run while the Orca bot waits for orca-bots ([b1cf113](https://github.com/secondshift-labs/gadfly/commit/b1cf1135a6ce8d31e61817f8e1b04800697df00b))


### Bug Fixes

* address six findings of the 2026-12-11 deep review ([#68](https://github.com/secondshift-labs/gadfly/issues/68)) ([c81ab98](https://github.com/secondshift-labs/gadfly/commit/c81ab98b9507f047bcc7acb482a6f2774a46f82f))
* **extension:** keep the name bot from an extension ([ea7049d](https://github.com/secondshift-labs/gadfly/commit/ea7049dca74068ce036710e5161e47f38185f990))
* **review-pr:** name a pre-release build and the size limit's home ([#65](https://github.com/secondshift-labs/gadfly/issues/65)) ([216fe11](https://github.com/secondshift-labs/gadfly/commit/216fe1143314cabda978aeb74b78ca787ad7d9fd))
* **routing:** read only plain table names in a multi-table delete ([#66](https://github.com/secondshift-labs/gadfly/issues/66)) ([312e0d3](https://github.com/secondshift-labs/gadfly/commit/312e0d38d907b99d5e18de10d4259be8f9d8410f))
* **settings:** say how to clear a bot key, and mend the stale docs ([9eec425](https://github.com/secondshift-labs/gadfly/commit/9eec425efa4e9d1bc3a2ad576a4b467f9d7c59f7))
* **settings:** stop checking that the bot's folders are on this machine ([679a31e](https://github.com/secondshift-labs/gadfly/commit/679a31e933ace47ca330c431b9b5960264df019c))
* **sweep:** close a published round's loupe review tab ([#57](https://github.com/secondshift-labs/gadfly/issues/57)) ([c128b70](https://github.com/secondshift-labs/gadfly/commit/c128b70f34acf893d480e87f3c1fd9ea19868323))
* **update:** say an update in the background once, though said mid-step ([0118d17](https://github.com/secondshift-labs/gadfly/commit/0118d170e2124729378713cf12bb5e999f825fde))
* **update:** say only a turned-on automation fails, and what to remove ([ebc8d45](https://github.com/secondshift-labs/gadfly/commit/ebc8d45bb2576700ac825f7e4a19853f5c053a10))

## [4.1.0](https://github.com/secondshift-labs/gadfly/compare/v4.0.3...v4.1.0) (2026-12-08)


### Features

* **hooks:** ask for a review before a branch's first pull request ([1913ca1](https://github.com/secondshift-labs/gadfly/commit/1913ca11d083789c174d6bcd0fb582bc88dd857a))

## [4.0.3](https://github.com/secondshift-labs/gadfly/compare/v4.0.2...v4.0.3) (2026-12-05)


### Bug Fixes

* **harness:** read a failed command's error whole, from a file ([23c0c1d](https://github.com/secondshift-labs/gadfly/commit/23c0c1dfa70ec27189e4cdc9576ef47931faec04))

## [4.0.2](https://github.com/secondshift-labs/gadfly/compare/v4.0.1...v4.0.2) (2026-12-05)


### Bug Fixes

* **harness:** keep what a failed command printed after its first line ([cb296b7](https://github.com/secondshift-labs/gadfly/commit/cb296b70f922403f0fde8ae8e1b98e89ae10cf95))
* **update:** say which harness a background update left behind ([eff9816](https://github.com/secondshift-labs/gadfly/commit/eff98164388c8e5dc1e77f20cd1d756263c95921))

## [4.0.1](https://github.com/secondshift-labs/gadfly/compare/v4.0.0...v4.0.1) (2026-12-05)


### Bug Fixes

* **harness:** wait for Codex's plugin list, which can take a minute ([8efa49e](https://github.com/secondshift-labs/gadfly/commit/8efa49ecf0f807fb356fc809309bde394fcbc469))

## [4.0.0](https://github.com/secondshift-labs/gadfly/compare/v3.4.0...v4.0.0) (2026-12-05)


### ⚠ BREAKING CHANGES

* **skills:** a review no longer reads GADFLY_OVERLAY itself. It runs `gadfly method resolve`, so a review needs a gadfly that has that command, which `gadfly update` installs with the plugin. A Claude Code review that could not read the overlay used to go on with the core alone. A review now stops when its flavor cannot be resolved.
* **batch:** skills/gadfly-review-batch/scripts and skills/gadfly-pr-queue/scripts are removed. Run gadfly batch <verb>, gadfly sweep and gadfly queue in their place. An overlay's gadfly-overlay.md must say supports: 4.
* **cli:** the batch skill's guide calls gadfly batch and gadfly sweep, and no longer the two scripts under the skill's folder. An automation or a hook that starts skills/gadfly-review-batch/scripts/review-batch itself must start gadfly batch <verb> or gadfly sweep.
* **skills:** every skill needs the gadfly binary on PATH. A machine with the plugin alone runs no skill: each one stops and prints the install command. The batch skill's sweep no longer reads PR_QUEUE_BIN.

### Features

* **batch:** keep a review's rewrite of mise lock files from git ([42f7e6c](https://github.com/secondshift-labs/gadfly/commit/42f7e6ce0300a097198f6b0c141f425aa2f5ee04))
* **cli:** add an interactive settings editor and terminal color ([73f6144](https://github.com/secondshift-labs/gadfly/commit/73f6144dd99cfab81ab9cd8fec3361154e81e3ec))
* **cli:** add flavors, with gadfly flavor and gadfly method resolve ([28f1deb](https://github.com/secondshift-labs/gadfly/commit/28f1deb70b8df3f4913d19eb8cd186456f6eedcd))
* **cli:** add gadfly batch and gadfly sweep, in go ([2512906](https://github.com/secondshift-labs/gadfly/commit/251290658c6feb27184984b6828c6020c81d1c09))
* **cli:** add gadfly bot image, which writes the bot's image ([f12bac0](https://github.com/secondshift-labs/gadfly/commit/f12bac023158fbf4c08b3adf239d644c2b365454))
* **cli:** add gadfly bot, for the orca bot that runs the sweep ([b164cf5](https://github.com/secondshift-labs/gadfly/commit/b164cf5a6af06eea730909836d447fb9d05bfcea))
* **cli:** add gadfly completion, for bash, zsh, fish and powershell ([71a5c0c](https://github.com/secondshift-labs/gadfly/commit/71a5c0c934e152123fe0ce8ccf9acbf821290cf2))
* **cli:** add gadfly extension, for a program that extends gadfly ([7a5fc6e](https://github.com/secondshift-labs/gadfly/commit/7a5fc6e82a3e4b70c6730501fd3d564383bf0130))
* **cli:** add gadfly queue ([205bc56](https://github.com/secondshift-labs/gadfly/commit/205bc5664d7e9c0ba3395bf786fc4baf01fda137))
* **cli:** add gadfly settings ([d197a03](https://github.com/secondshift-labs/gadfly/commit/d197a0394a39566e36638f193ffb79b84c119bd3))
* **cli:** add gadfly update and the installer ([d7b4189](https://github.com/secondshift-labs/gadfly/commit/d7b41897fe35be2acd161766d905257940375294))
* **cli:** add the calls that the batch commands make ([42618c1](https://github.com/secondshift-labs/gadfly/commit/42618c1f4803f425919b6ed5a4ce85b61f0b410d))
* **cli:** add the gadfly binary and gadfly doctor ([0f8d1c5](https://github.com/secondshift-labs/gadfly/commit/0f8d1c56310b3f072d3b8c10c8772fcd770e2223))
* **cli:** give every command a help page to scan ([16ed3fb](https://github.com/secondshift-labs/gadfly/commit/16ed3fb348d5969eba510fe5cf6a3f1d6fc689a3))
* **cli:** have gadfly doctor check the folders of local clones ([cdc127a](https://github.com/secondshift-labs/gadfly/commit/cdc127a2682469b00550c06e94a45d0526ec429b))
* **cli:** let a setting leave pull requests out of the queue ([4bb5e70](https://github.com/secondshift-labs/gadfly/commit/4bb5e70dd89c0197cfa5ca29d52e4eabae24be63))
* **cli:** port the batch skill's twelve decision modules to go ([6080353](https://github.com/secondshift-labs/gadfly/commit/60803535fe43d7a42dd6de9ce5ae0b296cf86c1a))
* **cli:** read json as node does, with each key in its place ([126bd80](https://github.com/secondshift-labs/gadfly/commit/126bd80578a0d9898f91b6c147038bb86294243b))
* **cli:** spell the settings' json form as --format json ([9fda85a](https://github.com/secondshift-labs/gadfly/commit/9fda85a7a72ebf75407426511c45340d2e1a2660))
* **hooks:** keep gadfly's agents from writing to github in claude code ([4bf7619](https://github.com/secondshift-labs/gadfly/commit/4bf761905ff4935d461807b86b6db178b5cfa56e))
* **install:** install with curl and attest releases of a public repo ([bdfe957](https://github.com/secondshift-labs/gadfly/commit/bdfe95780c5007c159a39cc80880a8ef57b692a9))
* **skills:** add gadfly-cli, a skill that is the command reference ([ed58520](https://github.com/secondshift-labs/gadfly/commit/ed58520fe712b2b07b8f4ea4d06840012f882077))
* **skills:** add the three pull request skills of the fork ([989767e](https://github.com/secondshift-labs/gadfly/commit/989767e5dd151a7c7a145bacff3f7206a90de521))
* **skills:** keep each guide in skill-guides and write stubs from it ([7c0b9fb](https://github.com/secondshift-labs/gadfly/commit/7c0b9fb75eee9431e7e10a269b8360a3e77ac9f9))
* **skills:** load each skill's guide from the gadfly binary ([9f2b3af](https://github.com/secondshift-labs/gadfly/commit/9f2b3af2d3a9015ab4b2baf7e7ec1b7fd1b0a614))
* **skills:** make every skill need the gadfly binary ([ae966cd](https://github.com/secondshift-labs/gadfly/commit/ae966cdc79ad9e0a4e66da5012bde8bf288bdca5))
* **skills:** read the review material through the flavor in effect ([39d2496](https://github.com/secondshift-labs/gadfly/commit/39d2496fa679cbd5e9fd2ba59d12db4ce9f65bc6))
* **skills:** require loupe 0.26.0 or later ([99f8960](https://github.com/secondshift-labs/gadfly/commit/99f8960c0b72d16c24b1ae6025982d2aa385c16b))
* **skills:** run the gadfly-pr-queue skill on gadfly queue ([7567fb7](https://github.com/secondshift-labs/gadfly/commit/7567fb729e19a8c2d5961f3e46510e1f8deac21a))
* **update:** install a newer release in the background ([68322f0](https://github.com/secondshift-labs/gadfly/commit/68322f090f363e907731095d9ead43d39e7c70d3))


### Bug Fixes

* **batch:** hold a launch back while its terminal is still open ([40d9a63](https://github.com/secondshift-labs/gadfly/commit/40d9a635d314af733fc858468df173fe445611eb))
* **batch:** keep a held review with its own draft out of the check ([fe1f1d4](https://github.com/secondshift-labs/gadfly/commit/fe1f1d4103fad0f8a96255efc3323ee015fed26e))
* **batch:** keep a post-index-change hook out of a review's tree ([418373b](https://github.com/secondshift-labs/gadfly/commit/418373b3238cc8df58b21891238e40474f21a375))
* **batch:** keep a review with a process in its tree on record ([feda6f9](https://github.com/secondshift-labs/gadfly/commit/feda6f9b6fbc034c53c135e06cbbec0c087d87cc))
* **batch:** let a draft on a clear pull request not block the sweep ([e51965d](https://github.com/secondshift-labs/gadfly/commit/e51965d0462839090a38f847269f1180a3d5551e))
* **batch:** make the hourly check and the quiet sweep exact ([af14f7a](https://github.com/secondshift-labs/gadfly/commit/af14f7a3cc98d759e7ed6e0337274314ad9a65a8))
* **batch:** name a kept worktree and a held agent once a day ([dfa9ee0](https://github.com/secondshift-labs/gadfly/commit/dfa9ee0f73cf56dabfac6ab2a05132dbfad97bc4))
* **batch:** read each row of orca's worktree list by itself in wait ([ffc9167](https://github.com/secondshift-labs/gadfly/commit/ffc916761eb71549a1a698a173d4a7b76f7f95e2))
* **batch:** start a review again once its agent is gone ([469371c](https://github.com/secondshift-labs/gadfly/commit/469371c4ce10d7c46f4c86fcb0d1bb3ce3354f53))
* **batch:** turn git hooks off for an untrusted review's agent ([69542aa](https://github.com/secondshift-labs/gadfly/commit/69542aa6e0010cc8583fd603cb7fb3f346ac1b1d))
* **bot:** bound the precheck's limit, and let an owner take one back ([365beae](https://github.com/secondshift-labs/gadfly/commit/365beaeea03772edd7cb3689bb1cebf7659607e0))
* **bot:** keep an owner's prompt, and say what an update found ([e0195cb](https://github.com/secondshift-labs/gadfly/commit/e0195cb54b5ea7272e4d0994541041a8c3b1db35))
* **cli:** correct doctor's orca, loupe and plugin checks ([78b5d92](https://github.com/secondshift-labs/gadfly/commit/78b5d92b9e4c5295a570fc6b52e1eb47a4a11e0d))
* **cli:** list the bot's commands under a heading of their own ([a63bd63](https://github.com/secondshift-labs/gadfly/commit/a63bd63be61d195d9562a0cd2caabfe00ce4ecc8))
* **cli:** mend what the review of gadfly queue found ([0e85fb1](https://github.com/secondshift-labs/gadfly/commit/0e85fb1c527e953f120d96ee9a993f57ab5ccdae))
* **cli:** mend what the review of gadfly settings found ([37ebea9](https://github.com/secondshift-labs/gadfly/commit/37ebea9eca7c1a8fdf4ccede6e6d22634633df77))
* **cli:** mend what the review of gadfly update found ([ecd2e1b](https://github.com/secondshift-labs/gadfly/commit/ecd2e1b6886c7a801be33230ac20981d3b8b5e95))
* **cli:** show a batch verb's required flags without brackets ([667f655](https://github.com/secondshift-labs/gadfly/commit/667f65586edc2f60810cda9a2e56bcf6e6f4be33))
* **doctor:** judge the gh login of the host that gh uses ([c9c0a1a](https://github.com/secondshift-labs/gadfly/commit/c9c0a1a310e6e34781771ad206063d9e0abae8f9))
* **extension:** ask again after another command's sync, unless shared ([4c3beba](https://github.com/secondshift-labs/gadfly/commit/4c3beba601aa4d671c1cbe037b2b4906fb668b60))
* **extension:** give a review's refresh ninety seconds in all ([719d71e](https://github.com/secondshift-labs/gadfly/commit/719d71ea15f4f234d9b279aa2dde9b582e0a1f96))
* **extension:** judge a folder as a review reads it ([34105a7](https://github.com/secondshift-labs/gadfly/commit/34105a7516c84c32a1a78824e5fec1d0e15b4a77))
* **extension:** judge an answer by what holds for every review ([f43d607](https://github.com/secondshift-labs/gadfly/commit/f43d607c28ff0c0a37214f89e01bac2122671b1a))
* **extension:** keep a usable flavor, and name each fix ([237d85a](https://github.com/secondshift-labs/gadfly/commit/237d85abaabc4f46247cec4a4365e730dca4e242))
* **extension:** keep a working sync's lock, and share less of a failure ([d13023b](https://github.com/secondshift-labs/gadfly/commit/d13023bb91178ee15c16e34b0d9c9d9b7dd31ad2))
* **extension:** record a program's full path, and bound each call ([8917dd1](https://github.com/secondshift-labs/gadfly/commit/8917dd1c8e67d3b4e466a211653adab8c8f40300))
* **extension:** run one sync of an extension at a time ([6711370](https://github.com/secondshift-labs/gadfly/commit/6711370a66fb1b2d1c2876145370502dfb9712bf))
* **extension:** say when the caller's time ended a call ([52ee407](https://github.com/secondshift-labs/gadfly/commit/52ee4073b90fb8cf935e7573855cce961b58bf3a))
* **extension:** say which record stands after a sync lost its lock ([1db7598](https://github.com/secondshift-labs/gadfly/commit/1db75983747a5459857931c3c525f780f0004258))
* **extension:** share only an answer, and take a left lock over in time ([8bf6d42](https://github.com/secondshift-labs/gadfly/commit/8bf6d4275f8b1655b70c38133c4a5de17ea310eb))
* **flavor:** judge a default by what holds on every machine ([5ec7a5f](https://github.com/secondshift-labs/gadfly/commit/5ec7a5f87412187aa40d3ba8462e82289343492b))
* **flavor:** name a flavor's unknown word where it stops a command ([efcaba7](https://github.com/secondshift-labs/gadfly/commit/efcaba71236099fc3ee1e77599cfff60a0435d3a))
* **flavor:** pass over a flavor's word that this gadfly lacks ([3044cd2](https://github.com/secondshift-labs/gadfly/commit/3044cd2b5732830dd212f3d795fa0a50130c4603))
* **flavor:** refuse a relative flavor, and check a resolved folder ([5652912](https://github.com/secondshift-labs/gadfly/commit/5652912055ad4f12349f46b4543ab6428a955c5b))
* **flavor:** say a flavor's unknown word, and keep its value ([dbae92b](https://github.com/secondshift-labs/gadfly/commit/dbae92b7c17268f985dbc44fa34e9c657a5268bb))
* **hooks:** give up again at a ;; with no case statement open ([09cff8a](https://github.com/secondshift-labs/gadfly/commit/09cff8a337eee8cb8b4953d42f635a6d4a56e340))
* **hooks:** give up on a case statement inside a command ([f67e0a7](https://github.com/secondshift-labs/gadfly/commit/f67e0a72e0417a13ef7e90e9a024bb16482b9b2b))
* **hooks:** judge a command's last line that ends in a backslash ([cf8029f](https://github.com/secondshift-labs/gadfly/commit/cf8029f234accb7f451bb9bf1e606e2bc734af65))
* **hooks:** let case and esac as arguments end no statement ([41d5d35](https://github.com/secondshift-labs/gadfly/commit/41d5d355485fa89f817b4ebed5d554218dfd9089))
* **hooks:** let each rule read the whole of its text ([fc0011d](https://github.com/secondshift-labs/gadfly/commit/fc0011d07d53dd254ff2b9ba4f9bd839e8ced0f0))
* **hooks:** read a nested command and a here-document in the split ([06595cd](https://github.com/secondshift-labs/gadfly/commit/06595cd0de729fc3722428644a7acd0e44222757))
* **hooks:** read a parenthesis inside braces as no command's end ([2cf6987](https://github.com/secondshift-labs/gadfly/commit/2cf6987681303e4bc87795b16740a6e994495336))
* **lock:** clear a lock's empty file one process at a time ([d5b9ee2](https://github.com/secondshift-labs/gadfly/commit/d5b9ee24a23e9b07f05563b3306435c6c6ec1518))
* **review-batch:** let a draft on a clear pr not block the sweep ([27fe4b9](https://github.com/secondshift-labs/gadfly/commit/27fe4b9d03805f30903333cf3a2903bdea7116e9))
* **skills:** check loupe's version before the capture ([406801d](https://github.com/secondshift-labs/gadfly/commit/406801dc2580ddcd7921ff05f21e43c3d90b5d36))
* **skills:** mend what the review of the guides' folder found ([394761f](https://github.com/secondshift-labs/gadfly/commit/394761f9c2f76755e9664d20042c5967591ad18e))
* **skills:** mend what the review of the rename and the fixes found ([af79d56](https://github.com/secondshift-labs/gadfly/commit/af79d56d651a75da00735be48384f7f69f838fa5))
* **skills:** mend what the review of the skills' guides found ([4c1a4a2](https://github.com/secondshift-labs/gadfly/commit/4c1a4a2f60bbcebba26d91249c59a18c35ea4da5))
* **update:** ask for an attestation of build provenance by name ([5e01aae](https://github.com/secondshift-labs/gadfly/commit/5e01aaeec35b9a51c373b0537e07ca0eff64b1d7))
* **update:** change the marketplace in the user's settings only ([dda3cbd](https://github.com/secondshift-labs/gadfly/commit/dda3cbd1fca88ca3fea5b1462a4f968e9e8d6059))


### Code Refactoring

* **batch:** remove the scripts that the go commands replaced ([b439321](https://github.com/secondshift-labs/gadfly/commit/b43932139ec461c91f2c5f02c062c3f1607d0ec4))

## [3.4.0](https://github.com/secondshift-labs/gadfly/compare/v3.3.0...v3.4.0) (2026-11-24)


### Features

* **codex:** move review models to gpt-6.2 ([f779054](https://github.com/secondshift-labs/gadfly/commit/f7790542d9a893252852d05f1ac806a6aa4148bb))
* let a written repo rule outrank a core checklist line ([a18d9c8](https://github.com/secondshift-labs/gadfly/commit/a18d9c8d21c9e6e55c1bbd821dd5dee677a89e49))
* read the repo's written standards in local and pr reviews ([7338dff](https://github.com/secondshift-labs/gadfly/commit/7338dff673c9ccc80796f51bbcadd4605a83115e))


### Bug Fixes

* **batch:** keep checkout hooks and mise config off untrusted prs ([0845858](https://github.com/secondshift-labs/gadfly/commit/0845858f9d9345e16a916e41fabc76e05d81d301))
* **batch:** move untrusted prs to their head with git hooks off ([7bf0a46](https://github.com/secondshift-labs/gadfly/commit/7bf0a460a245494cf6801e04a6a1d6b7010050b0))
* **batch:** retire and sweep reviews whose label holds . or _ ([e4c9a4e](https://github.com/secondshift-labs/gadfly/commit/e4c9a4e98ced472627ef373a38d17121c3abe8ac))
* **batch:** review untrusted prs by reading only ([ef6c0f2](https://github.com/secondshift-labs/gadfly/commit/ef6c0f2573a0ac7b87c14f53b2340c52258900f8))
* **batch:** untrust mise config again once the pr head is in place ([f4416d9](https://github.com/secondshift-labs/gadfly/commit/f4416d9f36fb8dd575fb334f7bac20e72b2d1fa2))
* **batch:** untrust mise config before an untrusted pr's tree arrives ([b0b41ba](https://github.com/secondshift-labs/gadfly/commit/b0b41ba458af3d966c317c944408e25bc24fc463))
* **kotlin:** leave team conventions to an overlay checklist ([fc9c6cd](https://github.com/secondshift-labs/gadfly/commit/fc9c6cd603ab26dcff4966de6dc305a3aceb45c0))
* point loupe install hints at the curl installer ([d236d34](https://github.com/secondshift-labs/gadfly/commit/d236d34437214193e3d407c7e05ccd80325f56b3))
* read repo standards at the base so a diff cannot rewrite its rules ([4c2b730](https://github.com/secondshift-labs/gadfly/commit/4c2b730b33a9d856b24dafdecdafb200d0ca9751))
* **route:** match workspace globs in linear time ([af9a9a1](https://github.com/secondshift-labs/gadfly/commit/af9a9a1c0f33c9d457e0c8fd4a414f9c0ae565f1))


### Performance Improvements

* **checklists:** pass checklist paths instead of reading their bodies ([807995c](https://github.com/secondshift-labs/gadfly/commit/807995ce2e5f4f23db96aabc008b43e9b11051b8))


### Reverts

* **checklists:** read checklist bodies in the skill again ([42498af](https://github.com/secondshift-labs/gadfly/commit/42498afa7a3054fa2613ecd66e7714d7d7b3874e))

## [3.3.0](https://github.com/eriksaulnier/gadfly/compare/v3.2.0...v3.3.0) (2026-11-12)


### Features

* **batch:** port stack-aware reviews, dispatcher nesting and overlay labels ([cf4c867](https://github.com/eriksaulnier/gadfly/commit/cf4c867f3ce75948bd3e93468f5b403d1dcbcea0))

## [3.2.0](https://github.com/eriksaulnier/gadfly/compare/v3.1.1...v3.2.0) (2026-11-09)


### Features

* **batch:** close finished review tabs and retire merged reviews ([f4e9939](https://github.com/eriksaulnier/gadfly/commit/f4e99393e5442e8f75d9127f5e33ed89692caadf))
* **batch:** port dotclaude's sweep tab close and loupe 0.12.0 floor ([5f9fc42](https://github.com/eriksaulnier/gadfly/commit/5f9fc428682b8985ffa2c87f59598a3d3e3e0553))

## [3.1.1](https://github.com/eriksaulnier/gadfly/compare/v3.1.0...v3.1.1) (2026-11-08)


### Bug Fixes

* **plugin:** name the claude code marketplace gadfly ([2aa1d7d](https://github.com/eriksaulnier/gadfly/commit/2aa1d7de21dd3c275a9579fbdd62d943a1f2fc9a))

## 3.1.0 (2026-11-06)

### Changed

- In Claude Code, local review runs its single reviewer on Sonnet when routing counts fewer than 700 meaningful lines. Larger changes, and runs where routing failed, keep Opus. Pi and Codex keep their configured reviewer. On the bench, small diffs scored +0.010 F1 over the baseline at about 40% less list cost per review ($1.76 against $2.91). The regression check passed: 0.3482 against a threshold of 0.3352, with no lost findings.
- The skills prescribe git forms that run without approval: `git log` replaces `git rev-list` in local Step 1, and `git ls-files --cached --ignored --exclude-standard` replaces `git check-ignore` in the blind-spot recon axis. In Claude Code, a denied Bash call MUST NOT end a review, and a denied overlay read records `overlay: not resolved`.
- Local review reads gadfly's own files with the Read tool.
- The bench export leaves out a run with an empty findings list, so the pass rule reports the arm INCOMPLETE for a person to check.

## 3.0.0 (2026-11-06)

The first release from the gadfly repository. It imports the gadfly skills, agents, and shared review material from dotclaude commit `68c6c35`, in a layout that ships one package to Claude Code, Pi, and Codex.

### Changed

- The skills read the shared method from `core/` by root-relative paths, not through symlinks.
- Lenses, checklists, and recon axes are slot files that the skills find by listing a folder. An overlay folder named by `GADFLY_OVERLAY` adds slot files for one setting.
- Agents are `gadfly:reviewer`, `gadfly:verifier`, and `gadfly:codebase-reviewer` in Claude Code, and `gadfly.<agent>` in Pi.
- `GADFLY_CLONE_ROOT` replaces `DOTCLAUDE_CLONE_ROOT`, `REVIEW_CLONE_ROOT`, and `REVIEW_BATCH_CLONE_ROOT`. Batch still reads `REVIEW_BATCH_CLONE_ROOT` for this release.
- The Codex runner moves to `harnesses/codex/review-agent.py`, takes `--root`, and accepts `--role codebase-reviewer`.

### Added

- Routing, report only. `core/scripts/route.py` proposes a review depth and a lens list from the changed files. Both diff-review skills copy its one-line result into Coverage. It does not change which reviewers run.
- Local review runs compression and selection before it presents findings, and lists what selection withdrew in a Withdrawn section. Both references now live in `core/references/`.
- Recon axes that fit both diff reviews now run in both. That includes build output, cross-repo dependency, deploy tree, rendered artifact, setup runbook, toolchain pin, and the seven axes that were local-only.
- Selection keeps any finding that breaks a written rule, and a withdrawal reason MUST be one of a fixed list of no-effect kinds.
- The bench takes `BENCH_ARMS`, `BENCH_MODEL`, `BENCH_PROMPT`, and `BENCH_WORKERS`, and `--print-candidate-id`.

### Behavior changes

- Quoted brief material keeps its line breaks, and "execution unavailable" is not incomplete coverage.
- The core Kotlin checklist no longer carries one team's conventions. They belong in that team's overlay.
- With no overlay set, a review runs no design-system grounding step and no retrospective.
- Batch's pre-launch gate no longer quotes a usage command, and batch finds `pr-queue` only through `PR_QUEUE_BIN`.
- The search-blind-spots recon axis runs `git check-ignore --no-index`, so it now reports a tracked file under an ignore rule.
- In Claude Code, the local orchestrator writes git as one plain command per Bash call, and it presents nothing before its single reviewer reports.
