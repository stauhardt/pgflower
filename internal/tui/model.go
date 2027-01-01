package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/stauhardt/pgflower/internal/backups"
	"github.com/stauhardt/pgflower/internal/config"
	"github.com/stauhardt/pgflower/internal/naming"
	"github.com/stauhardt/pgflower/internal/pg"
	"github.com/stauhardt/pgflower/internal/tunnel"
)

type screen int

const (
	screenTree screen = iota
	screenWizard
)

type modal int

const (
	modalNone modal = iota
	modalHelp
	modalError
	modalConfirmDelete
)

// nodeKind is the type of one row in the navigation tree.
type nodeKind int

const (
	nkServersRoot nodeKind = iota
	nkServer
	nkDatabase
	nkBackupsRoot
	nkFolder
	nkDump
	nkPlaceholder // non-actionable row ("loading…", "(no databases)", ...)
)

// treeNode is one visible row of the navigation tree.
type treeNode struct {
	kind      nodeKind
	depth     int
	parent    int // index in Model.nodes of the parent row, -1 if none
	label     string
	serverIdx int    // nkServer, nkDatabase
	db        string // nkDatabase
	folderIdx int    // nkFolder, nkDump: index into Model.folders
	dumpIdx   int    // nkDump: index into the folder's dumps
	expandKey string // container nodes: key into Model.expanded
	expanded  bool
}

// pickItem is one option in a wizard picker.
type pickItem struct {
	label string
	value string
	hint  string
}

// picker is a simple arrow-key list used by the wizard steps.
type picker struct {
	title  string
	items  []pickItem
	cursor int
}

func (p *picker) move(d int) {
	n := len(p.items)
	if n == 0 {
		return
	}
	p.cursor = (p.cursor + d + n) % n
}

func (p *picker) current() pickItem {
	if p.cursor < 0 || p.cursor >= len(p.items) {
		return pickItem{}
	}
	return p.items[p.cursor]
}

type inputPurpose int

const (
	inpNone inputPurpose = iota
	inpServerURI
	inpWizardURI
	inpNewDBName
	inpOptText
)

type browserPurpose int

const (
	bpNone browserPurpose = iota
	bpBkDir
	bpRsDump
)

// wizStep is one step of the guided wizard.
type wizStep int

const (
	wsServer wizStep = iota
	wsDatabase
	wsOperation
	wsDumpPick
	wsOptions
	wsConfirm
)

// wizOp is the operation chosen in the wizard.
type wizOp int

const (
	wizOpNone wizOp = iota
	wizOpBackup
	wizOpRestore
)

// wizard holds the state of the guided workflow.
type wizard struct {
	active       bool
	step         wizStep
	afterDBsStep wizStep // step to enter once databases finish loading
	waitingDBs   bool
	history      []wizStep

	op        wizOp
	serverIdx int // index into cfg.Servers, -1 for ephemeral servers
	server    config.Server
	conn      config.Conn
	dbs       []string
	db        string
	pick      picker

	// backup
	bkDir      string
	bkFile     string
	bkTemplate string
	bkOpts     pg.DumpOptions
	seqDB      string // database whose {seq} counter advances after success

	// restore
	rsDump    string
	rsOpts    pg.RestoreOptions
	rsModeIdx int // 0 = into existing database, 1 = drop & recreate first

	// options form
	opts      []optField
	optCursor int
}

// targetExists reports whether the chosen target database already exists
// on the selected server.
func (w *wizard) targetExists() bool {
	for _, d := range w.dbs {
		if strings.EqualFold(d, w.db) {
			return true
		}
	}
	return false
}

// restoreMode resolves the target preparation mode for the restore.
func (w *wizard) restoreMode() string {
	if !w.targetExists() {
		return "create"
	}
	if w.rsModeIdx == 1 {
		return "replace"
	}
	return "existing"
}

type Model struct {
	cfg    *config.Config
	width  int
	height int

	scr   screen
	modal modal

	// navigation tree
	nodes       []treeNode
	cursor      int
	expanded    map[string]bool
	folders     []backups.Folder
	serverDBs   map[int][]string
	serverErr   map[int]string
	serverOK    map[int]bool
	serverVer   map[int]string
	serverScan  map[int]bool
	loadingDBs  map[int]bool
	tunnelUp    map[int]bool
	dbInfoCache map[string]dbInfo

	// transient status line
	status    string
	statusErr bool

	// running operation
	running   bool
	streaming bool
	runLabel  string
	runStart  time.Time
	spinner   int
	logLines  []string
	logCh     chan logEvent

	// guided wizard
	wiz wizard

	// shared text input
	input        textinput.Model
	inputPurpose inputPurpose

	// file browser overlay
	browser        *fileBrowser
	browserPurpose browserPurpose

	// modal payloads
	errTitle string
	errText  string
	delPath  string
	delName  string
}

func New() *Model {
	cfg := config.Load()
	applyTheme(cfg.Theme)

	ti := textinput.New()
	ti.CharLimit = 256
	ti.Prompt = "❯ "

	m := &Model{
		cfg:         cfg,
		scr:         screenTree,
		modal:       modalNone,
		expanded:    map[string]bool{"root:servers": true, "root:backups": true},
		serverDBs:   map[int][]string{},
		serverErr:   map[int]string{},
		serverOK:    map[int]bool{},
		serverVer:   map[int]string{},
		serverScan:  map[int]bool{},
		loadingDBs:  map[int]bool{},
		tunnelUp:    map[int]bool{},
		dbInfoCache: map[string]dbInfo{},
		input:       ti,
	}

	// Validate the backup directory up front: a missing or non-writable
	// directory should not silently produce an empty tree.
	if err := ensureBackupDir(cfg.BackupDir); err != nil {
		m.errTitle = "Backup directory not available"
		m.errText = fmt.Sprintf("could not create/write to %q: %v\n\nFix \"backup_dir\" in %s.", cfg.BackupDir, err, config.Path())
		m.modal = modalError
	}
	m.rebuildTree()
	return m
}

