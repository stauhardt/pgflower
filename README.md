# pgflower

> **Visual TUI for PostgreSQL backup & restore.** Connect to any PostgreSQL
> server — local, remote URI, or through an SSH tunnel — browse its databases
> in a pgAdmin-style navigation tree, and run guided backups and restores
> without memorizing `pg_dump` / `pg_restore` flags.
>
> A redesigned fork of [pgflow](https://github.com/ander0code/pgflow) by
> [ander0code](https://github.com/ander0code). One Go binary, Bubble Tea UI,
> macOS · Linux · Windows.

```
 pgflower  ·  local ✓  ·  prod ·  ·  tunneled ○  ·  2 backup(s)  ·  17:40:53
╭─ Navigation ─────────────────╮╭─ Details ────────────────────────────────────────╮
│ ▾ Servers                    ││ local                                            │
│   ▾ ✓ local  localhost:5432  ││                                                  │
│       shopdb                 ││ Host       localhost                             │
│       blog                   ││ Port       5432                                  │
│   ▸ · prod  db.example.com   ││ Status     ✓ reachable — PostgreSQL 16.2        │
│ ▾ Backups                    ││                                                  │
│   ▾ shop (2)                 ││ Actions                                          │
│       ✓ shopdb_2026….dump    ││ enter   Show databases                           │
│       ✗ shopdb_2026….dump    ││ t       Test connection                          │
╰──────────────────────────────╯╰──────────────────────────────────────────────────╯
 ↑↓ navigate · enter open · w wizard · b backup · r restore · ? help · q quit
```

## Provenance & credits

**pgflower is a fork of [pgflow](https://github.com/ander0code/pgflow) by
[ander0code](https://github.com/ander0code)** (MIT licensed) — the original
concept, code base and TUI design are his.

This fork was **reworked and significantly enhanced with the help of AI
coding agents** (Mistral Vibe, with sub-agents), under the direction and
design decisions of the fork's owner (@stauhardt): the server-centric model,
the navigation tree, the guided wizard, the JSON configuration, the theme
engine and the full English translation were created in human–AI
collaboration. All changes remain under the same MIT license.

## What changed vs. pgflow

- **Pure American English** — all UI labels, error messages, comments and docs
  (the original mixed Spanish and English).
- **Server-centric model** — any number of named servers (local, remote URI,
  SSH tunnel) instead of a fixed local+production pair.
- **pgAdmin-style navigation tree** (left) with a details pane (right).
- **Guided wizard** for new users: server → database → operation → options,
  with man-page explanations for every option and sensible defaults.
- **File-manager-style browser** for choosing dump files and output directories.
- **Configurable theme** — every UI color (and its role) is set in the config file.
- **JSON configuration** (`~/.pgflower.json`) replacing the shell-style conf.

## Features

- **Navigation tree**: Servers → Databases, and Backups → folders → dump files,
  with live health badges (✓ reachable, ✗ error, ○ tunnel closed).
- **Guided wizard** (`w`): pick a server (saved, local default, or enter a
  `postgres://` URI), pick a database with arrow keys, choose backup or
  restore, review options with explanations, confirm, and watch the live log.
- **Backup options** (from the `pg_dump` man page): output directory and file
  name (with per-database naming templates), compression level, schema-only,
  data-only, no-owner, no-privileges.
- **Restore options** (from the `pg_restore` man page): dump file, target
  database (existing, new, or drop & recreate), clean, if-exists,
  single-transaction (default on), exit-on-error, no-owner (default on),
  no-privileges (default on), parallel jobs.
- **Safe restores**: `--single-transaction` by default (all or nothing);
  drop & recreate is shown as a red, irreversible warning.
- **Integrity at a glance**: every dump is verified with `pg_restore --list`;
  corrupt dumps are marked ✗.
- **SSH tunnels on demand**: servers with an `ssh_alias` open their tunnel
  (via a `~/.ssh/config` alias with `LocalForward`) only when needed.
- **Human-readable errors**: connection, permission, disk and encoding
  failures are translated into actionable messages (e.g. suggesting
  `GRANT pg_read_all_data TO <role>;`).
- **CLI mode**: `pgflower --list [--json]` for scripting.

## Requirements

- Go 1.25+ (only to build from source).
- On `PATH`: `psql`, `pg_dump`, `pg_restore` (PostgreSQL client tools) and
  `ssh` (OpenSSH client; built into Windows 10 1809+).

| OS | Install tools |
|---|---|
| macOS | `brew install go postgresql` |
| Debian/Ubuntu | `sudo apt install golang postgresql-client openssh-client` |
| Fedora/RHEL | `sudo dnf install golang postgresql openssh-clients` |
| Windows | [postgresql.org/download/windows](https://www.postgresql.org/download/windows/) |

## Build & run

```sh
git clone https://github.com/stauhardt/pgflower.git
cd pgflower
go build -o pgflower .     # or: make build
./pgflower                 # needs a real TTY
```

```sh
pgflower                 # open the TUI
pgflower --list          # list backups (text)
pgflower --list --json   # list backups (JSON, for pipes/jq)
pgflower --version
pgflower --help
```

`make install` / `install.ps1` install the binary to `~/.local/bin` /
`%LOCALAPPDATA%\pgflower`. `make build-all` cross-compiles all six
OS/architecture targets into `dist/`.

## Configuration

Everything lives in **`~/.pgflower.json`** (created on first save, mode 0600 —
it can contain passwords). See [`pgflower.json.example`](pgflower.json.example)
for a commented starting point. A missing file yields built-in defaults
(one `local` server, `~/pgflower-backups`, default theme); a corrupt file is
moved aside to a `.corrupt.*` file instead of being overwritten.

```json
{
  "servers": [
    { "name": "local", "host": "localhost", "port": "5432", "user": "postgres", "password": "" },
    { "name": "remote-direct", "uri": "postgres://user:password@db.example.com:5432/mydb" },
    { "name": "remote-via-tunnel", "ssh_alias": "my-server-db", "host": "localhost", "port": "5433", "user": "postgres" }
  ],
  "backup_dir": "~/pgflower-backups",
  "theme": { "primary": "#7D56F4", "accent": "#04B575", "warning": "#F9E2AF", "error": "#F38BA8",
             "subtle": "#6C7086", "text": "#CDD6F4", "panel": "#181825", "border": "#313244", "cyan": "#89DCEB" }
}
```

- **Servers**: defined either by a libpq `uri` or by `host`/`port`/`user`/
  `password` fields (empty fields default to `localhost:5432`, user
  `postgres`). With `ssh_alias`, the connection goes through an SSH tunnel
  opened with that `~/.ssh/config` alias (which must carry its own
  `LocalForward`); `host`/`port` then describe the tunnel's local end.
  Passwords may also come from `~/.pgpass` (leave `password` empty).
- **backup_dir**: where dump files are stored (subfolders group dumps;
  `logs/` holds per-operation logs). `~` is expanded.
- **theme**: one color per role — `primary` (selection/brand), `accent`
  (OK status, titles), `warning`, `error`, `subtle` (labels/hints), `text`,
  `panel` (bar backgrounds), `border`, `cyan` (values/sizes). Empty fields
  fall back to the defaults above.

> **Font family and font size are not app settings.** A terminal UI cannot
> change its own font — that belongs to your terminal emulator (Windows
> Terminal, iTerm2, GNOME Terminal, …). The layout adapts to any terminal
> size and font.

Dump file names use per-database templates stored in
`~/.pgflower-naming.json` (tokens `{db} {date} {time} {datetime} {seq}`;
`{seq}` auto-increments after each successful backup). Edit them in the
wizard's options form.

## Usage

### Keys in the tree view

| Key | Action |
|---|---|
| `↑` `↓` / `j` `k` | navigate · `g`/`G` first/last |
| `enter` / `space` | expand/collapse · choose operation (database) · restore (dump) |
| `←` `h` / `→` `l` | collapse or jump to parent / expand |
| `w` | guided wizard (server → database → operation → options) |
| `b` / `r` | backup / restore for the selected node |
| `v` / `d` | verify / delete the selected dump |
| `t` / `o` | test connection / open-close SSH tunnel (server) |
| `a` | add a server (URI or `host[:port]`) |
| `^r` / `R` | refresh · `?` help · `q` quit |

### Wizard keys

`↑`/`↓` select · `enter` confirm/edit/toggle · `←` back · `esc` cancel ·
in the options form `←`/`→` cycle enum values and `s` continues to the
confirmation · in the file browser `enter` opens/selects, `space` chooses
the current directory, `←`/`backspace` goes to the parent.

### Production role permissions

`pg_dump` reads **all** tables, so the backup role needs full read access —
otherwise the backup fails with `permission denied for table …`:

```sql
-- PostgreSQL 14+
GRANT pg_read_all_data TO your_role;
```

## Architecture

```
main.go                 CLI flags + tea.NewProgram(..., WithAltScreen())
internal/config         ~/.pgflower.json: servers, backup_dir, theme; URI parsing
internal/pg             psql/pg_dump/pg_restore wrappers, streaming, verify,
                        option structs, English error translation, allowlists
internal/tunnel         SSH tunnel subprocess (IsUp/Ensure/Close/IsOpen)
internal/backups        scans backup_dir into folders + dumps (symlink-safe)
internal/naming         dump file name templates (~/.pgflower-naming.json)
internal/tui            Bubble Tea app: model, render, styles (theme), commands,
                        messages, file browser, options form
```

Dependency rules (no cycles): `tui → {config, pg, tunnel, backups, naming}` ·
`backups → pg` · `pg → config` · `naming → (std)` · `tunnel → (std)`.

## Development

```sh
go build ./...        # build
go vet ./...          # vet
gofmt -l .            # must be empty
go test ./...         # tests (CI adds -race)
go run honnef.co/go/tools/cmd/staticcheck@latest ./...   # must be clean
go test ./internal/tui/ -run TestSnapshot -v             # inspect rendering without a TTY
```

## License

MIT — see [LICENSE](LICENSE). Original project:
[ander0code/pgflow](https://github.com/ander0code/pgflow) (MIT).
