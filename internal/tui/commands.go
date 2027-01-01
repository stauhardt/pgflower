package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/stauhardt/pgflower/internal/backups"
	"github.com/stauhardt/pgflower/internal/config"
	"github.com/stauhardt/pgflower/internal/naming"
	"github.com/stauhardt/pgflower/internal/pg"
	"github.com/stauhardt/pgflower/internal/tunnel"
)

// scanCmd rescans the backup directory.
func scanCmd(cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		folders, err := backups.Scan(cfg.BackupDir)
		return scanDoneMsg{folders: folders, err: err}
	}
}

// probeServersCmd checks the health of every configured server in the
// background. Servers with an SSH alias are only probed when their tunnel
// is already up — probing never opens a tunnel on its own.
func probeServersCmd(cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		results := make([]serverStatus, 0, len(cfg.Servers))
		for i, s := range cfg.Servers {
			st := serverStatus{idx: i}
			conn, err := s.Conn()
			if err != nil {
				st.err = err.Error()
				results = append(results, st)
				continue
			}
			if s.SSHAlias != "" {
				st.tunnelUp = tunnel.IsUp(conn.Host, conn.Port)
				if !st.tunnelUp {
					st.err = "tunnel closed"
					results = append(results, st)
					continue
				}
			}
			v, err := pg.TestConn(conn)
			if err != nil {
				st.err = err.Error()
			} else {
				st.ok = true
				st.version = v
			}
			results = append(results, st)
		}
		return serversStatusMsg{results: results}
	}
}

// listDBsCmd lists the databases of one server.
func listDBsCmd(idx int, s config.Server) tea.Cmd {
	return func() tea.Msg {
		conn, err := s.Conn()
		if err != nil {
			return dbsLoadedMsg{idx: idx, err: err}
		}
		dbs, err := pg.ListDatabases(conn)
		return dbsLoadedMsg{idx: idx, dbs: dbs, err: err}
	}
}

// dbInfoCmd fetches size and table count for one database.
func dbInfoCmd(serverIdx int, s config.Server, db string) tea.Cmd {
	return func() tea.Msg {
		conn, err := s.Conn()
		if err != nil {
			return dbInfoMsg{serverIdx: serverIdx, db: db, info: dbInfo{err: err.Error()}}
		}
		info := dbInfo{}
		if size, err := pg.DatabaseSize(conn, db); err != nil {
			info.err = err.Error()
		} else {
			info.size = size
		}
		info.tables = pg.CountTables(conn, db)
		return dbInfoMsg{serverIdx: serverIdx, db: db, info: info}
	}
}

// ensureTunnelCmd opens the SSH tunnel for a server (alias must carry its
// own LocalForward in ~/.ssh/config).
func ensureTunnelCmd(idx int, s config.Server) tea.Cmd {
	return func() tea.Msg {
		conn, err := s.Conn()
		if err != nil {
			return tunnelEnsuredMsg{idx: idx, err: err}
		}
		_, err = tunnel.Ensure(conn.Host, conn.Port, s.SSHAlias)
		return tunnelEnsuredMsg{idx: idx, err: err}
	}
}

// closeTunnelCmd closes the tunnel pgflower opened for a server.
func closeTunnelCmd() tea.Cmd {
	return func() tea.Msg {
		return tunnelEnsuredMsg{idx: -1, err: tunnel.Close()}
	}
}

// testConnCmd tests a single server connection.
func testConnCmd(purpose, label string, s config.Server) tea.Cmd {
	return func() tea.Msg {
		conn, err := s.Conn()
		if err != nil {
			return connTestMsg{purpose: purpose, label: label, err: err, server: s}
		}
		v, err := pg.TestConn(conn)
		return connTestMsg{purpose: purpose, label: label, version: v, err: err, server: s}
	}
}