// ensureBackupDir creates the backup directory (and its logs subdir) if
// missing, and verifies it is writable.
func ensureBackupDir(dir string) error {
	if dir == "" {
		return fmt.Errorf("empty directory")
	}
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o755); err != nil {
		return err
	}
	probe := filepath.Join(dir, ".pgflower-writeprobe")
	if err := os.WriteFile(probe, []byte{}, 0o600); err != nil {
		return err
	}
	_ = os.Remove(probe)
	return nil
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(scanCmd(m.cfg), probeServersCmd(m.cfg), tickCmd())
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case spinnerTickMsg:
		if m.running {
			m.spinner++
			return m, spinnerTickCmd()
		}
		return m, nil

	case tickMsg:
		cmds := []tea.Cmd{tickCmd()}
		if m.scr == screenTree && m.modal == modalNone && !m.running {
			cmds = append(cmds, probeServersCmd(m.cfg))
		}
		return m, tea.Batch(cmds...)

	case statusClearMsg:
		m.status = ""
		return m, nil

	case scanDoneMsg:
		if msg.err != nil {
			m.setStatus("scan error: "+msg.err.Error(), true)
			return m, statusClearCmd()
		}
		m.folders = msg.folders
		m.rebuildTree()
		return m, nil

	case serversStatusMsg:
		for _, st := range msg.results {
			m.serverOK[st.idx] = st.ok
			m.serverVer[st.idx] = st.version
			m.tunnelUp[st.idx] = st.tunnelUp
			if st.err != "" {
				m.serverErr[st.idx] = st.err
			} else {
				delete(m.serverErr, st.idx)
			}
		}
		m.rebuildTree()
		return m, nil

	case dbsLoadedMsg:
		return m.handleDBsLoaded(msg)

	case dbInfoMsg:
		key := fmt.Sprintf("%d:%s", msg.serverIdx, msg.db)
		m.dbInfoCache[key] = msg.info
		return m, nil

	case tunnelEnsuredMsg:
		return m.handleTunnelEnsured(msg)

	case connTestMsg:
		return m.handleConnTest(msg)

	case streamStartedMsg:
		m.logCh = msg.ch
		return m, waitForLog(msg.ch)

	case logEventMsg:
		return m.handleLogEvent(msg)

	case verifyDoneMsg:
		if msg.res.Valid {
			m.setStatus(fmt.Sprintf("✓ %s is valid — %s · %d objects",
				filepath.Base(msg.path), humanSize(msg.res.SizeBytes), msg.res.Objects), false)
		} else {
			m.setStatus(fmt.Sprintf("✗ %s — %s", filepath.Base(msg.path), msg.res.Err), true)
		}
		return m, statusClearCmd()

	case deleteDoneMsg:
		if msg.err != nil {
			return m, m.fail("Could not delete", msg.err)
		}
		m.setStatus("🗑 deleted "+msg.name, false)
		return m, tea.Batch(scanCmd(m.cfg), statusClearCmd())

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// ── key dispatch ─────────────────────────────────────────────────────────────

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.running {
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		return m, nil
	}
	if m.input.Focused() {
		return m.handleInputKey(msg)
	}
	if m.browser != nil {
		return m.handleBrowserKey(msg)
	}
	if m.modal != modalNone {
		return m.handleModalKey(msg)
	}
	if m.wiz.active {
		return m.handleWizardKey(msg)
	}
	return m.handleTreeKey(msg)
}

func (m *Model) handleModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.modal {
	case modalError, modalHelp:
		switch msg.String() {
		case "enter", "esc", "q", "?":
			m.modal = modalNone
		}
	case modalConfirmDelete:
		switch msg.String() {
		case "y", "Y", "enter":
			m.modal = modalNone
			return m, deleteCmd(m.delPath)
		case "n", "N", "esc", "q":
			m.modal = modalNone
		}
	}
	return m, nil
}

// ── navigation tree ──────────────────────────────────────────────────────────

