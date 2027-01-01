package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/stauhardt/pgflower/internal/backups"
	"github.com/stauhardt/pgflower/internal/config"
)

// ── text helpers ─────────────────────────────────────────────────────────────

// truncate shortens s to at most w visible cells, appending an ellipsis.
func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	var b strings.Builder
	width := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if width+rw > w-1 {
			break
		}
		b.WriteRune(r)
		width += rw
	}
	return b.String() + "…"
}

// truncateLeft shortens s from the left, keeping the tail (for paths).
func truncateLeft(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		tail := string(runes[i:])
		if lipgloss.Width(tail) <= w-1 {
			return "…" + tail
		}
	}
	return "…"
}

// padLine pads s with spaces to exactly w visible cells (truncating if longer).
func padLine(s string, w int) string {
	s = truncate(s, w)
	if diff := w - lipgloss.Width(s); diff > 0 {
		return s + strings.Repeat(" ", diff)
	}
	return s
}

// wrapText word-wraps s to lines of at most w visible cells, honoring \n.
func wrapText(s string, w int) []string {
	if w < 8 {
		w = 8
	}
	var lines []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			lines = append(lines, "")
			continue
		}
		cur := words[0]
		for _, word := range words[1:] {
			if lipgloss.Width(cur)+1+lipgloss.Width(word) > w {
				lines = append(lines, cur)
				cur = word
			} else {
				cur += " " + word
			}
		}
		lines = append(lines, cur)
	}
	return lines
}

// humanSize formats a byte count as a short human-readable string.
func humanSize(b int64) string {
	const u = 1024
	if b < u {
		return fmt.Sprintf("%dB", b)
	}
	div, exp := int64(u), 0
	for n := b / u; n >= u; n /= u {
		div *= u
		exp++
	}
	return fmt.Sprintf("%.1f%cB", float64(b)/float64(div), "KMGTPE"[exp])
}

// windowBounds returns the [start, end) window of total rows that keeps the
// cursor visible within a window of win rows.
func windowBounds(cursor, total, win int) (int, int) {
	if win <= 0 || total <= win {
		return 0, total
	}
	start := cursor - win/2
	if start < 0 {
		start = 0
	}
	if start+win > total {
		start = total - win
	}
	return start, start + win
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// ── top-level View ───────────────────────────────────────────────────────────

func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return "pgflower — waiting for the terminal size…"
	}
	switch {
	case m.modal != modalNone:
		return m.renderModal()
	case m.running:
		return m.renderRun()
	case m.browser != nil:
		return m.renderBrowser()
	case m.wiz.active:
		return m.renderWizard()
	default:
		return m.renderTree()
	}
}

// ── tree screen ──────────────────────────────────────────────────────────────

func (m *Model) renderTree() string {
	statusH := 0
	if m.status != "" {
		statusH = 1
	}
	bodyH := m.height - 2 - statusH
	if bodyH < 3 {
		bodyH = 3
	}
	leftW := m.width * 35 / 100
	if leftW < 30 {
		leftW = 30
	}
	if leftW > 55 {
		leftW = 55
	}
	if leftW > m.width-24 {
		leftW = max(20, m.width-24)
	}
	rightW := m.width - leftW

	var b strings.Builder
	b.WriteString(m.renderHeader())
	b.WriteByte('\n')
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top,
		m.renderNavPane(leftW, bodyH),
		m.renderDetailsPane(rightW, bodyH),
	))
	b.WriteByte('\n')
	b.WriteString(m.renderTreeFooter())
	if m.status != "" {
		b.WriteByte('\n')
		b.WriteString(m.renderStatusLine())
	}
	return b.String()
}

func (m *Model) renderHeader() string {
	parts := []string{"pgflower"}
	for i, s := range m.cfg.Servers {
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
		parts = append(parts, fmt.Sprintf("%s %s", s.Name, badge))
	}
	parts = append(parts, fmt.Sprintf("%d backup(s)", backups.Total(m.folders)))
	parts = append(parts, time.Now().Format("15:04:05"))
	line := truncate(strings.Join(parts, "  ·  "), m.width-2)
	return headerStyle.Render(padLine(line, m.width-2))
}

func (m *Model) renderTreeFooter() string {
	keys := "↑↓ navigate · enter open · ←→ collapse/expand · w wizard · b backup · r restore · v verify · d delete · t test · o tunnel · a add server · ^r refresh · ? help · q quit"
	return footerStyle.Render(padLine(truncate(keys, m.width-2), m.width-2))
}

