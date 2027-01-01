package tui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/textinput"

	"github.com/stauhardt/pgflower/internal/backups"
	"github.com/stauhardt/pgflower/internal/config"
)

// newTestModel builds a Model with generic fixture data (no real servers,
// no real user config) so View() can be exercised without a TTY.
func newTestModel(t *testing.T) *Model {
	t.Helper()
	applyTheme(config.DefaultTheme())
	cfg := config.Default()
	cfg.Servers = []config.Server{
		{Name: "local", Host: "localhost", Port: "5432", User: "postgres"},
		{Name: "prod", URI: "postgres://user:pass@db.example.com:5432/appdb"},
		{Name: "tunneled", Host: "localhost", Port: "5433", User: "postgres", SSHAlias: "my-server-db"},
	}
	cfg.BackupDir = t.TempDir()
	ti := textinput.New()
	m := &Model{
		cfg:    cfg,
		width:  110,
		height: 32,
		expanded: map[string]bool{
			"root:servers": true,
			"root:backups": true,
			"server:0":     true,
			"folder:shop":  true,
		},
		serverDBs:  map[int][]string{0: {"shopdb", "blog"}},
		serverErr:  map[int]string{},
		serverOK:   map[int]bool{0: true},
		serverVer:  map[int]string{0: "16.2"},
		serverScan: map[int]bool{0: true},
		loadingDBs: map[int]bool{},
		tunnelUp:   map[int]bool{},
		dbInfoCache: map[string]dbInfo{
			"0:shopdb": {size: "42 MB", tables: 7},
		},
		folders: []backups.Folder{
			{
				Name: "shop",
				Path: cfg.BackupDir + "/shop",
				Dumps: []backups.Dump{
					{Name: "shopdb_20260101_120000.dump", Path: cfg.BackupDir + "/shop/shopdb_20260101_120000.dump", SizeBytes: 1700000, Valid: true, Objects: 1004, ModTime: time.Now()},
					{Name: "shopdb_20260101_080000.dump", Path: cfg.BackupDir + "/shop/shopdb_20260101_080000.dump", SizeBytes: 0, Valid: false, ModTime: time.Now()},
				},
			},
		},
		input: ti,
	}
	m.rebuildTree()
	return m
}

// TestViewAcrossStates renders every screen, wizard step and modal and
// verifies View() neither panics nor returns empty output.
func TestViewAcrossStates(t *testing.T) {
	m := newTestModel(t)

	states := map[string]func(){
		"tree": func() {},
		"tree-cursor-server": func() {
			m.cursor = 1
		},
		"tree-cursor-database": func() {
			m.cursor = 2
		},
		"tree-cursor-dump": func() {
			for i, n := range m.nodes {
				if n.kind == nkDump {
					m.cursor = i
					return
				}
			}
		},
		"tree-status": func() {
			m.cursor = 0
			m.setStatus("✓ backup finished in 3s — shopdb_20260101_120000.dump", false)
		},
		"tree-status-error": func() {
			m.setStatus("✗ connection refused", true)
		},
		"wizard-server": func() {
			m.status = ""
			m.wiz = wizard{active: true, step: wsServer, serverIdx: -1}
			m.wiz.pick = m.serverPicker()
		},
		"wizard-database": func() {
			m.wiz.step = wsDatabase
			m.wiz.op = wizOpBackup
			m.wiz.dbs = []string{"shopdb", "blog"}
			m.wiz.pick = m.dbPicker()
		},
		"wizard-operation": func() {
			m.wiz.step = wsOperation
			m.wiz.pick = operationPicker()
		},
		"wizard-options-backup": func() {
			m.wiz.step = wsOptions
			m.wiz.op = wizOpBackup
			m.wiz.db = "shopdb"
			m.wiz.server = m.cfg.Servers[0]
			m.initBackup()
		},
		"wizard-options-restore": func() {
			m.wiz.op = wizOpRestore
			m.wiz.rsDump = m.cfg.BackupDir + "/shop/shopdb_20260101_120000.dump"
			m.wiz.dbs = []string{"shopdb", "blog"}
			m.initRestore()
		},
		"wizard-options-restore-replace": func() {
			m.wiz.rsModeIdx = 1
		},
		"wizard-confirm-backup": func() {
			m.wiz.op = wizOpBackup
			m.initBackup()
			m.wiz.step = wsConfirm
		},
		"wizard-confirm-restore-replace": func() {
			m.wiz.op = wizOpRestore
			m.wiz.rsModeIdx = 1
			m.wiz.step = wsConfirm
		},
		"browser-file": func() {
			m.wiz.active = false
			m.browser = newFileBrowser("Select the dump file to restore", m.cfg.BackupDir, browseFile, ".dump")
			m.browserPurpose = bpRsDump
		},
		"browser-dir": func() {
			m.browser = newFileBrowser("Select output directory", m.cfg.BackupDir, browseDir, "")
			m.browserPurpose = bpBkDir
		},
		"run-streaming": func() {
			m.browser = nil
			m.running = true
			m.streaming = true
			m.runLabel = "Backup · shopdb"
			m.runStart = time.Now()
			m.logLines = []string{"▶ pg_dump shopdb → out.dump", "dumping table public.orders", "done"}
		},
		"run-plain": func() {
			m.streaming = false
			m.runLabel = "loading databases…"
			m.logLines = nil
		},
		"modal-help": func() {
			m.running = false
			m.modal = modalHelp
		},
		"modal-error": func() {
			m.modal = modalError
			m.errTitle = "Backup failed"
			m.errText = "the role \"produser\" cannot read the table \"auth_group\".\n\nGRANT pg_read_all_data TO produser; — PostgreSQL 14+"
		},
		"modal-confirm-delete": func() {
			m.modal = modalConfirmDelete
			m.delName = "shopdb_20260101_120000.dump"
			m.delPath = m.cfg.BackupDir + "/shop/shopdb_20260101_120000.dump"
		},
		"small-terminal": func() {
			m.modal = modalNone
			m.width = 60
			m.height = 20
		},
		"tiny-terminal": func() {
			m.width = 30
			m.height = 10
		},
	}

	for name, setup := range states {
		setup()
		out := m.View()
		if strings.TrimSpace(out) == "" {
			t.Fatalf("state %q: View() returned empty output", name)
		}
	}
}