// rebuildTree rebuilds the flattened visible node list from the expansion
// state, the configured servers and the scanned backups.
func (m *Model) rebuildTree() {
	m.nodes = m.nodes[:0]

	rootSrv := len(m.nodes)
	srvExpanded := m.expanded["root:servers"]
	m.nodes = append(m.nodes, treeNode{kind: nkServersRoot, depth: 0, parent: -1, label: "Servers", expandKey: "root:servers", expanded: srvExpanded})
	if srvExpanded {
		for i, s := range m.cfg.Servers {
			key := fmt.Sprintf("server:%d", i)
			exp := m.expanded[key]
			idx := len(m.nodes)
			m.nodes = append(m.nodes, treeNode{
				kind: nkServer, depth: 1, parent: rootSrv,
				label: m.serverLabel(i, s), serverIdx: i, expandKey: key, expanded: exp,
			})
			if !exp {
				continue
			}
			switch {
			case m.loadingDBs[i]:
				m.nodes = append(m.nodes, treeNode{kind: nkPlaceholder, depth: 2, parent: idx, label: "loading…", serverIdx: i})
			case m.serverErr[i] != "" && !m.serverScan[i]:
				m.nodes = append(m.nodes, treeNode{kind: nkPlaceholder, depth: 2, parent: idx, label: "error: " + m.serverErr[i], serverIdx: i})
			case m.serverScan[i] && len(m.serverDBs[i]) == 0:
				m.nodes = append(m.nodes, treeNode{kind: nkPlaceholder, depth: 2, parent: idx, label: "(no databases)", serverIdx: i})
			default:
				for _, db := range m.serverDBs[i] {
					m.nodes = append(m.nodes, treeNode{kind: nkDatabase, depth: 2, parent: idx, label: db, serverIdx: i, db: db})
				}
			}
		}
	}

	rootBk := len(m.nodes)
	bkExpanded := m.expanded["root:backups"]
	m.nodes = append(m.nodes, treeNode{kind: nkBackupsRoot, depth: 0, parent: -1, label: "Backups", expandKey: "root:backups", expanded: bkExpanded})
	if bkExpanded {
		if len(m.folders) == 0 {
			m.nodes = append(m.nodes, treeNode{kind: nkPlaceholder, depth: 1, parent: rootBk, label: "(no backups yet)"})
		}
		for fi, f := range m.folders {
			key := "folder:" + f.Name
			exp := m.expanded[key]
			idx := len(m.nodes)
			m.nodes = append(m.nodes, treeNode{
				kind: nkFolder, depth: 1, parent: rootBk,
				label: fmt.Sprintf("%s (%d)", f.Name, len(f.Dumps)), folderIdx: fi, expandKey: key, expanded: exp,
			})
			if exp {
				for di, d := range f.Dumps {
					m.nodes = append(m.nodes, treeNode{kind: nkDump, depth: 2, parent: idx, label: d.Name, folderIdx: fi, dumpIdx: di})
				}
			}
		}
	}

	if m.cursor >= len(m.nodes) {
		m.cursor = len(m.nodes) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

// serverLabel builds the tree row label for a server, including a health
// badge: ✓ reachable, ✗ error, ○ tunnel closed, · unknown.
func (m *Model) serverLabel(i int, s config.Server) string {
	badge := "·"
	switch {
	case m.serverOK[i]:
		badge = "✓"
	case m.serverErr[i] != "":
		badge = "✗"
	}
	if s.SSHAlias != "" && !m.tunnelUp[i] && !m.serverOK[i] {
		badge = "○"
	}
	return fmt.Sprintf("%s %s  %s", badge, s.Name, s.Label())
}

func (m *Model) curNode() *treeNode {
	if m.cursor < 0 || m.cursor >= len(m.nodes) {
		return nil
	}
	return &m.nodes[m.cursor]
}

func (m *Model) curDump() *backups.Dump {
	n := m.curNode()
	if n == nil || n.kind != nkDump || n.folderIdx < 0 || n.folderIdx >= len(m.folders) {
		return nil
	}
	f := &m.folders[n.folderIdx]
	if n.dumpIdx < 0 || n.dumpIdx >= len(f.Dumps) {
		return nil
	}
	return &f.Dumps[n.dumpIdx]
}

// moveCursor moves the tree cursor and fetches database details when a
// database row becomes selected.
func (m *Model) moveCursor(d int) tea.Cmd {
	n := len(m.nodes)
	if n == 0 {
		return nil
	}
	m.cursor = (m.cursor + d + n) % n
	return m.maybeFetchDBInfo()
}

// maybeFetchDBInfo returns a command fetching size/table count when the
// selected row is a database whose details are not cached yet.
func (m *Model) maybeFetchDBInfo() tea.Cmd {
	n := m.curNode()
	if n == nil || n.kind != nkDatabase || n.db == "" || n.serverIdx < 0 || n.serverIdx >= len(m.cfg.Servers) {
		return nil
	}
	key := fmt.Sprintf("%d:%s", n.serverIdx, n.db)
	if _, ok := m.dbInfoCache[key]; ok {
		return nil
	}
	return dbInfoCmd(n.serverIdx, m.cfg.Servers[n.serverIdx], n.db)
}

// toggleExpand toggles the expansion of the selected container node. When a
// server is expanded for the first time, its databases are loaded.
func (m *Model) toggleExpand() tea.Cmd {
	n := m.curNode()
	if n == nil || n.expandKey == "" {
		return nil
	}
	m.expanded[n.expandKey] = !m.expanded[n.expandKey]
	if !m.expanded[n.expandKey] {
		m.rebuildTree()
		return nil
	}
	// Expanding: load databases for server nodes when not yet scanned.
	if n.kind == nkServer && !m.serverScan[n.serverIdx] && !m.loadingDBs[n.serverIdx] {
		return m.loadServerDBs(n.serverIdx)
	}
	m.rebuildTree()
	return nil
}

// loadServerDBs loads the database list of a server, opening its SSH tunnel
// first when configured and not yet up.
func (m *Model) loadServerDBs(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.cfg.Servers) {
		return nil
	}
	s := m.cfg.Servers[idx]
	m.loadingDBs[idx] = true
	m.rebuildTree()
	if s.SSHAlias != "" {
		conn, err := s.Conn()
		if err == nil && !tunnel.IsUp(conn.Host, conn.Port) {
			m.running = true
			m.runLabel = "opening SSH tunnel…"
			m.runStart = time.Now()
			m.spinner = 0
			return tea.Batch(ensureTunnelCmd(idx, s), spinnerTickCmd())
		}
	}
	return listDBsCmd(idx, s)
}

func (m *Model) handleTreeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "up", "k":
		return m, m.moveCursor(-1)
	case "down", "j":
		return m, m.moveCursor(1)
	case "g":
		m.cursor = 0
		return m, m.maybeFetchDBInfo()
	case "G":
		if len(m.nodes) > 0 {
			m.cursor = len(m.nodes) - 1
		}
		return m, m.maybeFetchDBInfo()
	case "enter", " ":
		n := m.curNode()
		if n == nil {
			return m, nil
		}
		switch n.kind {
		case nkServersRoot, nkBackupsRoot, nkServer, nkFolder:
			return m, m.toggleExpand()
		case nkDatabase:
			return m.startOpChoiceForDB(n.serverIdx, n.db)
		case nkDump:
			if d := m.curDump(); d != nil {
				return m.startRestoreForDump(d.Path)
			}
		}
	case "left", "h":
		n := m.curNode()
		if n == nil {
			return m, nil
		}
		if n.expanded && n.expandKey != "" {
			return m, m.toggleExpand()
		}
		if n.parent >= 0 {
			m.cursor = n.parent
		}
		return m, m.maybeFetchDBInfo()
	case "right", "l":
		n := m.curNode()
		if n != nil && n.expandKey != "" && !n.expanded {
			return m, m.toggleExpand()
		}
		return m, nil
	case "w":
		return m.startGuidedWizard()
	case "b":
		return m.treeBackup()
	case "r":
		return m.treeRestore()
	case "v":
		if d := m.curDump(); d != nil {
			return m, verifyCmd(d.Path)
		}
	case "d":
		if d := m.curDump(); d != nil {
			m.delPath, m.delName = d.Path, d.Name
			m.modal = modalConfirmDelete
		}
	case "t":
		return m.treeTestConn()
	case "o":
		return m.treeTunnelToggle()
	case "a":
		m.startInput(inpServerURI, "postgres://user:password@host:5432/dbname", "")
		return m, nil
	case "?":
		m.modal = modalHelp
	case "ctrl+r", "R":
		return m, tea.Batch(scanCmd(m.cfg), probeServersCmd(m.cfg))
	}
	return m, nil
}

// treeBackup starts a backup flow appropriate for the selected node.
func (m *Model) treeBackup() (tea.Model, tea.Cmd) {
	n := m.curNode()
	if n == nil {
		return m.startGuidedWizard()
	}
	switch n.kind {
	case nkServer:
		return m.startBackupForServer(n.serverIdx)
	case nkDatabase:
		return m.startBackupForDB(n.serverIdx, n.db)
	default:
		return m.startGuidedWizard()
	}
}

// treeRestore starts a restore flow appropriate for the selected node.
func (m *Model) treeRestore() (tea.Model, tea.Cmd) {
	n := m.curNode()
	if n == nil {
		return m.startGuidedWizard()
	}
	switch n.kind {
	case nkDump:
		if d := m.curDump(); d != nil {
			return m.startRestoreForDump(d.Path)
		}
		return m, nil
	case nkDatabase:
		return m.startRestoreForDB(n.serverIdx, n.db)
	case nkServer:
		return m.startRestoreForServer(n.serverIdx)
	default:
		return m.startGuidedWizard()
	}
}

func (m *Model) treeTestConn() (tea.Model, tea.Cmd) {
	n := m.curNode()
	if n == nil {
		return m, nil
	}
	if n.kind == nkServersRoot {
		m.setStatus("probing all servers…", false)
		return m, probeServersCmd(m.cfg)
	}
	if n.kind == nkServer && n.serverIdx >= 0 && n.serverIdx < len(m.cfg.Servers) {
		s := m.cfg.Servers[n.serverIdx]
		m.setStatus("testing "+s.Name+"…", false)
		return m, testConnCmd("probe", s.Name, s)
	}
	return m, nil
}

