# AGENTS.md — pgflower

Guide for an agent (human or AI) to understand and modify this repo quickly.
Read it before touching code.

## What it is

`pgflower` is a **Go TUI** (terminal UI) for **PostgreSQL backup & restore**,
built with **Bubble Tea** (`charmbracelet/bubbletea` + `bubbles` + `lipgloss`).
One binary, no runtime, cross-platform (macOS · Linux · Windows). It is a
redesigned fork of `ander0code/pgflow`: server-centric model, pgAdmin-style
navigation tree, guided wizard, themeable colors, pure American English.

Module: `github.com/stauhardt/pgflower` · Go 1.25 · binary: `pgflower`.

Provenance: fork of `ander0code/pgflow`, reworked and enhanced with the help
of AI coding agents under the direction of the fork's owner — see README →
"Provenance & credits".

## Mental model (the flow)

```
   ANY SERVER                .dump FILE                  ANY SERVER
 (local / URI / SSH)  ──backup──▶  (on disk)  ──restore──▶  (existing/new/replace)
```

- The **left pane** is a navigation tree: `Servers → server → databases` and
  `Backups → folder → dump files`. The **right pane** shows details and
  contextual actions for the selected node.
- **`w` wizard** (guided): server → database → operation (backup/restore) →
  options (each with a man-page explanation and defaults) → confirm → run
  with live log. `b`/`r` on a tree node jump into the same wizard prefilled.
- pgflower never writes to a source database during backup (read-only dump).
  Restore targets are chosen explicitly; drop & recreate is a red warning.

## Build / test / definition of done

```sh
go build ./...         # build
go run .               # run the TUI (needs a TTY)
go vet ./...           # vet
gofmt -l .             # must be empty
go test ./...          # tests (CI runs -race on ubuntu/macos/windows)
go run honnef.co/go/tools/cmd/staticcheck@latest ./...   # must be clean
make build-all         # cross-compile 6 targets → dist/

# Inspect real rendering without a TTY (ANSI stripped):
go test ./internal/tui/ -run TestSnapshot -v
```

**Definition of done** for any change: build ✓ · vet ✓ · gofmt empty ✓ ·
staticcheck clean ✓ · tests pass ✓. CI (`.github/workflows/ci.yml`) runs
exactly this on ubuntu/macos/windows plus a cross-build.

## Layout

```
main.go                       CLI flags (--list/--json/--version/--help) + TUI startup
internal/config/config.go     ~/.pgflower.json: Config{Servers, BackupDir, Theme};
                              Server{Name, URI, Host, Port, User, Pass, SSHAlias};
                              Server.Conn(), ParseURI(), Load/Save (atomic, 0600)
internal/pg/pg.go             TestConn, ListDatabases, DatabaseSize, Create/RecreateDatabase,
                              DumpStream/RestoreStream (streaming, options structs),
                              Verify, CountTables, classify*Error (English),
                              ValidHost/ValidPort/ValidIdent (allowlists)
internal/tunnel/tunnel.go     IsUp, Ensure(host, port, alias), Close(), IsOpen, ValidAlias
internal/tunnel/tunnel_unix.go     hideWindow no-op   (//go:build !windows)
internal/tunnel/tunnel_windows.go  hideWindow → CREATE_NO_WINDOW (//go:build windows)
internal/backups/backups.go   Scan(backupDir) → []Folder{[]Dump}; symlink-safe; Total
internal/naming/naming.go     ~/.pgflower-naming.json: per-db templates + {seq} counter;
                              Render, Template/SetTemplate, Seq/BumpSeq, Sanitize
internal/tui/model.go         Model, Init, Update, key handling, tree building, wizard FSM
internal/tui/render.go        View + all render* functions + text helpers
internal/tui/styles.go        theme → lipgloss styles; applyTheme(config.Theme)
internal/tui/commands.go      tea.Cmd constructors (async work)
internal/tui/messages.go      tea.Msg types
internal/tui/filebrowser.go   file-manager-style directory browser
internal/tui/options.go       wizard options form rows + man-page explanations
internal/tui/render_smoke_test.go  TestViewAcrossStates (all screens, no panics) + TestSnapshot
pgflower.json.example         config template (committed; no credentials)
Makefile                      build / test / install / build-all (cross-compile)
install.sh / install.ps1      installers (download release; fallback: build from source)
uninstall.sh / uninstall.ps1  uninstallers
```

## TUI architecture (Bubble Tea)

`Model` (pointer) holds **all state**. `Init` fires initial commands,
`Update(msg)` mutates and returns commands, `View()` composes the screen.
View priority: modal → running operation → file browser → wizard → tree.