func (m *Model) renderStatusLine() string {
	st := detailValueStyle
	if m.statusErr {
		st = errStyle
	}
	return st.Render(padLine(truncate(m.status, m.width), m.width))
}

// renderNavPane renders the left navigation tree panel. w and h are the
// panel's total dimensions including border and padding.
func (m *Model) renderNavPane(w, h int) string {
	innerW := max(10, w-4)
	innerH := max(1, h-2)
	lines := []string{panelTitleStyle.Render("Navigation")}
	win := innerH - 1
	if win < 1 {
		win = 1
	}
	total := len(m.nodes)
	start, end := windowBounds(m.cursor, total, win)
	for i := start; i < end && len(lines) < innerH; i++ {
		lines = append(lines, m.renderTreeRow(m.nodes[i], i == m.cursor, innerW))
	}
	if (start > 0 || end < total) && len(lines) < innerH {
		lines = append(lines, dimStyle.Render(truncate(fmt.Sprintf("… %d/%d ↑↓", m.cursor+1, total), innerW)))
	}
	content := strings.Join(lines, "\n")
	return panelStyleActive.Width(w).Height(h).Render(content)
}

func (m *Model) renderTreeRow(n treeNode, selected bool, w int) string {
	indent := strings.Repeat("  ", n.depth)
	glyph := "  "
	if n.expandKey != "" {
		if n.expanded {
			glyph = "▾ "
		} else {
			glyph = "▸ "
		}
	}
	label := n.label
	if n.kind == nkDump && n.folderIdx >= 0 && n.folderIdx < len(m.folders) {
		f := m.folders[n.folderIdx]
		if n.dumpIdx >= 0 && n.dumpIdx < len(f.Dumps) {
			if f.Dumps[n.dumpIdx].Valid {
				label = "✓ " + label
			} else {
				label = "✗ " + label
			}
		}
	}
	plain := truncate(indent+glyph+label, w)
	if selected {
		// Selected rows: plain text + padding, wrapped in one style (avoids
		// nested ANSI sequences that break the reset).
		return rowSelectedStyle.Render(padLine(plain, w))
	}
	var st lipgloss.Style
	switch n.kind {
	case nkServersRoot, nkBackupsRoot:
		st = treeRootStyle
	case nkServer:
		st = treeServerStyle
	case nkDatabase:
		st = treeDBStyle
	case nkFolder:
		st = treeFolderStyle
	case nkDump:
		st = treeDumpStyle
	default:
		st = dimStyle
	}
	return st.Render(plain)
}

// ── details pane ─────────────────────────────────────────────────────────────

func detailRow(label, value string, w int) string {
	return detailLabelStyle.Render(truncate(label, 14)) + detailValueStyle.Render(truncate(value, max(8, w-14)))
}

func actionLine(key, desc string, w int) string {
	k := fmt.Sprintf("%-8s", truncate(key, 8))
	return footerKeyStyle.Render(k) + footerDescStyle.Render(truncate(desc, max(8, w-8)))
}

func (m *Model) renderDetailsPane(w, h int) string {
	innerW := max(10, w-4)
	innerH := max(1, h-2)
	lines := []string{panelTitleStyle.Render("Details")}
	n := m.curNode()
	if n == nil {
		lines = append(lines, dimStyle.Render("No selection"))
	} else {
		lines = append(lines, m.detailLines(n, innerW)...)
	}
	if len(lines) > innerH {
		lines = lines[:innerH]
	}
	content := strings.Join(lines, "\n")
	return panelStyle.Width(w).Height(h).Render(content)
}