func (m *Model) treeTunnelToggle() (tea.Model, tea.Cmd) {
	n := m.curNode()
	if n == nil || n.kind != nkServer || n.serverIdx < 0 || n.serverIdx >= len(m.cfg.Servers) {
		return m, nil
	}
	s := m.cfg.Servers[n.serverIdx]
	if s.SSHAlias == "" {
		m.setStatus("no SSH alias configured for server '"+s.Name+"'", true)
		return m, statusClearCmd()
	}
	conn, err := s.Conn()
	if err != nil {
		return m, m.fail("Tunnel", err)
	}
	if tunnel.IsUp(conn.Host, conn.Port) {
		m.setStatus("closing tunnel…", false)
		return m, closeTunnelCmd()
	}
	m.running = true
	m.runLabel = "opening SSH tunnel…"
	m.runStart = time.Now()
	m.spinner = 0
	return m, tea.Batch(ensureTunnelCmd(n.serverIdx, s), spinnerTickCmd())
}

// ── async message handlers ───────────────────────────────────────────────────

func (m *Model) handleDBsLoaded(msg dbsLoadedMsg) (tea.Model, tea.Cmd) {
	// Wizard flow: the wizard asked for the databases of its server.
	if m.wiz.active && m.wiz.waitingDBs {
		m.wiz.waitingDBs = false
		m.running = false
		if msg.err != nil {
			return m, m.fail("Could not list databases", msg.err)
		}
		m.wiz.dbs = msg.dbs
		m.wiz.step = m.wiz.afterDBsStep
		m.wiz.history = append(m.wiz.history, wsServer)
		switch m.wiz.step {
		case wsDatabase:
			m.wiz.pick = m.dbPicker()
		case wsOperation:
			m.wiz.pick = operationPicker()
		}
		return m, nil
	}
	// Tree flow: a server node was expanded.
	idx := msg.idx
	m.loadingDBs[idx] = false
	m.running = false
	if msg.err != nil {
		m.serverErr[idx] = msg.err.Error()
	} else {
		delete(m.serverErr, idx)
		m.serverDBs[idx] = msg.dbs
		m.serverScan[idx] = true
	}
	m.rebuildTree()
	return m, nil
}

func (m *Model) handleTunnelEnsured(msg tunnelEnsuredMsg) (tea.Model, tea.Cmd) {
	// Wizard chain: tunnel opened, now load the databases.
	if m.wiz.active && m.wiz.waitingDBs && msg.idx >= 0 {
		if msg.err != nil {
			m.wiz.waitingDBs = false
			m.running = false
			return m, m.fail("Could not open SSH tunnel", msg.err)
		}
		if msg.idx < len(m.cfg.Servers) {
			return m, listDBsCmd(msg.idx, m.cfg.Servers[msg.idx])
		}
		return m, nil
	}
	m.running = false
	if msg.idx == -1 {
		if msg.err != nil {
			return m, m.fail("Tunnel", msg.err)
		}
		m.setStatus("tunnel closed", false)
		return m, tea.Batch(probeServersCmd(m.cfg), statusClearCmd())
	}
	if msg.err != nil {
		return m, m.fail("Could not open SSH tunnel", msg.err)
	}
	m.tunnelUp[msg.idx] = true
	m.setStatus("✓ tunnel open", false)
	// A tree expansion triggered the tunnel open; continue loading DBs.
	if m.loadingDBs[msg.idx] {
		if msg.idx < len(m.cfg.Servers) {
			return m, tea.Batch(listDBsCmd(msg.idx, m.cfg.Servers[msg.idx]), statusClearCmd())
		}
	}
	return m, tea.Batch(probeServersCmd(m.cfg), statusClearCmd())
}

func (m *Model) handleConnTest(msg connTestMsg) (tea.Model, tea.Cmd) {
	switch msg.purpose {
	case "probe":
		if msg.err != nil {
			m.setStatus(fmt.Sprintf("✗ %s: %s", msg.label, msg.err.Error()), true)
		} else {
			m.setStatus(fmt.Sprintf("✓ %s — PostgreSQL %s", msg.label, msg.version), false)
		}
		return m, tea.Batch(probeServersCmd(m.cfg), statusClearCmd())
	case "add":
		if msg.err != nil {
			return m, m.fail("Connection failed", msg.err)
		}
		if err := m.cfg.AddServer(msg.server); err != nil {
			return m, m.fail("Could not save server", err)
		}
		m.rebuildTree()
		m.setStatus(fmt.Sprintf("✓ server '%s' added — PostgreSQL %s", msg.server.Name, msg.version), false)
		return m, tea.Batch(probeServersCmd(m.cfg), statusClearCmd())
	case "wizard":
		if msg.err != nil {
			return m, m.fail("Connection failed", msg.err)
		}
		// Save the server and continue the wizard with it.
		if err := m.cfg.AddServer(msg.server); err != nil {
			return m, m.fail("Could not save server", err)
		}
		m.wiz.server = msg.server
		m.wiz.serverIdx = m.serverIndexByName(msg.server.Name)
		conn, err := msg.server.Conn()
		if err != nil {
			return m, m.fail("Invalid server", err)
		}
		m.wiz.conn = conn
		m.rebuildTree()
		m.wiz.waitingDBs = true
		m.wiz.afterDBsStep = wsDatabase
		m.running = true
		m.runLabel = "loading databases…"
		m.runStart = time.Now()
		m.spinner = 0
		return m, tea.Batch(listDBsCmd(m.wiz.serverIdx, msg.server), spinnerTickCmd())
	}
	return m, nil
}

func (m *Model) handleLogEvent(msg logEventMsg) (tea.Model, tea.Cmd) {
	if !msg.done {
		if msg.line != "" {
			m.logLines = append(m.logLines, msg.line)
			if len(m.logLines) > 500 {
				m.logLines = m.logLines[len(m.logLines)-500:]
			}
		}
		if m.logCh != nil {
			return m, waitForLog(m.logCh)
		}
		return m, nil
	}
	// Terminal event: the operation finished.
	m.running = false
	m.streaming = false
	m.logCh = nil
	switch msg.kind {
	case "dump":
		if msg.err != nil {
			return m, m.fail("Backup failed", msg.err)
		}
		extra := ""
		if msg.dumpRes.Warnings > 0 {
			extra = fmt.Sprintf(" · %d warning(s)", msg.dumpRes.Warnings)
		}
		if msg.seqDB != "" {
			if berr := naming.BumpSeq(msg.seqDB); berr != nil {
				m.setStatus(fmt.Sprintf("⚠ backup finished — could not advance the sequence counter: %s", berr), true)
				return m, tea.Batch(scanCmd(m.cfg), statusClearCmd())
			}
		}
		m.setStatus(fmt.Sprintf("✓ backup finished in %s — %s%s",
			msg.dumpRes.Elapsed.Round(time.Second), filepath.Base(msg.dumpRes.File), extra), false)
	case "restore":
		if msg.err != nil {
			return m, m.fail("Restore failed", msg.err)
		}
		if msg.restoreRes.Status == "warnings" {
			m.setStatus(fmt.Sprintf("⚠ restore finished with %d warning(s) — %d tables in '%s'",
				msg.restoreRes.Warnings, msg.restoreRes.Tables, msg.target), true)
		} else {
			m.setStatus(fmt.Sprintf("✓ restore finished in %s — %d tables in '%s'",
				msg.restoreRes.Elapsed.Round(time.Second), msg.restoreRes.Tables, msg.target), false)
		}
	}
	return m, tea.Batch(scanCmd(m.cfg), probeServersCmd(m.cfg), statusClearCmd())
}