var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;]*m")

// TestSnapshot prints a few renders with ANSI stripped, for visual
// inspection with go test -run TestSnapshot -v.
func TestSnapshot(t *testing.T) {
	m := newTestModel(t)
	views := map[string]string{
		"tree": m.View(),
		"wizard-options": func() string {
			m.wiz = wizard{active: true, step: wsOptions, op: wizOpBackup, db: "shopdb", server: m.cfg.Servers[0], serverIdx: 0}
			m.initBackup()
			return m.View()
		}(),
		"help": func() string {
			m.wiz.active = false
			m.modal = modalHelp
			return m.View()
		}(),
	}
	for name, v := range views {
		t.Logf("── %s ──\n%s", name, ansiPattern.ReplaceAllString(v, ""))
	}
}

// TestParseServerInput checks the add-server input parsing.
func TestParseServerInput(t *testing.T) {
	srv, err := parseServerInput("postgres://alice:pw@db.example.com:5433/mydb")
	if err != nil {
		t.Fatalf("URI input failed: %v", err)
	}
	if srv.URI == "" || srv.Name != "db.example.com" {
		t.Fatalf("unexpected server: %+v", srv)
	}

	srv, err = parseServerInput("db.example.com:5433")
	if err != nil {
		t.Fatalf("host:port input failed: %v", err)
	}
	if srv.Host != "db.example.com" || srv.Port != "5433" {
		t.Fatalf("unexpected host/port: %+v", srv)
	}

	if _, err := parseServerInput(""); err == nil {
		t.Fatal("empty input should fail")
	}
	if _, err := parseServerInput("bad host!"); err == nil {
		t.Fatal("invalid host should fail")
	}
}

// TestOptionsCycleAndToggle exercises the options form state changes.
func TestOptionsCycleAndToggle(t *testing.T) {
	m := newTestModel(t)
	m.wiz = wizard{active: true, step: wsOptions, op: wizOpBackup, db: "shopdb", server: m.cfg.Servers[0]}
	m.initBackup()

	// Compression cycles through default (-1) and 0..9.
	f := &optField{key: "bkCompression", kind: optEnum}
	if got := m.optDisplayValue(f); got != "default" {
		t.Fatalf("expected default compression, got %q", got)
	}
	m.optCycle(f, 1)
	if m.wiz.bkOpts.Compression != 0 {
		t.Fatalf("expected compression 0 after one cycle, got %d", m.wiz.bkOpts.Compression)
	}
	m.optCycle(f, -1)
	if m.wiz.bkOpts.Compression != -1 {
		t.Fatalf("expected wrap back to default, got %d", m.wiz.bkOpts.Compression)
	}

	// Boolean toggle.
	m.optToggle("bkSchemaOnly")
	if !m.wiz.bkOpts.SchemaOnly {
		t.Fatal("schema-only should be toggled on")
	}

	// Restore defaults.
	m.wiz.op = wizOpRestore
	m.wiz.rsDump = "x.dump"
	m.wiz.dbs = []string{"shopdb"}
	m.initRestore()
	if !m.wiz.rsOpts.SingleTransaction || !m.wiz.rsOpts.NoOwner || !m.wiz.rsOpts.NoPrivileges {
		t.Fatalf("restore defaults wrong: %+v", m.wiz.rsOpts)
	}
	if m.wiz.restoreMode() != "existing" {
		t.Fatalf("expected existing mode, got %q", m.wiz.restoreMode())
	}
	m.wiz.rsModeIdx = 1
	if m.wiz.restoreMode() != "replace" {
		t.Fatalf("expected replace mode, got %q", m.wiz.restoreMode())
	}
	m.wiz.db = "newdb"
	if m.wiz.restoreMode() != "create" {
		t.Fatalf("expected create mode for unknown db, got %q", m.wiz.restoreMode())
	}
}
