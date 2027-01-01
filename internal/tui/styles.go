package tui

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/stauhardt/pgflower/internal/config"
)

// All colors and styles in the UI derive from config.Theme, so every color
// (and what it is used for) is configurable in ~/.pgflower.json under
// "theme". applyTheme rebuilds every style from the configured palette; it
// is called once at startup after the configuration is loaded.
//
// Font family and font size are deliberately NOT handled here: a terminal
// UI cannot change its own font — that is a setting of the terminal
// emulator (Windows Terminal, iTerm2, GNOME Terminal, ...). The layout
// adapts to the terminal size reported by Bubble Tea, so any font size
// works.

var (
	colPrimary lipgloss.Color
	colAccent  lipgloss.Color
	colWarning lipgloss.Color
	colError   lipgloss.Color
	colSubtle  lipgloss.Color
	colText    lipgloss.Color
	colPanel   lipgloss.Color
	colBorder  lipgloss.Color
	colCyan    lipgloss.Color
	colWhite   = lipgloss.Color("#FFFFFF")
)

var (
	// Bars
	headerStyle     lipgloss.Style
	footerStyle     lipgloss.Style
	brandStyle      lipgloss.Style
	footerKeyStyle  lipgloss.Style
	footerDescStyle lipgloss.Style

	// Panels
	panelStyle       lipgloss.Style
	panelStyleActive lipgloss.Style
	panelTitleStyle  lipgloss.Style

	// Tree rows
	treeRootStyle    lipgloss.Style
	treeServerStyle  lipgloss.Style
	treeDBStyle      lipgloss.Style
	treeFolderStyle  lipgloss.Style
	treeDumpStyle    lipgloss.Style
	rowSelectedStyle lipgloss.Style

	// Status glyphs and detail values
	okStyle   lipgloss.Style
	errStyle  lipgloss.Style
	warnStyle lipgloss.Style
	sizeStyle lipgloss.Style
	dateStyle lipgloss.Style
	dimStyle  lipgloss.Style

	// Details pane
	detailLabelStyle  lipgloss.Style
	detailValueStyle  lipgloss.Style
	sectionTitleStyle lipgloss.Style

	// Wizards
	crumbStyle       lipgloss.Style
	crumbActiveStyle lipgloss.Style
	pickHintStyle    lipgloss.Style
	explainStyle     lipgloss.Style
	optLabelStyle    lipgloss.Style
	optValueStyle    lipgloss.Style

	// Live log
	logLineStyle  lipgloss.Style
	logTitleStyle lipgloss.Style

	// File browser
	browserDirStyle  lipgloss.Style
	browserFileStyle lipgloss.Style

	// Modals: deliberately NO Background() — inner text does not inherit the
	// parent background, which would produce mismatched dark blocks. Modals
	// are rendered as the whole view (centered box), never overlaid on text.
	modalBoxStyle   lipgloss.Style
	modalWarnStyle  lipgloss.Style
	modalErrorStyle lipgloss.Style

	modalTitleStyle      lipgloss.Style
	modalTitleWarnStyle  lipgloss.Style
	modalTitleErrorStyle lipgloss.Style
	modalLabelStyle      lipgloss.Style
	modalValueStyle      lipgloss.Style
	modalDangerStyle     lipgloss.Style
	modalHintStyle       lipgloss.Style
)