// ── wizard: entry points ─────────────────────────────────────────────────────

// startGuidedWizard starts the fully guided workflow at the server step.
func (m *Model) startGuidedWizard() (tea.Model, tea.Cmd) {
	m.wiz = wizard{active: true, step: wsServer, serverIdx: -1}
	m.wiz.pick = m.serverPicker()
	m.scr = screenWizard
	return m, nil
}

// startBackupForServer starts the backup flow for a server: pick a database.
func (m *Model) startBackupForServer(idx int) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.cfg.Servers) {
		return m.startGuidedWizard()
	}
	m.wiz = wizard{active: true, step: wsServer, serverIdx: idx, server: m.cfg.Servers[idx], op: wizOpBackup}
	m.scr = screenWizard
	return m, m.wizLoadDBs(wsDatabase)
}

// startBackupForDB starts the backup flow with server and database preset.
func (m *Model) startBackupForDB(idx int, db string) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.cfg.Servers) {
		return m.startGuidedWizard()
	}
	m.wiz = wizard{active: true, step: wsOptions, serverIdx: idx, server: m.cfg.Servers[idx], op: wizOpBackup, db: db}
	conn, err := m.wiz.server.Conn()
	if err != nil {
		return m, m.fail("Invalid server", err)
	}
	m.wiz.conn = conn
	m.initBackup()
	m.scr = screenWizard
	return m, nil
}

// startRestoreForServer starts the restore flow for a server: pick a dump
// file first, then the target database.
func (m *Model) startRestoreForServer(idx int) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.cfg.Servers) {
		return m.startGuidedWizard()
	}
	m.wiz = wizard{active: true, step: wsDumpPick, serverIdx: idx, server: m.cfg.Servers[idx], op: wizOpRestore}
	conn, err := m.wiz.server.Conn()
	if err != nil {
		return m, m.fail("Invalid server", err)
	}
	m.wiz.conn = conn
	m.scr = screenWizard
	m.openDumpBrowser()
	return m, nil
}

// startRestoreForDB starts the restore flow with the target database preset.
func (m *Model) startRestoreForDB(idx int, db string) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.cfg.Servers) {
		return m.startGuidedWizard()
	}
	m.wiz = wizard{active: true, step: wsDumpPick, serverIdx: idx, server: m.cfg.Servers[idx], op: wizOpRestore, db: db}
	conn, err := m.wiz.server.Conn()
	if err != nil {
		return m, m.fail("Invalid server", err)
	}
	m.wiz.conn = conn
	// The target database exists by definition; make sure it is in the
	// cached list so targetExists() resolves correctly.
	m.wiz.dbs = m.serverDBs[idx]
	if !m.wiz.targetExists() {
		m.wiz.dbs = append(append([]string{}, m.wiz.dbs...), db)
	}
	m.scr = screenWizard
	m.openDumpBrowser()
	return m, nil
}

// startRestoreForDump starts the restore flow with the dump file preset:
// pick the target server, then the target database.
func (m *Model) startRestoreForDump(path string) (tea.Model, tea.Cmd) {
	m.wiz = wizard{active: true, step: wsServer, serverIdx: -1, op: wizOpRestore, rsDump: path}
	m.wiz.pick = m.serverPicker()
	m.scr = screenWizard
	return m, nil
}

// startOpChoiceForDB opens the operation choice (backup/restore) for a
// database node, loading the database list first when needed.
func (m *Model) startOpChoiceForDB(idx int, db string) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.cfg.Servers) {
		return m.startGuidedWizard()
	}
	m.wiz = wizard{active: true, step: wsOperation, serverIdx: idx, server: m.cfg.Servers[idx], db: db}
	conn, err := m.wiz.server.Conn()
	if err != nil {
		return m, m.fail("Invalid server", err)
	}
	m.wiz.conn = conn
	m.wiz.dbs = m.serverDBs[idx]
	m.wiz.pick = operationPicker()
	m.scr = screenWizard
	if m.wiz.dbs == nil {
		// Database list not cached yet: load it, then show the operation step.
		m.wiz.step = wsServer
		return m, m.wizLoadDBs(wsOperation)
	}
	return m, nil
}

// wizLoadDBs loads the databases of the wizard's server and then enters
// afterStep. It opens the SSH tunnel first when configured.
func (m *Model) wizLoadDBs(afterStep wizStep) tea.Cmd {
	m.wiz.waitingDBs = true
	m.wiz.afterDBsStep = afterStep
	m.running = true
	m.runLabel = "loading databases…"
	m.runStart = time.Now()
	m.spinner = 0
	s := m.wiz.server
	if s.SSHAlias != "" {
		conn, err := s.Conn()
		if err == nil && !tunnel.IsUp(conn.Host, conn.Port) {
			m.runLabel = "opening SSH tunnel…"
			return tea.Batch(ensureTunnelCmd(m.wiz.serverIdx, s), spinnerTickCmd())
		}
	}
	return tea.Batch(listDBsCmd(m.wiz.serverIdx, s), spinnerTickCmd())
}

// ── wizard: pickers ──────────────────────────────────────────────────────────

func (m *Model) serverPicker() picker {
	items := make([]pickItem, 0, len(m.cfg.Servers)+2)
	for i, s := range m.cfg.Servers {
		hint := s.Label()
		if s.SSHAlias != "" {
			hint += " via SSH tunnel"
		}
		items = append(items, pickItem{label: s.Name, value: fmt.Sprintf("srv:%d", i), hint: hint})
	}
	items = append(items,
		pickItem{label: "Local default (localhost:5432)", value: "local", hint: "ephemeral, not saved"},
		pickItem{label: "Enter connection URI…", value: "__uri__", hint: "postgres://user:password@host:5432/dbname"},
	)
	return picker{title: "Select the PostgreSQL server", items: items}
}