func (m *Model) detailLines(n *treeNode, w int) []string {
	switch n.kind {
	case nkServersRoot:
		return []string{
			sectionTitleStyle.Render("Servers"),
			"",
			detailRow("Configured", fmt.Sprintf("%d", len(m.cfg.Servers)), w),
			detailRow("Config file", truncateLeft(config.Path(), max(8, w-14)), w),
			"",
			sectionTitleStyle.Render("Actions"),
			actionLine("a", "Add a server (URI or host)", w),
			actionLine("w", "Open the guided wizard", w),
			actionLine("enter", "Expand / collapse", w),
		}
	case nkServer:
		if n.serverIdx < 0 || n.serverIdx >= len(m.cfg.Servers) {
			return []string{dimStyle.Render("Unknown server")}
		}
		s := m.cfg.Servers[n.serverIdx]
		conn, _ := s.Conn()
		status := dimStyle.Render("· status unknown")
		switch {
		case m.serverOK[n.serverIdx]:
			status = okStyle.Render("✓ reachable — PostgreSQL " + m.serverVer[n.serverIdx])
		case s.SSHAlias != "" && !m.tunnelUp[n.serverIdx]:
			status = warnStyle.Render("○ SSH tunnel closed")
		case m.serverErr[n.serverIdx] != "":
			status = errStyle.Render("✗ " + truncate(m.serverErr[n.serverIdx], max(8, w-14)))
		}
		alias := s.SSHAlias
		if alias == "" {
			alias = "—"
		}
		lines := []string{
			sectionTitleStyle.Render(s.Name),
			"",
			detailRow("Host", conn.Host, w),
			detailRow("Port", conn.Port, w),
			detailRow("User", conn.User, w),
			detailRow("SSH alias", alias, w),
			detailRow("Status", status, w),
			"",
			sectionTitleStyle.Render("Actions"),
			actionLine("enter", "Show databases", w),
			actionLine("t", "Test connection", w),
		}
		if s.SSHAlias != "" {
			lines = append(lines, actionLine("o", "Open / close SSH tunnel", w))
		}
		lines = append(lines,
			actionLine("b", "Backup…", w),
			actionLine("r", "Restore…", w),
		)
		return lines
	case nkDatabase:
		serverName := "?"
		if n.serverIdx >= 0 && n.serverIdx < len(m.cfg.Servers) {
			serverName = m.cfg.Servers[n.serverIdx].Name
		}
		size, tables := "loading…", "…"
		if info, ok := m.dbInfoCache[fmt.Sprintf("%d:%s", n.serverIdx, n.db)]; ok {
			if info.err != "" {
				size = truncate(info.err, max(8, w-14))
			} else {
				size = info.size
				tables = strconv.Itoa(info.tables)
			}
		}
		return []string{
			sectionTitleStyle.Render(n.db),
			"",
			detailRow("Database", n.db, w),
			detailRow("Server", serverName, w),
			detailRow("Size", sizeStyle.Render(size), w),
			detailRow("Tables", tables, w),
			"",
			sectionTitleStyle.Render("Actions"),
			actionLine("enter", "Choose operation", w),
			actionLine("b", "Backup this database…", w),
			actionLine("r", "Restore into this database…", w),
		}
	case nkBackupsRoot:
		var totalBytes int64
		for _, f := range m.folders {
			for _, d := range f.Dumps {
				totalBytes += d.SizeBytes
			}
		}
		return []string{
			sectionTitleStyle.Render("Backups"),
			"",
			detailRow("Directory", truncateLeft(m.cfg.BackupDir, max(8, w-14)), w),
			detailRow("Dump files", fmt.Sprintf("%d", backups.Total(m.folders)), w),
			detailRow("Total size", sizeStyle.Render(humanSize(totalBytes)), w),
			"",
			sectionTitleStyle.Render("Actions"),
			actionLine("^r", "Rescan the backup directory", w),
			actionLine("w", "Open the guided wizard", w),
		}
	case nkFolder:
		if n.folderIdx < 0 || n.folderIdx >= len(m.folders) {
			return []string{dimStyle.Render("(no backups yet)")}
		}
		f := m.folders[n.folderIdx]
		var totalBytes int64
		newest := "—"
		for _, d := range f.Dumps {
			totalBytes += d.SizeBytes
		}
		if len(f.Dumps) > 0 {
			newest = f.Dumps[0].ModTime.Format("2006-01-02 15:04")
		}
		return []string{
			sectionTitleStyle.Render(f.Name),
			"",
			detailRow("Path", truncateLeft(f.Path, max(8, w-14)), w),
			detailRow("Dumps", fmt.Sprintf("%d", len(f.Dumps)), w),
			detailRow("Total size", sizeStyle.Render(humanSize(totalBytes)), w),
			detailRow("Newest", dateStyle.Render(newest), w),
			"",
			sectionTitleStyle.Render("Actions"),
			actionLine("enter", "Expand / collapse", w),
		}
	case nkDump:
		if n.folderIdx < 0 || n.folderIdx >= len(m.folders) {
			return []string{dimStyle.Render("Unknown dump")}
		}
		f := m.folders[n.folderIdx]
		if n.dumpIdx < 0 || n.dumpIdx >= len(f.Dumps) {
			return []string{dimStyle.Render("Unknown dump")}
		}
		d := f.Dumps[n.dumpIdx]
		status := statusGlyph(d.Valid) + " " + detailValueStyle.Render("valid")
		if !d.Valid {
			status = statusGlyph(false) + " " + errStyle.Render("corrupt or unreadable")
		}
		return []string{
			sectionTitleStyle.Render(d.Name),
			"",
			detailRow("Path", truncateLeft(d.Path, max(8, w-14)), w),
			detailRow("Size", sizeStyle.Render(humanSize(d.SizeBytes)), w),
			detailRow("Created", dateStyle.Render(d.ModTime.Format("2006-01-02 15:04")), w),
			detailRow("Objects", strconv.Itoa(d.Objects), w),
			detailRow("Status", status, w),
			"",
			sectionTitleStyle.Render("Actions"),
			actionLine("enter", "Restore this dump…", w),
			actionLine("v", "Verify integrity", w),
			actionLine("r", "Restore this dump…", w),
			actionLine("d", "Delete…", w),
		}
	default:
		return []string{dimStyle.Render("Nothing to show here yet.")}
	}
}