// applyTheme (re)builds every color and style from the configured theme.
// Empty theme fields have already been defaulted by config.Load.
func applyTheme(t config.Theme) {
	colPrimary = lipgloss.Color(t.Primary)
	colAccent = lipgloss.Color(t.Accent)
	colWarning = lipgloss.Color(t.Warning)
	colError = lipgloss.Color(t.Error)
	colSubtle = lipgloss.Color(t.Subtle)
	colText = lipgloss.Color(t.Text)
	colPanel = lipgloss.Color(t.Panel)
	colBorder = lipgloss.Color(t.Border)
	colCyan = lipgloss.Color(t.Cyan)

	headerStyle = lipgloss.NewStyle().Background(colPanel).Foreground(colSubtle).Padding(0, 1)
	footerStyle = lipgloss.NewStyle().Background(colPanel).Foreground(colSubtle).Padding(0, 1)
	brandStyle = lipgloss.NewStyle().Foreground(colPrimary).Bold(true)
	footerKeyStyle = lipgloss.NewStyle().Foreground(colPrimary).Bold(true)
	footerDescStyle = lipgloss.NewStyle().Foreground(colText)

	panelStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colBorder).
		Padding(0, 1)
	panelStyleActive = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colPrimary).
		Padding(0, 1)
	panelTitleStyle = lipgloss.NewStyle().Foreground(colAccent).Bold(true).Padding(0, 1)

	treeRootStyle = lipgloss.NewStyle().Foreground(colCyan).Bold(true)
	treeServerStyle = lipgloss.NewStyle().Foreground(colText).Bold(true)
	treeDBStyle = lipgloss.NewStyle().Foreground(colText)
	treeFolderStyle = lipgloss.NewStyle().Foreground(colCyan)
	treeDumpStyle = lipgloss.NewStyle().Foreground(colText)
	rowSelectedStyle = lipgloss.NewStyle().Background(colPrimary).Foreground(colWhite).Bold(true)

	okStyle = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	errStyle = lipgloss.NewStyle().Foreground(colError).Bold(true)
	warnStyle = lipgloss.NewStyle().Foreground(colWarning).Bold(true)
	sizeStyle = lipgloss.NewStyle().Foreground(colCyan)
	dateStyle = lipgloss.NewStyle().Foreground(colSubtle)
	dimStyle = lipgloss.NewStyle().Foreground(colSubtle).Italic(true)

	detailLabelStyle = lipgloss.NewStyle().Foreground(colSubtle).Width(14)
	detailValueStyle = lipgloss.NewStyle().Foreground(colText)
	sectionTitleStyle = lipgloss.NewStyle().Foreground(colCyan).Bold(true)

	crumbStyle = lipgloss.NewStyle().Foreground(colSubtle)
	crumbActiveStyle = lipgloss.NewStyle().Foreground(colPrimary).Bold(true)
	pickHintStyle = lipgloss.NewStyle().Foreground(colSubtle)
	explainStyle = lipgloss.NewStyle().Foreground(colSubtle).Italic(true)
	optLabelStyle = lipgloss.NewStyle().Foreground(colText)
	optValueStyle = lipgloss.NewStyle().Foreground(colCyan)

	logLineStyle = lipgloss.NewStyle().Foreground(colSubtle)
	logTitleStyle = lipgloss.NewStyle().Foreground(colCyan).Bold(true)

	browserDirStyle = lipgloss.NewStyle().Foreground(colCyan).Bold(true)
	browserFileStyle = lipgloss.NewStyle().Foreground(colText)

	modalBoxStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colPrimary).
		Padding(1, 3)
	modalWarnStyle = lipgloss.NewStyle().
		Border(lipgloss.DoubleBorder()).
		BorderForeground(colWarning).
		Padding(1, 3)
	modalErrorStyle = lipgloss.NewStyle().
		Border(lipgloss.ThickBorder()).
		BorderForeground(colError).
		Padding(1, 3)

	modalTitleStyle = lipgloss.NewStyle().Foreground(colPrimary).Bold(true)
	modalTitleWarnStyle = lipgloss.NewStyle().Foreground(colWarning).Bold(true)
	modalTitleErrorStyle = lipgloss.NewStyle().Foreground(colError).Bold(true)
	modalLabelStyle = lipgloss.NewStyle().Foreground(colSubtle)
	modalValueStyle = lipgloss.NewStyle().Foreground(colText).Bold(true)
	modalDangerStyle = lipgloss.NewStyle().Foreground(colError).Bold(true)
	modalHintStyle = lipgloss.NewStyle().Foreground(colSubtle).Italic(true)
}

// statusGlyph returns a colored ✓ / ✗ for a validity flag.
func statusGlyph(valid bool) string {
	if valid {
		return okStyle.Render("✓")
	}
	return errStyle.Render("✗")
}