// dbPicker builds the database picker for the wizard. includeNew adds the
// "create new database" entry (restore flows only).
func (m *Model) dbPicker() picker {
	items := make([]pickItem, 0, len(m.wiz.dbs)+1)
	for _, db := range m.wiz.dbs {
		items = append(items, pickItem{label: db, value: db})
	}
	if m.wiz.op == wizOpRestore {
		items = append(items, pickItem{label: "➕ Create a new database…", value: "__new__", hint: "the database is created before the restore"})
	}
	title := "Select the database to back up"
	if m.wiz.op == wizOpRestore {
		title = "Select the target database"
	}
	return picker{title: title, items: items}
}

func operationPicker() picker {
	return picker{title: "Select the operation", items: []pickItem{
		{label: "Backup this database…", value: "backup", hint: "dump the database to a file on disk (pg_dump)"},
		{label: "Restore into this database…", value: "restore", hint: "load a dump file into the database (pg_restore)"},
	}}
}

// ── wizard: step logic ───────────────────────────────────────────────────────

func (m *Model) handleWizardKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.wiz.step {
	case wsServer, wsDatabase, wsOperation:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			return m.cancelFlow()
		case "up", "k":
			m.wiz.pick.move(-1)
		case "down", "j":
			m.wiz.pick.move(1)
		case "left", "h":
			return m.wizBack()
		case "enter":
			return m.wizSelect()
		}
	case wsOptions:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			return m.cancelFlow()
		case "up", "k":
			if m.wiz.optCursor > 0 {
				m.wiz.optCursor--
			}
		case "down", "j":
			if m.wiz.optCursor < len(m.wiz.opts)-1 {
				m.wiz.optCursor++
			}
		case "left", "h":
			if f := m.curOptField(); f != nil && f.kind == optEnum {
				m.optCycle(f, -1)
				return m, nil
			}
			return m.wizBack()
		case "right", "l":
			if f := m.curOptField(); f != nil && f.kind == optEnum {
				m.optCycle(f, 1)
			}
		case "enter", " ":
			return m, m.optActivate()
		case "s":
			m.wiz.history = append(m.wiz.history, wsOptions)
			m.wiz.step = wsConfirm
		}
	case wsConfirm:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc", "left", "h":
			return m.wizBack()
		case "enter":
			return m.wizRun()
		}
	}
	return m, nil
}

// wizSelect handles enter on the server/database/operation pickers.
func (m *Model) wizSelect() (tea.Model, tea.Cmd) {
	it := m.wiz.pick.current()
	switch m.wiz.step {
	case wsServer:
		switch {
		case strings.HasPrefix(it.value, "srv:"):
			idx, _ := strconv.Atoi(strings.TrimPrefix(it.value, "srv:"))
			if idx < 0 || idx >= len(m.cfg.Servers) {
				return m, nil
			}
			m.wiz.serverIdx = idx
			m.wiz.server = m.cfg.Servers[idx]
		case it.value == "local":
			m.wiz.serverIdx = -1
			m.wiz.server = config.Server{Name: "local (ephemeral)", Host: "localhost", Port: "5432", User: "postgres"}
		case it.value == "__uri__":
			m.startInput(inpWizardURI, "postgres://user:password@host:5432/dbname", "")
			return m, nil
		default:
			return m, nil
		}
		conn, err := m.wiz.server.Conn()
		if err != nil {
			return m, m.fail("Invalid server", err)
		}
		m.wiz.conn = conn
		// Dump-initiated restore already has its dump; the database step
		// chooses the target. All other flows choose the source/target db.
		return m, m.wizLoadDBs(wsDatabase)
	case wsDatabase:
		if it.value == "__new__" {
			m.startInput(inpNewDBName, "name of the new database", "")
			return m, nil
		}
		m.wiz.db = it.value
		switch m.wiz.op {
		case wizOpNone:
			m.wiz.history = append(m.wiz.history, wsDatabase)
			m.wiz.step = wsOperation
			m.wiz.pick = operationPicker()
		case wizOpBackup:
			m.initBackup()
			m.wiz.history = append(m.wiz.history, wsDatabase)
			m.wiz.step = wsOptions
		case wizOpRestore:
			if m.wiz.rsDump == "" {
				m.wiz.history = append(m.wiz.history, wsDatabase)
				m.wiz.step = wsDumpPick
				m.openDumpBrowser()
			} else {
				m.initRestore()
				m.wiz.history = append(m.wiz.history, wsDatabase)
				m.wiz.step = wsOptions
			}
		}
	case wsOperation:
		if it.value == "backup" {
			m.wiz.op = wizOpBackup
			m.initBackup()
			m.wiz.history = append(m.wiz.history, wsOperation)
			m.wiz.step = wsOptions
		} else {
			m.wiz.op = wizOpRestore
			if m.wiz.rsDump == "" {
				m.wiz.history = append(m.wiz.history, wsOperation)
				m.wiz.step = wsDumpPick
				m.openDumpBrowser()
			} else {
				m.initRestore()
				m.wiz.history = append(m.wiz.history, wsOperation)
				m.wiz.step = wsOptions
			}
		}
	}
	return m, nil
}

// wizBack navigates one step back using the history stack.
func (m *Model) wizBack() (tea.Model, tea.Cmd) {
	if len(m.wiz.history) == 0 {
		return m.cancelFlow()
	}
	prev := m.wiz.history[len(m.wiz.history)-1]
	m.wiz.history = m.wiz.history[:len(m.wiz.history)-1]
	m.wiz.step = prev
	switch prev {
	case wsServer:
		m.wiz.pick = m.serverPicker()
	case wsDatabase:
		m.wiz.pick = m.dbPicker()
	case wsOperation:
		m.wiz.pick = operationPicker()
	case wsOptions:
		// options are rebuilt on entry; keep the current ones
	}
	return m, nil
}

func (m *Model) cancelFlow() (tea.Model, tea.Cmd) {
	m.wiz.active = false
	m.browser = nil
	m.browserPurpose = bpNone
	m.scr = screenTree
	m.input.Blur()
	m.inputPurpose = inpNone
	m.setStatus("canceled", false)
	return m, statusClearCmd()
}

// ── wizard: backup / restore initialization ─────────────────────────────────

// initBackup prepares the backup options form with reasonable defaults.
func (m *Model) initBackup() {
	m.wiz.bkDir = m.cfg.BackupDir
	tmpl := naming.Template(m.wiz.db)
	if tmpl == "" {
		tmpl = naming.DefaultTemplate("")
	}
	m.wiz.bkTemplate = tmpl
	m.wiz.bkFile = m.proposeDumpName()
	m.wiz.bkOpts = pg.DumpOptions{Compression: -1}
	if strings.Contains(tmpl, "{seq}") {
		m.wiz.seqDB = m.wiz.db
	} else {
		m.wiz.seqDB = ""
	}
	m.wiz.opts = buildBackupOpts()
	m.wiz.optCursor = 0
}

// proposeDumpName renders the default dump file name from the template.
func (m *Model) proposeDumpName() string {
	seq := naming.Seq(m.wiz.db) + 1
	return naming.Render(m.wiz.bkTemplate, m.wiz.db, "", time.Now(), seq)
}