// ── wizard ───────────────────────────────────────────────────────────────────

func (m *Model) renderWizard() string {
	innerW := max(20, min(m.width-8, 100))
	lines := []string{
		brandStyle.Render("pgflower") + dimStyle.Render("  —  guided wizard"),
		"",
		m.renderCrumb(),
		"",
	}
	switch m.wiz.step {
	case wsServer, wsDatabase, wsOperation:
		lines = append(lines, m.renderPickerLines(innerW)...)
	case wsOptions:
		lines = append(lines, m.renderOptionsLines(innerW)...)
	case wsConfirm:
		lines = append(lines, m.renderConfirmLines(innerW)...)
	case wsDumpPick:
		lines = append(lines, dimStyle.Render("Opening the file browser…"))
	}
	if m.input.Focused() {
		lines = append(lines, "", m.input.View())
	}
	lines = append(lines, "", m.wizardFooter(innerW))
	if len(lines) > m.height-2 {
		lines = lines[:m.height-2]
	}
	content := strings.Join(lines, "\n")
	return panelStyle.Width(m.width).Height(m.height).Render(content)
}

func (m *Model) renderCrumb() string {
	steps := []struct {
		id   wizStep
		name string
	}{
		{wsServer, "Server"},
		{wsDatabase, "Database"},
		{wsOperation, "Operation"},
		{wsDumpPick, "Dump file"},
		{wsOptions, "Options"},
		{wsConfirm, "Confirm"},
	}
	var b strings.Builder
	for i, s := range steps {
		if i > 0 {
			b.WriteString(crumbStyle.Render(" ─ "))
		}
		if s.id == m.wiz.step {
			b.WriteString(crumbActiveStyle.Render("[" + s.name + "]"))
		} else {
			b.WriteString(crumbStyle.Render(s.name))
		}
	}
	return b.String()
}

func (m *Model) renderPickerLines(w int) []string {
	p := m.wiz.pick
	lines := []string{panelTitleStyle.Render(p.title), ""}
	win := max(3, m.height-14)
	start, end := windowBounds(p.cursor, len(p.items), win)
	for i := start; i < end; i++ {
		it := p.items[i]
		if i == p.cursor {
			plain := truncate(it.label+"  "+it.hint, w)
			lines = append(lines, rowSelectedStyle.Render(padLine(plain, w)))
			continue
		}
		line := optLabelStyle.Render(truncate(it.label, w))
		if it.hint != "" {
			hintW := max(8, w-lipgloss.Width(it.label)-2)
			line += pickHintStyle.Render("  " + truncate(it.hint, hintW))
		}
		lines = append(lines, line)
	}
	if len(p.items) == 0 {
		lines = append(lines, dimStyle.Render("(no entries)"))
	}
	if start > 0 || end < len(p.items) {
		lines = append(lines, dimStyle.Render(fmt.Sprintf("… %d/%d ↑↓", p.cursor+1, len(p.items))))
	}
	return lines
}

func (m *Model) renderOptionsLines(w int) []string {
	lines := []string{panelTitleStyle.Render("Options"), ""}
	for i := range m.wiz.opts {
		f := &m.wiz.opts[i]
		val := m.optDisplayValue(f)
		label := fmt.Sprintf("%-22s", truncate(f.label, 22))
		if i == m.wiz.optCursor {
			plain := truncate(label+" "+val, w)
			lines = append(lines, rowSelectedStyle.Render(padLine(plain, w)))
			continue
		}
		valueStyle := optValueStyle
		if f.kind == optInfo {
			valueStyle = dimStyle
		}
		lines = append(lines, optLabelStyle.Render(label)+valueStyle.Render(truncate(val, max(8, w-23))))
	}
	lines = append(lines, "")
	if f := m.curOptField(); f != nil {
		for _, l := range wrapText(f.explain, w) {
			lines = append(lines, explainStyle.Render(l))
		}
	}
	return lines
}