**Tree**: `rebuildTree()` flattens servers/databases/folders/dumps into
`m.nodes` (with `depth`, `parent`, `expandKey`); `m.expanded` maps keys to
bool. Server database lists load async (`listDBsCmd` → `dbsLoadedMsg`);
health probes run on a 15 s tick (`probeServersCmd` → `serversStatusMsg`).

**Wizard**: `m.wiz` (type `wizard`) is a state machine over `wizStep`
(`wsServer → wsDatabase → wsOperation → wsDumpPick → wsOptions → wsConfirm`).
Entry points (`startGuidedWizard`, `startBackupForServer/DB`,
`startRestoreForServer/DB/Dump`, `startOpChoiceForDB`) prefill fields and
jump to the right step; `m.wiz.history` powers `←` back-navigation.
Async steps use `waitingDBs` + `afterDBsStep`. Options form rows are
`optField` values from `buildBackupOpts()` / `buildRestoreOpts()`;
values resolve via `optDisplayValue` (keyed switch), edits via
`optActivate`/`optToggle`/`optCycle`.

**Live logs**: `streamDumpCmd`/`streamRestoreCmd` run pg_dump/pg_restore in
a goroutine, sending lines over `chan logEvent`; the model pulls them with
`waitForLog` (blocks on `<-ch`) until the terminal `done` event.

**Commands ↔ messages**: `scanCmd→scanDoneMsg`, `probeServersCmd→serversStatusMsg`,
`listDBsCmd→dbsLoadedMsg`, `dbInfoCmd→dbInfoMsg`, `ensureTunnelCmd/closeTunnelCmd→tunnelEnsuredMsg`,
`testConnCmd→connTestMsg` (purposes: probe/add/wizard), streams→`streamStartedMsg→logEventMsg`,
`verifyCmd→verifyDoneMsg`, `deleteCmd→deleteDoneMsg`, timers.

## Conventions and gotchas (read before touching render.go)

- **All user-facing strings and comments in American English.** Error
  strings must not end with a period or newline (staticcheck ST1005).
- **lipgloss modals: NO `Background()`** on modal boxes (inner text does not
  inherit the parent background → mismatched dark blocks). Modals render as
  the whole view, centered — never overlaid on text.
- **Selected rows**: plain text + `padLine(line, w)`, then wrap in
  `rowSelectedStyle`. Non-selected rows: one style per row (no nested ANSI).
- **Truncate, don't wrap**: `truncate` (right) / `truncateLeft` (paths,
  keeps the tail). Truncate plain text BEFORE styling (never cut ANSI).
- **No dead code**: staticcheck U1000 flags unused package-level vars,
  functions, struct fields and constants — remove or use everything.
- **Cross-platform**: no `pkill`/`ssh -f`, no hardcoded Unix paths. OS-
  specific code goes in `*_unix.go` / `*_windows.go` with build tags.
- **Security allowlists**: host/port/user/db/alias inputs are validated
  (`pg.ValidHost/ValidPort/ValidIdent`, `tunnel.ValidAlias`) before reaching
  subprocess argv; dump/target names are sanitized before landing in paths
  (`naming.Sanitize`); logs are written 0600; config is written atomically
  0600 (it holds passwords); backup scanning skips symlinks.
- **Fixtures in tests use generic names** (`shopdb`, `db.example.com`) —
  never real customer/infrastructure data (the repo is public).

## Configuration

`~/.pgflower.json` (JSON, 0600, never committed): `servers` (list; `uri` or
`host`/`port`/`user`/`password`, optional `ssh_alias`), `backup_dir`,
`theme` (9 color roles). Missing file → defaults; corrupt file → moved to
`.corrupt.*`. Naming state lives separately in `~/.pgflower-naming.json`.
Font family/size are terminal-emulator settings, deliberately not app settings.

## Testing

- `internal/tui/render_smoke_test.go`: `TestViewAcrossStates` walks every
  screen/step/modal (incl. tiny terminals) and asserts `View()` never panics
  or returns empty — **add new screens here**. `TestSnapshot` prints renders
  with ANSI stripped (`go test -run TestSnapshot -v`).
- `internal/tunnel/tunnel_test.go`: fake-ssh lifecycle via `newSSHCommand`
  override (TestHelperProcess pattern) — no real connections.
- `internal/config/config_test.go`: URI parsing, defaults, theme fallback.
- `internal/naming/naming_test.go`: template rendering, sanitizing, seq.

## Known limitations (MVP)

- Backup format is **custom** (`pg_dump -F c`) only; directory/tar/plain
  formats are not exposed yet.
- The live-log view shows the latest lines without interactive scrolling.
- Servers are edited via the config file or added in-app (`a` / wizard URI
  entry); there is no full server edit/delete UI yet.