// initRestore prepares the restore options form with reasonable defaults.
func (m *Model) initRestore() {
	m.wiz.rsOpts = pg.RestoreOptions{
		NoOwner:           true,
		NoPrivileges:      true,
		SingleTransaction: true,
		Jobs:              -1,
	}
	m.wiz.rsModeIdx = 0
	m.wiz.opts = buildRestoreOpts(m.wiz.targetExists())
	m.wiz.optCursor = 0
}

// ── wizard: options form ─────────────────────────────────────────────────────

func (m *Model) curOptField() *optField {
	if m.wiz.optCursor < 0 || m.wiz.optCursor >= len(m.wiz.opts) {
		return nil
	}
	return &m.wiz.opts[m.wiz.optCursor]
}

func boolStr(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// optDisplayValue resolves the current display value of an options row.
func (m *Model) optDisplayValue(f *optField) string {
	w := &m.wiz
	switch f.key {
	case "bkFormat":
		return "custom (pg_dump -F c)"
	case "bkDir":
		return w.bkDir
	case "bkFile":
		return w.bkFile
	case "bkTemplate":
		return w.bkTemplate
	case "bkCompression":
		if w.bkOpts.Compression < 0 {
			return "default"
		}
		return strconv.Itoa(w.bkOpts.Compression)
	case "bkSchemaOnly":
		return boolStr(w.bkOpts.SchemaOnly)
	case "bkDataOnly":
		return boolStr(w.bkOpts.DataOnly)
	case "bkNoOwner":
		return boolStr(w.bkOpts.NoOwner)
	case "bkNoPrivileges":
		return boolStr(w.bkOpts.NoPrivileges)
	case "rsDump":
		return w.rsDump
	case "rsTarget":
		return fmt.Sprintf("%s  on %s", w.db, w.server.Name)
	case "rsMode":
		if !w.targetExists() {
			return "create new database"
		}
		if w.rsModeIdx == 1 {
			return "drop & recreate first"
		}
		return "into existing database"
	case "rsClean":
		return boolStr(w.rsOpts.Clean)
	case "rsIfExists":
		return boolStr(w.rsOpts.IfExists)
	case "rsSingleTx":
		return boolStr(w.rsOpts.SingleTransaction)
	case "rsExitOnError":
		return boolStr(w.rsOpts.ExitOnError)
	case "rsNoOwner":
		return boolStr(w.rsOpts.NoOwner)
	case "rsNoPrivileges":
		return boolStr(w.rsOpts.NoPrivileges)
	case "rsJobs":
		if w.rsOpts.Jobs < 0 {
			return "default"
		}
		return strconv.Itoa(w.rsOpts.Jobs)
	}
	return ""
}

// optActivate handles enter/space on an options row.
func (m *Model) optActivate() tea.Cmd {
	f := m.curOptField()
	if f == nil {
		return nil
	}
	switch f.kind {
	case optBool:
		m.optToggle(f.key)
		return nil
	case optEnum:
		m.optCycle(f, 1)
		return nil
	case optText:
		m.startInput(inpOptText, f.label, m.optDisplayValue(f))
		return nil
	case optDir:
		m.browser = newFileBrowser("Select output directory", m.wiz.bkDir, browseDir, "")
		m.browserPurpose = bpBkDir
		return nil
	case optFile:
		m.openDumpBrowser()
		return nil
	}
	return nil
}

// optToggle flips a boolean option.
func (m *Model) optToggle(key string) {
	w := &m.wiz
	switch key {
	case "bkSchemaOnly":
		w.bkOpts.SchemaOnly = !w.bkOpts.SchemaOnly
	case "bkDataOnly":
		w.bkOpts.DataOnly = !w.bkOpts.DataOnly
	case "bkNoOwner":
		w.bkOpts.NoOwner = !w.bkOpts.NoOwner
	case "bkNoPrivileges":
		w.bkOpts.NoPrivileges = !w.bkOpts.NoPrivileges
	case "rsClean":
		w.rsOpts.Clean = !w.rsOpts.Clean
	case "rsIfExists":
		w.rsOpts.IfExists = !w.rsOpts.IfExists
	case "rsSingleTx":
		w.rsOpts.SingleTransaction = !w.rsOpts.SingleTransaction
	case "rsExitOnError":
		w.rsOpts.ExitOnError = !w.rsOpts.ExitOnError
	case "rsNoOwner":
		w.rsOpts.NoOwner = !w.rsOpts.NoOwner
	case "rsNoPrivileges":
		w.rsOpts.NoPrivileges = !w.rsOpts.NoPrivileges
	}
}

// optCycle cycles an enum option by direction d (+1/-1).
func (m *Model) optCycle(f *optField, d int) {
	w := &m.wiz
	cycle := func(cur int, vals []int) int {
		i := 0
		for j, v := range vals {
			if v == cur {
				i = j
				break
			}
		}
		return vals[(i+d+len(vals))%len(vals)]
	}
	switch f.key {
	case "bkCompression":
		w.bkOpts.Compression = cycle(w.bkOpts.Compression, []int{-1, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9})
	case "rsJobs":
		w.rsOpts.Jobs = cycle(w.rsOpts.Jobs, []int{-1, 1, 2, 4, 8})
	case "rsMode":
		if w.targetExists() {
			w.rsModeIdx = (w.rsModeIdx + d + 2) % 2
		}
	}
}

// ── wizard: file browser ─────────────────────────────────────────────────────

func (m *Model) openDumpBrowser() {
	start := m.cfg.BackupDir
	if m.wiz.rsDump != "" {
		start = filepath.Dir(m.wiz.rsDump)
	}
	m.browser = newFileBrowser("Select the dump file to restore", start, browseFile, ".dump")
	m.browserPurpose = bpRsDump
}

func (m *Model) handleBrowserKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	b := m.browser
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.wiz.active && m.wiz.step == wsDumpPick {
			return m.cancelFlow()
		}
		// Browser opened from the options form: just close it.
		m.browser = nil
		m.browserPurpose = bpNone
		return m, nil
	case "up", "k":
		b.move(-1)
	case "down", "j":
		b.move(1)
	case "left", "h", "backspace":
		b.up()
	case " ":
		if b.mode == browseDir {
			return m, m.onBrowserPick(b.dir)
		}
	case "enter":
		picked, done := b.enter()
		if done {
			return m, m.onBrowserPick(picked)
		}
	}
	return m, nil
}