func (m *Model) renderConfirmLines(w int) []string {
	wz := &m.wiz
	row := func(label, value string) string {
		return detailLabelStyle.Render(truncate(label, 14)) + detailValueStyle.Render(truncate(value, max(8, w-14)))
	}
	lines := []string{panelTitleStyle.Render("Confirm"), ""}
	if wz.op == wizOpBackup {
		lines = append(lines,
			row("Operation", "Backup"),
			row("Server", wz.server.Name),
			row("Database", wz.db),
			row("Directory", truncateLeft(wz.bkDir, max(8, w-14))),
			row("File", wz.bkFile),
			row("Compression", m.optDisplayValue(&optField{key: "bkCompression"})),
			row("Schema only", boolStr(wz.bkOpts.SchemaOnly)),
			row("Data only", boolStr(wz.bkOpts.DataOnly)),
		)
	} else {
		lines = append(lines,
			row("Operation", "Restore"),
			row("Server", wz.server.Name),
			row("Dump file", truncateLeft(wz.rsDump, max(8, w-14))),
			row("Target DB", wz.db),
			row("Target mode", wz.restoreMode()),
			row("Clean", boolStr(wz.rsOpts.Clean)),
			row("Single tx", boolStr(wz.rsOpts.SingleTransaction)),
			row("Exit on error", boolStr(wz.rsOpts.ExitOnError)),
		)
		if wz.restoreMode() == "replace" {
			lines = append(lines, "")
			for _, l := range wrapText("WARNING: drop & recreate permanently deletes all current data in the target database before restoring.", w) {
				lines = append(lines, modalDangerStyle.Render(l))
			}
		}
	}
	lines = append(lines, "", dimStyle.Render("enter run · ← back · esc cancel"))
	return lines
}

func (m *Model) wizardFooter(w int) string {
	var keys string
	switch m.wiz.step {
	case wsServer, wsDatabase, wsOperation:
		keys = "↑↓ select · enter confirm · ← back · esc cancel"
	case wsOptions:
		keys = "↑↓ field · enter edit/toggle · ←→ cycle · s continue · ← back · esc cancel"
	case wsConfirm:
		keys = "enter run · ← back · esc cancel"
	default:
		keys = "esc cancel"
	}
	return footerStyle.Render(padLine(truncate(keys, w-2), w-2))
}

// ── file browser ─────────────────────────────────────────────────────────────

func (m *Model) renderBrowser() string {
	b := m.browser
	innerW := max(20, m.width-8)
	lines := []string{
		panelTitleStyle.Render(b.title),
		sectionTitleStyle.Render(truncateLeft(b.dir, innerW)),
		"",
	}
	if b.err != "" {
		lines = append(lines, errStyle.Render(truncate(b.err, innerW)))
	}
	win := max(3, m.height-12)
	start, end := windowBounds(b.cursor, len(b.entries), win)
	for i := start; i < end; i++ {
		e := b.entries[i]
		name := e.Name()
		isDir := e.IsDir()
		if isDir {
			name += "/"
		}
		plain := truncate(name, innerW)
		switch {
		case i == b.cursor:
			lines = append(lines, rowSelectedStyle.Render(padLine(plain, innerW)))
		case isDir:
			lines = append(lines, browserDirStyle.Render(plain))
		default:
			lines = append(lines, browserFileStyle.Render(plain))
		}
	}
	if len(b.entries) == 0 && b.err == "" {
		lines = append(lines, dimStyle.Render("(empty directory)"))
	}
	if start > 0 || end < len(b.entries) {
		lines = append(lines, dimStyle.Render(fmt.Sprintf("… %d/%d ↑↓", b.cursor+1, len(b.entries))))
	}
	keys := "↑↓ move · enter open dir / choose file · ←/backspace parent · esc cancel"
	if b.mode == browseDir {
		keys = "↑↓ move · enter open dir · space choose this directory · ←/backspace parent · esc cancel"
	}
	lines = append(lines, "", footerStyle.Render(padLine(truncate(keys, innerW-2), innerW-2)))
	if len(lines) > m.height-2 {
		lines = lines[:m.height-2]
	}
	content := strings.Join(lines, "\n")
	return panelStyle.Width(m.width).Height(m.height).Render(content)
}

