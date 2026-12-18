<div align="center">
  <a href="https://github.com/yudhasubki/rollingthunder">
    <img src="build/appicon.png" width="108" alt="Rolling Thunder logo" />
  </a>

  <h1>Rolling Thunder</h1>

  <p>
    <strong>Native desktop database studio for PostgreSQL, MySQL/MariaDB, SQLite, Oracle, SQL Server, Redis/Valkey, MongoDB, and DynamoDB.</strong><br />
    Built with Go, Wails 3, Svelte 5, and Monaco Editor. Free, open-source, no Electron overhead.
  </p>

  <p>
    <a href="https://github.com/yudhasubki/rollingthunder/releases/latest">
      <img src="https://img.shields.io/github/v/release/yudhasubki/rollingthunder?style=flat-square&color=2563eb" alt="Latest release" />
    </a>
    <a href="https://github.com/yudhasubki/rollingthunder/actions/workflows/ci.yml">
      <img src="https://img.shields.io/github/actions/workflow/status/yudhasubki/rollingthunder/ci.yml?branch=main&style=flat-square&label=CI" alt="CI status" />
    </a>
    <a href="https://github.com/yudhasubki/rollingthunder/blob/main/LICENSE">
      <img src="https://img.shields.io/github/license/yudhasubki/rollingthunder?style=flat-square" alt="GPL-3.0 license" />
    </a>
    <img src="https://img.shields.io/badge/platform-Linux%20%7C%20macOS%20%7C%20Windows-475569?style=flat-square" alt="Supported platforms: Linux, macOS, Windows" />
  </p>

  <p>
    <a href="#quick-install">Quick Install</a> ·
    <a href="#highlights">Highlights</a> ·
    <a href="#database-support">Database Support</a> ·
    <a href="#build-from-source">Build from Source</a> ·
    <a href="#security-and-releases">Security</a>
  </p>
</div>

<p align="center">
  <img
    src="docs/assets/screenshots/workspace-structure.png"
    width="100%"
    alt="Rolling Thunder workspace showing a PostgreSQL table structure, columns, keys, relations, and indexes"
  />
  <br />
  <sub>Inspect tables, native types, keys, relations, indexes, and live data in one desktop workspace.</sub>
</p>

## Quick install

Install the latest verified GitHub Release in one command. Every installer downloads `SHA256SUMS` from the release and verifies the checksum before touching your system.

**Linux / macOS (bash)**

```bash
curl -fsSL https://raw.githubusercontent.com/yudhasubki/rollingthunder/main/scripts/install.sh | bash
```

**Windows (PowerShell)**

```powershell
irm https://raw.githubusercontent.com/yudhasubki/rollingthunder/main/scripts/install.ps1 | iex
```

**Windows (Command Prompt)**

```cmd
curl -fsSL https://raw.githubusercontent.com/yudhasubki/rollingthunder/main/scripts/install.cmd -o install.cmd && install.cmd && del install.cmd
```

