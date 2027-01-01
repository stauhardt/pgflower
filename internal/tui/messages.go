package tui

import (
	"time"

	"github.com/stauhardt/pgflower/internal/backups"
	"github.com/stauhardt/pgflower/internal/config"
	"github.com/stauhardt/pgflower/internal/pg"
)

// timers
type (
	tickMsg        time.Time
	spinnerTickMsg time.Time
	statusClearMsg struct{}
)

// scanDoneMsg carries the result of scanning the backup directory.
type scanDoneMsg struct {
	folders []backups.Folder
	err     error
}

// serverStatus is the health of one configured server.
type serverStatus struct {
	idx      int
	ok       bool
	version  string
	err      string
	tunnelUp bool
}

// serversStatusMsg carries the health probe of all configured servers.
type serversStatusMsg struct {
	results []serverStatus
}

// dbsLoadedMsg carries a database list for a server (tree expansion or
// wizard step).
type dbsLoadedMsg struct {
	idx int
	dbs []string
	err error
}

// dbInfo is the cached detail information about one database.
type dbInfo struct {
	size   string
	tables int
	err    string
}

// dbInfoMsg carries the detail information for one database.
type dbInfoMsg struct {
	serverIdx int
	db        string
	info      dbInfo
}

// tunnelEnsuredMsg reports the result of opening an SSH tunnel.
type tunnelEnsuredMsg struct {
	idx int
	err error
}

// connTestMsg reports the result of a connection test. purpose is one of
// "probe" (key t), "add" (add-server flow) or "wizard" (URI entry inside
// the wizard); server carries the candidate for the latter two.
type connTestMsg struct {
	purpose string
	label   string
	version string
	err     error
	server  config.Server
}

// logEvent is one item streamed from a running pg_dump / pg_restore: either
// a progress line, or the terminal result (done=true).
type logEvent struct {
	line       string
	done       bool
	kind       string // "dump" | "restore"
	target     string
	seqDB      string // database whose {seq} counter should advance (dump)
	dumpRes    pg.DumpResult
	restoreRes pg.RestoreResult
	err        error
}

// logEventMsg delivers a logEvent into the Bubble Tea update loop.
type logEventMsg logEvent

// streamStartedMsg hands the model the channel to pull log events from.
type streamStartedMsg struct {
	ch chan logEvent
}

type verifyDoneMsg struct {
	path string
	res  pg.VerifyResult
}

type deleteDoneMsg struct {
	name string
	err  error
}