// ── running operation ────────────────────────────────────────────────────────

func (m *Model) renderRun() string {
	elapsed := time.Since(m.runStart).Round(time.Second)
	frame := spinnerFrames[m.spinner%len(spinnerFrames)]
	title := fmt.Sprintf("%s %s  (%s)", frame, m.runLabel, elapsed)
	lines := []string{
		brandStyle.Render("pgflower"),
		"",
		logTitleStyle.Render(truncate(title, max(10, m.width-4))),
		"",
	}
	if m.streaming {
		maxLines := max(1, m.height-9)
		start := 0
		if len(m.logLines) > maxLines {
			start = len(m.logLines) - maxLines
		}
		for _, l := range m.logLines[start:] {
			lines = append(lines, logLineStyle.Render(truncate(l, max(10, m.width-4))))
		}
	} else {
		lines = append(lines, dimStyle.Render("working…"))
	}
	lines = append(lines, "", dimStyle.Render("ctrl+c quit"))
	if len(lines) > m.height {
		lines = lines[:m.height]
	}
	return strings.Join(lines, "\n")
}

// ── modals ───────────────────────────────────────────────────────────────────

func (m *Model) renderModal() string {
	var box string
	switch m.modal {
	case modalHelp:
		box = m.renderHelpModal()
	case modalError:
		box = m.renderErrorModal()
	case modalConfirmDelete:
		box = m.renderConfirmDeleteModal()
	default:
		return ""
	}
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func modalWidth(total int) int {
	return max(30, min(total-10, 72))
}

func (m *Model) renderHelpModal() string {
	w := modalWidth(m.width)
	innerW := w - 8
	section := func(title, body string) []string {
		lines := []string{sectionTitleStyle.Render(title)}
		for _, l := range wrapText(body, innerW) {
			lines = append(lines, detailValueStyle.Render(l))
		}
		return append(lines, "")
	}
	lines := []string{
		modalTitleStyle.Render("pgflower — Help"),
		"",
	}
	lines = append(lines, section("Navigation",
		"↑/↓ or j/k move · g/G first/last · enter open or expand · ←/h collapse or jump to parent · →/l expand")...)
	lines = append(lines, section("Actions",
		"w guided wizard · b backup · r restore · v verify dump · d delete dump · t test connection · o open/close SSH tunnel · a add server · ^r refresh · q quit")...)
	lines = append(lines, section("Wizard",
		"↑↓ select · enter confirm · ← back · esc cancel. In the options form: enter edits or toggles, ←/→ cycle enum values, s continues to the confirmation.")...)
	lines = append(lines, section("File browser",
		"↑↓ move · enter open a directory or choose a file · space chooses the current directory · ←/backspace goes to the parent · esc cancels.")...)
	lines = append(lines, section("Configuration and theme",
		"Config file: "+config.Path()+" — servers, backup_dir and the theme colors (primary, accent, warning, error, subtle, text, panel, border, cyan; each color has a fixed role). Font family and font size are settings of your terminal emulator, not of pgflower; the layout adapts to any terminal size.")...)
	lines = append(lines, modalHintStyle.Render("enter / esc / q — close this help"))
	content := strings.Join(lines, "\n")
	return modalBoxStyle.Width(w).Render(content)
}

func (m *Model) renderErrorModal() string {
	w := modalWidth(m.width)
	innerW := w - 8
	lines := []string{
		modalTitleErrorStyle.Render(m.errTitle),
		"",
	}
	for _, l := range wrapText(m.errText, innerW) {
		lines = append(lines, modalValueStyle.Render(l))
	}
	lines = append(lines, "", modalHintStyle.Render("enter / esc — close"))
	content := strings.Join(lines, "\n")
	return modalErrorStyle.Width(w).Render(content)
}

func (m *Model) renderConfirmDeleteModal() string {
	w := modalWidth(m.width)
	innerW := w - 8
	lines := []string{
		modalTitleWarnStyle.Render("Delete backup file?"),
		"",
		modalLabelStyle.Render("File: ") + modalValueStyle.Render(truncate(m.delName, innerW-6)),
		modalLabelStyle.Render("Path: ") + dimStyle.Render(truncateLeft(m.delPath, innerW-6)),
		"",
		modalDangerStyle.Render("This cannot be undone."),
		"",
		modalHintStyle.Render("y / enter — delete      n / esc — cancel"),
	}
	content := strings.Join(lines, "\n")
	return modalWarnStyle.Width(w).Render(content)
}
