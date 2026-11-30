# SSBak - sspak database/asset backup & restore tool for Silverstripe

[![Go Report Card](https://goreportcard.com/badge/github.com/axllent/ssbak)](https://goreportcard.com/report/github.com/axllent/ssbak)
![Build status](https://github.com/axllent/ssbak/actions/workflows/build-release.yml/badge.svg)
![CodeQL](https://github.com/axllent/ssbak/actions/workflows/codeql-analysis.yml/badge.svg)

**SSBak** is a backup & restore tool for [Silverstripe](https://www.silverstripe.org) websites, written in Go. It backs up the assets and database, and is heavily based on (and largely compatible with) [SSPak](https://github.com/silverstripe/sspak). Unlike SSPak however, it does not require PHP, MySQL client, tar, gzip etc to be installed as this is all handled directly within SSBak.

It currently supports Silverstripe 3, 4, 5 & 6.

### Why rewrite SSPak?

SSBak was written to solve the backup/restore size limitations of the original SSPak utility, and can largely work as a drop-in replacement for SSPak (see [features](#features) and [limitations](#limitations)). SSPak has a nasty file size limitation due to undocumented PharData limits (see [1](https://github.com/silverstripe/sspak/issues/53), [2](https://github.com/silverstripe/sspak/issues/29) and [3](https://github.com/silverstripe/sspak/pull/52)). I have personally experienced these issues with SSPak and archives over 4GB, which resulted in partial asset backups with no warnings or errors at the time of backup.

**SSBak does not have these file size limitations**.

More recently I experienced issues of SSPak saving empty databases due to issues such as `mysqldump: unknown variable 'column-statistics=0'` or client/server mismatched versions of MySQL and MariaDB. SSBak does not have these issues as it reads and writes directly to the MySQL database.

## Features

SSBak is a self-contained static binary written in Go, and does not use third-party utilities such as the MySQL client, tar, gzip or even PHP. It is fast, memory efficient, and provides the following features:

- Compatible with the standard `*.sspak` file format (non-executable tar files).
- Create and restore database and/or assets regardless of size.
- Optional custom assets directory for save & load (`--assets-dir`, see [custom assets directory](#custom-assets-directory)).
- Optionally create or restore without resampled images (`--ignore-resampled`). Note: this skips most common image manipulations except for `ResizedImages` which are usually generated for HTMLText and cannot be regenerated "on the fly".
- Optional zstd compression (rather than gzip) for faster compression/decompression speeds and better compression ratios (`-z` or `--zstd`). Note: this is not compatible with the legacy SSPak utility and will requires SSBak >= 1.3.0 to extract.
- SSBak does not use PHP at all (see [limitations](#limitations)).
- SSBak does not use `mysqldump` or `mysql` command-line utilities, functionality is built in.
- Multi-platform static binaries (Linux, macOS and Windows).
- Checks temporary and output locations have sufficient storage space **before** doing operations (Linux / Mac only).
- Optional verbose output to see what it is doing.
- Shell completion (see `ssbak completion -h`).
- Built in version check & self-updater

## Usage

```
SSBak - sspak database/asset backup & restore tool for Silverstripe.

Support/Documentation
  https://github.com/axllent/ssbak

Usage:
  ssbak [command]

Available Commands:
  extract      Extract .sspak backup
  load         Restore database and/or assets from .sspak backup
  save         Create .sspak backup of database and/or assets
  saveexisting Create .sspak backup from existing database SQL dump and/or assets
  version      Display the app version & update information

Flags:
  -h, --help   help for ssbak

Use "ssbak [command] --help" for more information about a command.
```

## Installation & requirements

Download a suitable binary for your architecture (see [releases](https://github.com/axllent/ssbak/releases/latest)), extract it, make it executable, and place it in your $PATH. You can optionally rename "ssbak" to "sspak" to use as a drop-in replacement for SSPak (see [limitations](#limitations)).

If you need to programmatically install ssbak (amd64) to `/usr/local/bin/ssbak` you could:

```bash
curl -sL https://github.com/axllent/ssbak/releases/latest/download/ssbak_linux_amd64.tar.gz | sudo tar -zx -C /usr/local/bin/ ssbak
```

To install & compile SSBak from source: `go install github.com/axllent/ssbak@latest` (Go required).

## Supported databases

SSBak aims to make snapshots portable between MySQL and MariaDB and between
versions, so a `.sspak` saved from one server can be restored to another.

The test suite (see the GitHub Actions workflow) runs against MySQL 8.4 and 9.7
and MariaDB 10.11, 11.4, 11.8 and 12.3, including saving on each of these and
restoring on each of the others. Other versions may work but are not tested.

## Environment settings

SSBak automatically tries to parse either a `.env` or a `_ss_environment.php` in your webroot to detect the database settings. You can however export (or override) any of the following values by exporting them first in your shell:

- `SS_DATABASE_SERVER` **(required)**
- `SS_DATABASE_NAME` **(required)** (supports `SS_DATABASE_PREFIX`, `SS_DATABASE_SUFFIX` & `SS_DATABASE_CHOOSE_NAME`)
- `SS_DATABASE_USERNAME` **(required)**
- `SS_DATABASE_PASSWORD`
- `SS_DATABASE_PORT`
- `SS_DATABASE_CLASS` (currently only MySQL supported & defaults to MySQL if unspecified)

By default SSBak uses your system temporary directory (eg: `/tmp/` on Linux/Mac) to save and load the temporary files from your .sspak archive. You can override this path by setting the `TMPDIR` in your command:

```
TMPDIR="/drive/with/more/space" ssbak save . website.sspak
```

## Custom assets directory

By default `ssbak save` looks for `assets` (or `public/assets`) in your webroot, and `ssbak load` restores to `public/assets` if a `public` directory exists, otherwise `assets`. If your assets live elsewhere, for example a shared directory that is symlinked or mounted into the site, use `--assets-dir` with both `save` and `load`. The path is relative to the webroot unless it is absolute:

```
ssbak save . website.sspak --assets-dir /path/to/shared/assets
ssbak load website.sspak . --assets-dir /path/to/shared/assets
```

## Limitations

Although SSBak is designed as a drop-in replacement for SSPak, there are a few differences:

- SSBak currently only supports MySQL/MariaDB databases.
- SSBak does not translate SQL between database engines. A snapshot is restored with the table definitions the source server produced, so a difference in what the two servers accept can stop a restore. The most common is the default collation of a table (for example MySQL's `utf8mb4_0900_ai_ci` is not available on older MariaDB), so tables should use an explicit collation, as Silverstripe 6 does by default.
- Triggers, stored routines and events are not included in a snapshot. `ssbak save` prints a warning if the database has any.
- SSBak is written in Go which does not have any PHP-parsing capabilities (it uses regular expressions to extract the config). For all database dump & restore operations it requires either a `.env` or a `_ss_environment.php` file containing `SS_DATABASE_SERVER`, `SS_DATABASE_USERNAME`, `SS_DATABASE_PASSWORD` & `SS_DATABASE_NAME` in the **root** or parent directory of your website folder. You can however also export the required variables (see [Environment settings](#environment-settings)).
- It does not support remote ssh storage, `git-remote` / `install`, or CSV import/export features from SSPak.

## Issues & vulnerabilities

Issues and vulnerabilities should be reported via the [Github issues tracker](https://github.com/axllent/ssbak/issues).

## Contributing

Code contributions should be supplied in the form of a pull request, and forked from the `develop` branch.