To pin a specific tag, set `ROLLINGTHUNDER_VERSION=v0.5.0` before running the script. Prefer manual downloads? Grab binaries and `SHA256SUMS` directly from [GitHub Releases](https://github.com/yudhasubki/rollingthunder/releases).

> [!NOTE]
> Rolling Thunder is under active development. Keep independent backups before running structural changes or destructive operations on production databases.

## Highlights

| Area | What you get |
| --- | --- |
| **Unified desktop shell** | Single Go + Wails 3 binary using your OS WebView (WebKitGTK, WKWebView, WebView2) with a DBFlux-inspired Activity Rail, collapsible Connections tree (`Ctrl+B`), Command Palette (`Ctrl+K`), Alabaster Light & Deep Obsidian Dark themes, and 1-click SHA-256 verified self-updates. |
| **Connections, SSH & TLS** | 4-tab connection editor with live `Test` verification (engine, version, latency), creatable folder combobox, tag chips, `~/.ssh/config` import, quick `DATABASE_URL` paste import, strict `known_hosts` / pinned SHA-256 verification, and TLS/mTLS per engine. |
| **Safe credential storage** | Secrets stay out of profile JSON. Stored in macOS Keychain, Windows Credential Manager, Linux Secret Service, or an encrypted local AES-256-GCM vault fallback on headless Linux/WSL2. |
| **Production guardrails** | Environment tags (Development, Staging, Production), Production defaults to read-only, reviewed SQL previews for DDL, and explicit confirmation on `UPDATE`/`DELETE` without `WHERE`. |
| **Multi-engine studio & monitor** | Schema-aware Monaco SQL editor (autocomplete, variables, formatting, linting, `EXPLAIN`, transactions, inline charts), plus full Redis/Valkey Studio (typed key inspector, Pub/Sub, Slowlog, Clients), MongoDB, DynamoDB, and live Server Monitor telemetry charts across all 8 engines. |
| **Table & object explorer** | Paginated data grid with typed filters, Shift-click multi-column sorting, staged row edits, SQL `INSERT`/`IN (...)`/Markdown/TSV clipboard copy, Pretty JSON row inspector, dependency graph, and interactive ER schema diagrams. |
| **AI MCP & governance** | Built-in headless `rollingthunder mcp` stdio server for Claude Code, Cursor, Antigravity, and Windsurf with active context switching (`use_connection` / `get_active_context`), 1-click Policy Presets, trusted-client management, human-in-the-loop write approvals in the GUI, and a local SQLite audit trail. |
| **Admin & portability** | Cross-connection schema diff/sync, row-level data sync, engine-native backup/restore, user/role/grant inspection, live session/activity monitor, and streaming CSV/JSON/`INSERT` export. |

<p align="center">
  <img
    src="docs/assets/screenshots/schema-diagram.png"
    width="100%"
    alt="Rolling Thunder interactive schema diagram showing tables and foreign-key relationships"
  />
  <br />
  <sub>Navigate tables and foreign-key relationships in the interactive schema diagram.</sub>
</p>

## Database support

| Engine | Status | Object explorer | Admin & maintenance | CI matrix |
| --- | --- | --- | --- | --- |
| **PostgreSQL** | Available | Schemas, tables, views, MVs, routines, triggers, sequences, types, extensions | Schema/data sync, `pg_dump`/`pg_restore`, roles & grants, activity monitor | 14–18 with TLS/mTLS |
| **MySQL / MariaDB** | Available | Databases, tables, views, routines, triggers | Schema/data sync, native SQL dump/restore, users & grants, activity monitor | MySQL 8.0/8.4/9.7; MariaDB 10.11–12.3 + TLS/mTLS |
| **SQLite** | Available | Attached DBs, tables, views, triggers | Schema/data sync, built-in online backup/restore | Pure-Go bundled driver |
| **Oracle Database Free** | Available | Schemas, tables, views, MVs, routines, triggers, dependencies | Schema/data sync, Data Pump (`.dmp`), users & grants, activity monitor | 23.x required PR gate + weekly extended |
| **SQL Server** | Available | Schemas, tables, views, routines, triggers, sequences, dependencies | Schema/data sync, native `.bak` backup/restore, security, activity monitor | 2022 TLS + 2025 TDS 8.0 Strict |
| **Redis / Valkey** | Available | Logical DBs (`db0`..`db15`), smart keyspace prefix browser, typed inspector (String/Hash/List/Set/ZSet/Stream) | CLI console, Pub/Sub workbench, Slowlog, live telemetry charts, CSV/JSON export, TLS & SSH tunnel | In-process RESP2 driver test suite |
| **MongoDB** | Available | Databases, collections with document counts, sampled BSON schema & index inspection | MongoDB console (`find`, `aggregate`, `countDocuments`, JSON commands), CSV/JSON export, TLS & SSH tunnel | Unit & command parser test suite |
| **DynamoDB** | Available | AWS Regions, tables with PK/SK & item counts, GSI/LSI inspection, LocalStack/DynamoDB Local support | PartiQL console (`ExecuteStatement`), item browsing/editing, CSV/JSON export, AWS credential chain | In-process mock AWS JSON-1.0 test suite |

## Full feature reference & known limitations

<details>
<summary><strong>Detailed capabilities across connections, workspace, SQL editor, export, and admin tools</strong></summary>

### Connections & security
- Organize saved profiles with folders, tags, and search; keep multiple sessions open simultaneously and switch without losing tab state.
- Classify profiles as Unclassified, Development, Staging, or Production with semantic status indicators; Production profiles default to read-only.
- Configure TLS modes for PostgreSQL, MySQL/MariaDB, Oracle, and SQL Server (including certificate- and hostname-verified TDS 8.0 Strict on compatible SQL Server 2022+ platforms; SQL Server 2025 is the Linux live fixture) plus client-certificate settings where supported.
- Connect to Oracle directly or via an explicitly selected `tnsnames.ora` alias, with `ewallet.p12` or `cwallet.sso` Wallet directories for TCPS (`require` or `verify-full`).
- Authenticate to SQL Server with SQL login, Windows Integrated auth, Microsoft Entra Default, Entra username/password, service principal, managed identity, or Azure CLI session.
- Route direct endpoints through an SSH tunnel using SSH agent, private key, or password, with strict `known_hosts` or pinned SHA-256 fingerprint verification.
- Cancel connection attempts, enforce a 15-second timeout, inspect live health/latency, and reconnect without dropping the previous healthy driver on failure.

### Workspace & data grid
- Explore schemas, tables, views, materialized views, routines, triggers, sequences, types, constraints, indexes, extensions, and object dependency graphs.
- Inspect columns, primary/foreign keys, relationships, indexes, and DDL; jump directly to referenced tables from Structure.
- Browse paginated table data with typed parameterized filters, single-column or Shift-click multi-column server-side sorting, resizable sticky columns, and explicit `NULL`/boolean/JSON/date/binary rendering.
- Inspect rows in a searchable detail drawer, copy fields or formatted JSON, stage inserts/updates/deletes before committing, and edit schema/indexes/constraints via reviewed SQL previews.
- Restore each saved profile's own query workspace without mixing tabs across active connections.

### SQL editor & data export
- Execute full scripts, selections, or the statement under the cursor with live elapsed time and cancellation.
- Persist query tabs, save/tag named queries, keep history, and open/save `.sql` files natively.
- Run multi-statement batches with independent result grids, paginate results in 100-row pages (1,000-row interactive cap with truncation notice), and visualize results as bar, line, or scatter charts.
- Start explicit per-tab transactions (commit/rollback from toolbar) while blocking stray raw transaction statements on pooled auto-commit connections.
- Import CSV or JSON into existing or newly reviewed tables.
- Stream all-filtered table rows, current pages, checked rows, or loaded query results to CSV (custom delimiter, `NULL` label, UTF-8/UTF-8 BOM/UTF-16 LE), JSON (pretty or compact, ISO 8601 dates, `base64:` binaries), or driver-owned multi-value `INSERT` SQL with live progress and safe cancellation.

### Database tools
- Compare two active connections of the same engine for schema drift or row-level data diffs (up to 10,000 rows per side) and apply only fingerprinted, reviewed plans.
- Run online SQLite backups, `pg_dump`/`pg_restore` (using temporary `0600` password files, never CLI arguments or child env vars), MySQL/MariaDB native dumps, Oracle DBMS_DATAPUMP `.dmp` transfers, and SQL Server `.bak` backups with checksum-verified restore previews.
- Inspect and preview user/role/grant changes and monitor active sessions, waits, blockers, and running SQL.

</details>

<details>
<summary><strong>Known limitations and platform notes</strong></summary>

- **Backup CLI tools:** PostgreSQL backup/restore requires `pg_dump` and `pg_restore` in `PATH`; MySQL/MariaDB requires `mysqldump`/`mariadb-dump` and `mysql`/`mariadb`.
- **SQLite scope:** Role management and the activity monitor do not apply to SQLite; protect SQLite files with OS file permissions.
- **Oracle scope:** Stable support targets Oracle Database Free 23.x (pinned full 23.26 image). Data Pump requires the full image (not `-lite`), Data Pump privileges, and `READ`/`WRITE` on a visible Oracle `DIRECTORY`. TNS parsing intentionally skips `IFILE` includes. TNS/Wallet profiles cannot be combined with the built-in SSH tunnel. Oracle `INSERT` export rejects inline `RAW` values over 2,000 bytes (use CSV/JSON).
- **SQL Server scope:** Native `.bak` backup/restore operates on a server-visible path (Azure `BACKUP TO URL` is not supported yet). Windows Integrated auth is Windows-only and cannot be combined with the SSH tunnel. Activity monitor supports `KILL` for terminating sessions; cancel Rolling Thunder queries from their query tabs.
- **Data & schema sync:** Schema sync automates table, column, and index changes and flags complex constraint drift for manual review. Data sync caps comparisons at 10,000 rows per side and blocks applying truncated diffs.
- **SSH host verification:** Rolling Thunder never silently trusts unknown hosts on first use; add the host to `known_hosts` or pin its SHA-256 fingerprint.
- **Linux / macOS / Windows packaging:** Linux packages target WebKitGTK 4.1 (`libgtk-3`, `libwebkit2gtk-4.1`). macOS archives are currently unsigned/unnotarized and may require Gatekeeper approval on first launch. Windows and Linux signatures are attached when repository signing secrets are configured.

</details>

## Tech stack

- **Desktop runtime:** Wails 3 (`v3.1.0`)
- **Backend:** Go 1.26+, `pgx`, `sqlx`, `go-sql-driver/mysql`, `modernc.org/sqlite`, `go-ora`, `go-mssqldb`, `go-redis/v9`, `mongo-driver/v2`, `aws-sdk-go-v2/service/dynamodb`
- **Frontend:** Svelte 5, TypeScript, Tailwind CSS, Melt UI, Monaco Editor

## Build from source

### Prerequisites

- Go 1.26 or newer
- Node.js 22 and npm
- Wails 3 CLI: `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`
- On Linux: `pkg-config`, `libgtk-3-dev`, `libwebkit2gtk-4.1-dev`

### Run locally

```bash
git clone https://github.com/yudhasubki/rollingthunder.git
cd rollingthunder

cd frontend && npm install && cd ..
wails3 dev
```

### Production binary

```bash
cd frontend && npm run build && cd ..
# Linux (GTK3):
go build -tags gtk3,production -trimpath -o build/bin/rollingthunder .
# macOS / Windows:
go build -tags production -trimpath -o build/bin/rollingthunder .
```

### Local checks

```bash
go test -tags gtk3 ./...
go test -race ./internal/db ./internal/diagnostics ./pkg/database/...
go vet -tags gtk3 ./...

cd frontend
npm test
npm run lint
npm run build
```

See [docs/TESTING.md](docs/TESTING.md) for live database integration tests and the full release verification matrix.

## Security and releases

Every release publishes `SHA256SUMS` and GitHub/Sigstore provenance attestations alongside prebuilt archives (`linux_amd64.tar.gz`, `darwin_arm64.zip`, `darwin_amd64.zip`, `windows_amd64_installer.exe`).

- [Security policy](SECURITY.md)
- [Privacy and local diagnostics](docs/PRIVACY.md)
- [Storage and migration policy](docs/MIGRATIONS.md)
- [Accessibility audit](docs/ACCESSIBILITY.md)
- [Release packaging and verification](docs/RELEASING.md)
- [Roadmap](ROADMAP.md)

## Contributing

Issues and focused pull requests are welcome. When reporting a database-specific bug, include the engine version, expected behavior, and reproduction steps. Maintainer conventions live in [AGENTS.md](AGENTS.md).

## License

Licensed under the [GNU General Public License v3.0 or later](LICENSE).
