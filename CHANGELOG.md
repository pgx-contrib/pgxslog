# Changelog

## 0.1.0 (2026-12-29)


### ⚠ BREAKING CHANGES

* the error attribute is a group, for every error, and has no message for a PostgreSQL one. ConvertAttr converts "err" the same way.

### Features

* add comprehensive test suite, ci/cd, and dev environment ([5c7f0c4](https://github.com/pgx-contrib/pgxslog/commit/5c7f0c44083a855d8facb5c8c8f701c7d4457c9a))
* add Config with With* flags and Filters ([#84](https://github.com/pgx-contrib/pgxslog/issues/84)) ([cb3c089](https://github.com/pgx-contrib/pgxslog/commit/cb3c089797305d8aa16aa3b3c74b72d632d85aa4))
* add WithErrorAttr to control how an error is logged ([737096f](https://github.com/pgx-contrib/pgxslog/commit/737096fda84c40692e7eee2ff426aa53cf6bf4ae))
* **ci:** read the ralch Nix cache ([#68](https://github.com/pgx-contrib/pgxslog/issues/68)) ([16129e7](https://github.com/pgx-contrib/pgxslog/commit/16129e79a85f176699c8a923a383e86b6a2e3e4f))
* include query args only when debug is enabled ([7925735](https://github.com/pgx-contrib/pgxslog/commit/79257356516ff1ae3de077aa04e0b514aac85869))
* log an error as a group, without PostgreSQL's message ([#92](https://github.com/pgx-contrib/pgxslog/issues/92)) ([6953b4b](https://github.com/pgx-contrib/pgxslog/commit/6953b4b67b3d4276569b7252d99bee1a15ef556a))
* **logger:** add ContextKey and LoggerKey for context handling ([b7ec761](https://github.com/pgx-contrib/pgxslog/commit/b7ec761369e4f003a927cc9328c320951d1478d3))
* switch to functional With* options API ([#86](https://github.com/pgx-contrib/pgxslog/issues/86)) ([54ae77c](https://github.com/pgx-contrib/pgxslog/commit/54ae77c80062d4253a8be5641599489b331891eb))


### Bug Fixes

* address audit tech debt and CI hygiene ([#87](https://github.com/pgx-contrib/pgxslog/issues/87)) ([6929706](https://github.com/pgx-contrib/pgxslog/commit/6929706ff16f57b79ff8aae750702ace3ae8afcc))
* check for non-nil ContextKey before retrieving logger from context ([b7c2a0b](https://github.com/pgx-contrib/pgxslog/commit/b7c2a0b3e13d47af48da37f76a0343fcbfbb5e22))
* **ci:** merge with the App token so main gets its CI run ([#67](https://github.com/pgx-contrib/pgxslog/issues/67)) ([c1720ef](https://github.com/pgx-contrib/pgxslog/commit/c1720efbeb6ceedb40901f846fee8724e256f745))
* **github:** correct action versions in update.yml ([ef7fd26](https://github.com/pgx-contrib/pgxslog/commit/ef7fd2687a6e42d4aa24402bf8804b8dae6961fd))
* handle acronyms correctly in ConvertAttr (SQL → sql, SQLQuery → sql_query) ([522b836](https://github.com/pgx-contrib/pgxslog/commit/522b8369f5d49d27592b5cefac3981c5d4b80a35))
* map pgx time to duration and err to error ([#85](https://github.com/pgx-contrib/pgxslog/issues/85)) ([c1aee2c](https://github.com/pgx-contrib/pgxslog/commit/c1aee2c46495fb7f48251bbac2a4ba3ad7ca519e))