// streamDumpCmd starts pg_dump in a goroutine and returns a channel of log
// events (progress lines + a final result).
func streamDumpCmd(cfg *config.Config, conn config.Conn, db, dir, filename string, opts pg.DumpOptions, seqDB string) tea.Cmd {
	return func() tea.Msg {
		ch := make(chan logEvent, 256)
		go func() {
			defer close(ch)
			out := filepath.Join(dir, filename)
			ts := time.Now().Format("20060102_150405")
			// db comes from the server (resp. user input); sanitize it before
			// it lands in a path component so a hostile database name cannot
			// redirect the .err log outside of LogDir.
			errlog := filepath.Join(cfg.LogDir(), "pgdump_"+naming.Sanitize(db)+"_"+ts+".err")
			ch <- logEvent{line: "▶ pg_dump " + db + " → " + out}
			res, err := pg.DumpStream(conn, db, out, errlog, opts, func(l string) { ch <- logEvent{line: l} })
			ch <- logEvent{done: true, kind: "dump", dumpRes: res, seqDB: seqDB, err: err}
		}()
		return streamStartedMsg{ch: ch}
	}
}

// streamRestoreCmd verifies the dump, prepares the target database
// (mode: "existing" | "create" | "replace") and runs pg_restore, all while
// streaming progress lines.
func streamRestoreCmd(cfg *config.Config, conn config.Conn, dump, target, mode string, opts pg.RestoreOptions) tea.Cmd {
	return func() tea.Msg {
		ch := make(chan logEvent, 256)
		go func() {
			defer close(ch)
			ch <- logEvent{line: "▶ verifying dump…"}
			if vr := pg.Verify(dump); !vr.Valid {
				ch <- logEvent{done: true, kind: "restore", target: target, err: fmt.Errorf("the dump is not valid: %s", vr.Err)}
				return
			}
			switch mode {
			case "replace":
				ch <- logEvent{line: "▶ dropping and recreating '" + target + "' (DROP + CREATE)…"}
				if err := pg.RecreateDatabase(conn, target); err != nil {
					ch <- logEvent{done: true, kind: "restore", target: target, err: err}
					return
				}
			case "create":
				ch <- logEvent{line: "▶ creating database '" + target + "'…"}
				if err := pg.CreateDatabase(conn, target); err != nil {
					ch <- logEvent{done: true, kind: "restore", target: target, err: err}
					return
				}
			}
			ts := time.Now().Format("20060102_150405")
			errlog := filepath.Join(cfg.LogDir(), "pgrestore_"+naming.Sanitize(target)+"_"+ts+".err")
			ch <- logEvent{line: "▶ pg_restore → " + target}
			res, err := pg.RestoreStream(conn, dump, target, errlog, opts, func(l string) { ch <- logEvent{line: l} })
			ch <- logEvent{done: true, kind: "restore", restoreRes: res, target: target, err: err}
		}()
		return streamStartedMsg{ch: ch}
	}
}

// waitForLog blocks until the next log event is available, then delivers it.
// The model re-issues this command after each non-terminal event.
func waitForLog(ch chan logEvent) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return logEventMsg{done: true}
		}
		return logEventMsg(ev)
	}
}

// verifyCmd re-checks a single dump's integrity.
func verifyCmd(path string) tea.Cmd {
	return func() tea.Msg {
		return verifyDoneMsg{path: path, res: pg.Verify(path)}
	}
}

// deleteCmd removes a dump file from disk.
func deleteCmd(path string) tea.Cmd {
	return func() tea.Msg {
		return deleteDoneMsg{name: filepath.Base(path), err: os.Remove(path)}
	}
}

// timers
func tickCmd() tea.Cmd {
	return tea.Tick(15*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func spinnerTickCmd() tea.Cmd {
	return tea.Tick(80*time.Millisecond, func(t time.Time) tea.Msg { return spinnerTickMsg(t) })
}

func statusClearCmd() tea.Cmd {
	return tea.Tick(5*time.Second, func(t time.Time) tea.Msg { return statusClearMsg{} })
}
