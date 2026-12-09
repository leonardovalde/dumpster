package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// K9s-inspired terminal palette.
var (
	colorPrimary   = lipgloss.Color("#00D7FF") // electric cyan
	colorSecondary = lipgloss.Color("#BD93F9") // soft purple
	colorSuccess   = lipgloss.Color("#50FA7B") // emerald green
	colorWarning   = lipgloss.Color("#FFB86C") // warm amber
	colorDanger    = lipgloss.Color("#FF5555") // crisp red
	colorText      = lipgloss.Color("#F8F8F2") // foreground white
	colorSubtle    = lipgloss.Color("#9AA5B1") // muted text
	colorMuted     = lipgloss.Color("#565F89") // dim borders / unchecked
	colorHighlight = lipgloss.Color("#28344A") // active cursor background
	colorRowDim    = lipgloss.Color("#1F2535") // unfocused cursor background
	colorCodeBg    = lipgloss.Color("#1A1F2E") // command preview background
)

type theme struct {
	borderActive   lipgloss.Style
	borderInactive lipgloss.Style

	brand      lipgloss.Style
	ctxLabel   lipgloss.Style
	ctxName    lipgloss.Style
	ctxVersion lipgloss.Style
	demoBadge  lipgloss.Style
	helpHint   lipgloss.Style

	paneTitleActive   lipgloss.Style
	paneTitleInactive lipgloss.Style
	colHeader         lipgloss.Style
	selectedSummary   lipgloss.Style

	cursorActive   lipgloss.Style
	cursorInactive lipgloss.Style
	dbCursor       lipgloss.Style
	checkOn        lipgloss.Style
	checkOff       lipgloss.Style
	rowText        lipgloss.Style
	rowDim         lipgloss.Style
	rowNum         lipgloss.Style

	optionLabel lipgloss.Style
	optionChip  lipgloss.Style
	optionOn    lipgloss.Style
	optionOff   lipgloss.Style

	shortcutKey  lipgloss.Style
	shortcutDesc lipgloss.Style

	filterPrompt  lipgloss.Style
	commandPrompt lipgloss.Style
	filterBadge   lipgloss.Style

	statusInfo lipgloss.Style
	statusWarn lipgloss.Style
	statusErr  lipgloss.Style
	statusOK   lipgloss.Style

	modalBox     lipgloss.Style
	modalTitle   lipgloss.Style
	modalSection lipgloss.Style
	cmdBox       lipgloss.Style
	bannerOK     lipgloss.Style
	bannerErr    lipgloss.Style
	bannerWarn   lipgloss.Style
}

func defaultTheme() theme {
	return theme{
		borderActive:   lipgloss.NewStyle().Foreground(colorPrimary),
		borderInactive: lipgloss.NewStyle().Foreground(colorMuted),

		brand:      lipgloss.NewStyle().Foreground(colorPrimary).Bold(true),
		ctxLabel:   lipgloss.NewStyle().Foreground(colorSubtle),
		ctxName:    lipgloss.NewStyle().Foreground(colorText).Bold(true),
		ctxVersion: lipgloss.NewStyle().Foreground(colorSecondary),
		demoBadge:  lipgloss.NewStyle().Foreground(lipgloss.Color("#1A1B26")).Background(colorWarning).Bold(true).Padding(0, 1),
		helpHint:   lipgloss.NewStyle().Foreground(colorSubtle),

		paneTitleActive:   lipgloss.NewStyle().Foreground(colorPrimary).Bold(true),
		paneTitleInactive: lipgloss.NewStyle().Foreground(colorSubtle).Bold(true),
		colHeader:         lipgloss.NewStyle().Foreground(colorSubtle),
		selectedSummary:   lipgloss.NewStyle().Foreground(colorSuccess),

		cursorActive:   lipgloss.NewStyle().Background(colorHighlight).Foreground(colorText).Bold(true),
		cursorInactive: lipgloss.NewStyle().Background(colorRowDim).Foreground(colorText),
		dbCursor:       lipgloss.NewStyle().Foreground(colorPrimary).Bold(true),
		checkOn:        lipgloss.NewStyle().Foreground(colorSuccess).Bold(true),
		checkOff:       lipgloss.NewStyle().Foreground(colorMuted),
		rowText:        lipgloss.NewStyle().Foreground(colorText),
		rowDim:         lipgloss.NewStyle().Foreground(colorSubtle),
		rowNum:         lipgloss.NewStyle().Foreground(colorSubtle),

		optionLabel: lipgloss.NewStyle().Foreground(colorSubtle).Bold(true),
		optionChip:  lipgloss.NewStyle().Foreground(colorPrimary),
		optionOn:    lipgloss.NewStyle().Foreground(colorSuccess),
		optionOff:   lipgloss.NewStyle().Foreground(colorMuted),

		shortcutKey:  lipgloss.NewStyle().Foreground(colorPrimary).Bold(true),
		shortcutDesc: lipgloss.NewStyle().Foreground(colorSubtle),

		filterPrompt:  lipgloss.NewStyle().Foreground(colorWarning).Bold(true),
		commandPrompt: lipgloss.NewStyle().Foreground(colorSecondary).Bold(true),
		filterBadge:   lipgloss.NewStyle().Foreground(colorWarning),

		statusInfo: lipgloss.NewStyle().Foreground(colorPrimary),
		statusWarn: lipgloss.NewStyle().Foreground(colorWarning),
		statusErr:  lipgloss.NewStyle().Foreground(colorDanger).Bold(true),
		statusOK:   lipgloss.NewStyle().Foreground(colorSuccess).Bold(true),

		modalBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorPrimary).
			Padding(1, 2),
		modalTitle: lipgloss.NewStyle().
			Foreground(colorPrimary).
			Bold(true),
		modalSection: lipgloss.NewStyle().
			Foreground(colorSecondary).
			Bold(true),
		cmdBox: lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(colorMuted).
			Background(colorCodeBg).
			Foreground(colorText).
			Padding(0, 1),
		bannerOK: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorSuccess).
			Foreground(colorSuccess).
			Padding(0, 1).
			Bold(true),
		bannerErr: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorDanger).
			Foreground(colorDanger).
			Padding(0, 1).
			Bold(true),
		bannerWarn: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorWarning).
			Foreground(colorWarning).
			Padding(0, 1),
	}
}

// padRight pads s with trailing spaces until its visual display width reaches w.
func padRight(s string, w int) string {
	sw := lipgloss.Width(s)
	if sw >= w {
		return s
	}
	return s + strings.Repeat(" ", w-sw)
}

// padLeft pads s with leading spaces until its visual display width reaches w.
func padLeft(s string, w int) string {
	sw := lipgloss.Width(s)
	if sw >= w {
		return s
	}
	return strings.Repeat(" ", w-sw) + s
}

// fitLine renders left and right aligned strings within width w, separated by fill spaces.
func fitLine(left, right string, w int) string {
	lw := lipgloss.Width(left)
	rw := lipgloss.Width(right)
	gap := w - lw - rw
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

// wrapText wraps a long command or paragraph cleanly to maxWidth runes per line.
func wrapText(s string, maxWidth int) string {
	if maxWidth <= 10 || len(s) <= maxWidth {
		return s
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return s
	}
	var lines []string
	cur := words[0]
	for _, word := range words[1:] {
		if len(cur)+1+len(word) <= maxWidth {
			cur += " " + word
		} else {
			lines = append(lines, cur)
			// Hard-break single very long tokens (e.g. long paths).
			for len(word) > maxWidth {
				lines = append(lines, word[:maxWidth])
				word = word[maxWidth:]
			}
			cur = word
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return strings.Join(lines, "\n")
}