// onBrowserPick applies the picked path to the wizard state and returns the
// follow-up command, if any.
func (m *Model) onBrowserPick(path string) tea.Cmd {
	m.browser = nil
	switch m.browserPurpose {
	case bpBkDir:
		m.wiz.bkDir = path
		m.browserPurpose = bpNone
		return nil
	case bpRsDump:
		m.browserPurpose = bpNone
		m.wiz.rsDump = path
		if m.wiz.db == "" {
			// Target database not chosen yet: pick it now, loading the
			// database list first when it is not cached.
			m.wiz.history = append(m.wiz.history, wsDumpPick)
			if m.wiz.dbs == nil && m.wiz.serverIdx >= 0 {
				m.wiz.step = wsServer
				return m.wizLoadDBs(wsDatabase)
			}
			m.wiz.step = wsDatabase
			m.wiz.pick = m.dbPicker()
			return nil
		}
		m.initRestore()
		m.wiz.history = append(m.wiz.history, wsDumpPick)
		m.wiz.step = wsOptions
		return nil
	}
	return nil
}

// ── wizard: confirm & run ────────────────────────────────────────────────────

// wizRun executes the configured operation with live log streaming.
func (m *Model) wizRun() (tea.Model, tea.Cmd) {
	w := &m.wiz
	var label string
	var cmd tea.Cmd
	if w.op == wizOpBackup {
		if err := os.MkdirAll(w.bkDir, 0o755); err != nil {
			return m, m.fail("Backup directory not available", err)
		}
		label = "Backup · " + w.db
		cmd = streamDumpCmd(m.cfg, w.conn, w.db, w.bkDir, w.bkFile, w.bkOpts, w.seqDB)
	} else {
		label = "Restore · " + w.db
		cmd = streamRestoreCmd(m.cfg, w.conn, w.rsDump, w.db, w.restoreMode(), w.rsOpts)
	}
	m.wiz.active = false
	m.scr = screenTree
	return m, m.startStream(label, cmd)
}

// startStream marks the model as running and returns the batch of the
// operation command and the spinner ticker.
func (m *Model) startStream(label string, cmd tea.Cmd) tea.Cmd {
	m.running = true
	m.streaming = true
	m.runLabel = label
	m.runStart = time.Now()
	m.spinner = 0
	m.logLines = m.logLines[:0]
	return tea.Batch(cmd, spinnerTickCmd())
}

// ── shared text input ────────────────────────────────────────────────────────

func (m *Model) startInput(p inputPurpose, placeholder, val string) {
	m.inputPurpose = p
	m.input.SetValue(val)
	m.input.Placeholder = placeholder
	m.input.CursorEnd()
	m.input.Focus()
}

func (m *Model) handleInputKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.input.Blur()
		m.inputPurpose = inpNone
		return m, nil
	case "enter":
		val := strings.TrimSpace(m.input.Value())
		m.input.Blur()
		p := m.inputPurpose
		m.inputPurpose = inpNone
		return m.submitInput(p, val)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *Model) submitInput(p inputPurpose, val string) (tea.Model, tea.Cmd) {
	switch p {
	case inpServerURI:
		srv, err := parseServerInput(val)
		if err != nil {
			return m, m.fail("Invalid server", err)
		}
		m.running = true
		m.runLabel = "testing connection…"
		m.runStart = time.Now()
		m.spinner = 0
		return m, tea.Batch(testConnCmd("add", srv.Name, srv), spinnerTickCmd())
	case inpWizardURI:
		srv, err := parseServerInput(val)
		if err != nil {
			return m, m.fail("Invalid server", err)
		}
		m.running = true
		m.runLabel = "testing connection…"
		m.runStart = time.Now()
		m.spinner = 0
		return m, tea.Batch(testConnCmd("wizard", srv.Name, srv), spinnerTickCmd())
	case inpNewDBName:
		if val == "" {
			return m, nil
		}
		if !pg.ValidIdent(val) {
			return m, m.fail("Invalid name", fmt.Errorf("use letters, digits, '-', '_' or '.' (no quotes or spaces)"))
		}
		m.wiz.db = val
		if m.wiz.rsDump == "" {
			m.wiz.history = append(m.wiz.history, wsDatabase)
			m.wiz.step = wsDumpPick
			m.openDumpBrowser()
		} else {
			m.initRestore()
			m.wiz.history = append(m.wiz.history, wsDatabase)
			m.wiz.step = wsOptions
		}
	case inpOptText:
		f := m.curOptField()
		if f == nil {
			return m, nil
		}
		switch f.key {
		case "bkFile":
			name := naming.Sanitize(val)
			if name == "" {
				return m, nil
			}
			if !strings.HasSuffix(name, ".dump") {
				name += ".dump"
			}
			m.wiz.bkFile = name
		case "bkTemplate":
			if err := naming.SetTemplate(m.wiz.db, val); err != nil {
				return m, m.fail("Could not save template", err)
			}
			m.wiz.bkTemplate = val
			if m.wiz.bkTemplate == "" {
				m.wiz.bkTemplate = naming.DefaultTemplate("")
			}
			m.wiz.bkFile = m.proposeDumpName()
			if strings.Contains(m.wiz.bkTemplate, "{seq}") {
				m.wiz.seqDB = m.wiz.db
			} else {
				m.wiz.seqDB = ""
			}
			m.setStatus("✓ template saved for '"+m.wiz.db+"'", false)
			return m, statusClearCmd()
		}
	}
	return m, nil
}

// parseServerInput parses user input into a server: either a libpq URI
// (postgres://...) or a plain host name (with optional :port).
func parseServerInput(val string) (config.Server, error) {
	val = strings.TrimSpace(val)
	if val == "" {
		return config.Server{}, fmt.Errorf("empty input")
	}
	var srv config.Server
	if strings.Contains(val, "://") {
		conn, err := config.ParseURI(val)
		if err != nil {
			return srv, err
		}
		srv = config.Server{Name: conn.Host, URI: val}
	} else {
		host, port := val, ""
		if i := strings.LastIndex(val, ":"); i > 0 {
			host, port = val[:i], val[i+1:]
		}
		if !pg.ValidHost(host) {
			return srv, fmt.Errorf("invalid host: %q", host)
		}
		if port != "" && !pg.ValidPort(port) {
			return srv, fmt.Errorf("invalid port: %q", port)
		}
		srv = config.Server{Name: host, Host: host, Port: port, User: "postgres"}
	}
	if srv.Name == "" {
		srv.Name = "server"
	}
	return srv, nil
}

// serverIndexByName returns the index of a configured server by name, or -1.
func (m *Model) serverIndexByName(name string) int {
	for i, s := range m.cfg.Servers {
		if s.Name == name {
			return i
		}
	}
	return -1
}

// ── helpers ──────────────────────────────────────────────────────────────────

func (m *Model) fail(title string, err error) tea.Cmd {
	m.errTitle = title
	m.errText = err.Error()
	m.modal = modalError
	m.running = false
	return nil
}

func (m *Model) setStatus(s string, isErr bool) {
	m.status = s
	m.statusErr = isErr
}
