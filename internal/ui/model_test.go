package ui

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonardovalde/dumpster/internal/engine"
	"github.com/leonardovalde/dumpster/internal/engine/demo"
)

func TestFormatInt(t *testing.T) {
	tests := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{42, "42"},
		{999, "999"},
		{1000, "1,000"},
		{8211, "8,211"},
		{120430, "120,430"},
		{1204551, "1,204,551"},
		{18992004, "18,992,004"},
		{-1234567, "-1,234,567"},
	}
	for _, tc := range tests {
		if got := FormatInt(tc.in); got != tc.want {
			t.Errorf("FormatInt(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	const (
		KB = 1024
		MB = 1024 * KB
		GB = 1024 * MB
	)
	tests := []struct {
		in   int64
		want string
	}{
		{-5, "0 B"},
		{0, "0 B"},
		{512, "512 B"},
		{2 * MB, "2 MB"},
		{48 * MB, "48 MB"},
		{612 * MB, "612 MB"},
		{91 * GB / 10, "9.1 GB"},
		{1536, "1.5 KB"},
	}
	for _, tc := range tests {
		if got := FormatBytes(tc.in); got != tc.want {
			t.Errorf("FormatBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("customers", 20); got != "customers" {
		t.Fatalf("unexpected truncate: %q", got)
	}
	if got := Truncate("very_long_table_name", 10); got != "very_long…" {
		t.Fatalf("unexpected truncate: %q", got)
	}
	if got := Truncate("abc", 1); got != "…" {
		t.Fatalf("unexpected truncate(1): %q", got)
	}
	if got := Truncate("abc", 0); got != "" {
		t.Fatalf("unexpected truncate(0): %q", got)
	}
}

func TestFormatDuration(t *testing.T) {
	if got := FormatDuration(450 * time.Millisecond); got != "450ms" {
		t.Errorf("FormatDuration(450ms) = %q", got)
	}
	if got := FormatDuration(3500 * time.Millisecond); got != "3.5s" {
		t.Errorf("FormatDuration(3.5s) = %q", got)
	}
	if got := FormatDuration(64 * time.Second); got != "1m 04s" {
		t.Errorf("FormatDuration(64s) = %q", got)
	}
}

// Helper to run the initial demo connect + first table load synchronously in tests.
func setupDemoModel(t *testing.T) Model {
	t.Helper()
	cfg := demo.SampleConfig()
	cfg.OutputDir = t.TempDir()

	m := NewModel(Options{
		Config:  cfg,
		Demo:    true,
		Version: "test",
	})
	m.now = func() time.Time {
		return time.Date(2026, 12, 9, 17, 10, 0, 0, time.UTC)
	}

	// Simulate window size.
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m = next.(Model)

	// Execute connect command synchronously.
	connMsg := m.connectCmd(m.connReqID, m.activeCtx)()
	next, cmd := m.Update(connMsg)
	m = next.(Model)
	if m.engine == nil {
		t.Fatalf("expected connected demo engine, got statusErr=%q", m.statusErr)
	}
	if len(m.databases) == 0 {
		t.Fatalf("expected demo databases to be loaded")
	}

	// Execute initial table load command.
	if cmd != nil {
		tblMsg := m.loadTablesCmd(m.tableReqID, m.engine, m.databases[m.dbCursor].Name)()
		next, _ = m.Update(tblMsg)
		m = next.(Model)
	}
	if len(m.tables) == 0 {
		t.Fatalf("expected tables to be loaded for %q", m.activeDB)
	}
	t.Cleanup(func() {
		m.Close()
	})
	return m
}

func keyMsg(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

func TestModelNavigationSelectionAndFilter(t *testing.T) {
	m := setupDemoModel(t)

	// Move down in Databases pane and load that database's tables.
	if len(m.databases) > 1 {
		next, _ := m.Update(keyMsg("down"))
		m = next.(Model)
		tblMsg := m.loadTablesCmd(m.tableReqID, m.engine, m.databases[m.dbCursor].Name)()
		next, _ = m.Update(tblMsg)
		m = next.(Model)
		if m.activeDB != m.databases[m.dbCursor].Name {
			t.Fatalf("activeDB = %q, want %q", m.activeDB, m.databases[m.dbCursor].Name)
		}
	}

	// Switch focus to Tables pane with right arrow.
	next, _ := m.Update(keyMsg("right"))
	m = next.(Model)
	if m.focus != focusTables {
		t.Fatalf("expected focusTables, got %v", m.focus)
	}

	// Toggle first table with space.
	next, _ = m.Update(keyMsg(" "))
	m = next.(Model)
	if count, _ := m.selectedStats(); count != 1 {
		t.Fatalf("expected 1 selected table, got %d", count)
	}

	// Press 'a' to select all visible tables, then 'a' again to deselect all.
	next, _ = m.Update(keyMsg("a"))
	m = next.(Model)
	if count, _ := m.selectedStats(); count != len(m.tables) {
		t.Fatalf("expected all %d tables selected, got %d", len(m.tables), count)
	}
	next, _ = m.Update(keyMsg("a"))
	m = next.(Model)
	if count, _ := m.selectedStats(); count != 0 {
		t.Fatalf("expected 0 selected after second 'a', got %d", count)
	}

	// Filter tables with '/'.
	next, _ = m.Update(keyMsg("/"))
	m = next.(Model)
	if m.input != inputFilter {
		t.Fatalf("expected inputFilter mode")
	}
	firstTablePrefix := m.tables[0].Name[:3]
	for _, r := range firstTablePrefix {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	// Enter keeps filter applied.
	next, _ = m.Update(keyMsg("enter"))
	m = next.(Model)
	if m.input != inputNone {
		t.Fatalf("expected inputNone after enter")
	}
	if m.tableFilter != firstTablePrefix {
		t.Fatalf("tableFilter = %q, want %q", m.tableFilter, firstTablePrefix)
	}
	if len(m.filteredTables()) == 0 {
		t.Fatalf("expected at least 1 filtered table")
	}

	// Esc clears applied filter.
	next, _ = m.Update(keyMsg("esc"))
	m = next.(Model)
	if m.tableFilter != "" {
		t.Fatalf("expected filter cleared on esc, got %q", m.tableFilter)
	}

	// Verify rendered main view contains header, options, and footer.
	view := m.View()
	for _, want := range []string{"dumpster", "DEMO", "Databases", "Tables:", "Options:", "<space>"} {
		if !strings.Contains(view, want) {
			t.Errorf("main view missing expected string %q", want)
		}
	}
}

func TestModelCommandBarContextSwitchAndOptions(t *testing.T) {
	m := setupDemoModel(t)

	// Open K9s command bar with ':' and run 'ctx'.
	next, _ := m.Update(keyMsg(":"))
	m = next.(Model)
	for _, r := range "ctx" {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	next, _ = m.Update(keyMsg("enter"))
	m = next.(Model)
	if m.view != viewContexts {
		t.Fatalf("expected viewContexts after :ctx, got %v", m.view)
	}

	// Switch to second context (local-pg).
	next, _ = m.Update(keyMsg("down"))
	m = next.(Model)
	next, _ = m.Update(keyMsg("enter"))
	m = next.(Model)

	// Complete async connect for local-pg.
	connMsg := m.connectCmd(m.connReqID, m.opts.Config.Contexts[1])()
	next, _ = m.Update(connMsg)
	m = next.(Model)

	if !m.isPostgres() {
		t.Fatalf("expected postgres context after switching, got %q", m.activeCtx.Engine)
	}

	// Open Options modal and toggle Mode & Format.
	next, _ = m.Update(keyMsg("o"))
	m = next.(Model)
	if m.view != viewOptions {
		t.Fatalf("expected viewOptions, got %v", m.view)
	}
	next, _ = m.Update(keyMsg(" "))
	m = next.(Model)
	if m.dumpOpts.Mode != engine.DumpModeSchemaOnly {
		t.Fatalf("expected DumpModeSchemaOnly after toggle, got %q", m.dumpOpts.Mode)
	}

	optView := m.View()
	if !strings.Contains(optView, "pg_dump") {
		t.Errorf("options modal should preview pg_dump command, got:\n%s", optView)
	}

	// Close options modal.
	next, _ = m.Update(keyMsg("esc"))
	m = next.(Model)
	if m.view != viewMain {
		t.Fatalf("expected viewMain after closing options")
	}
}

func TestModelDumpFlowAndRestoreValidation(t *testing.T) {
	m := setupDemoModel(t)

	// Select first table in Tables pane.
	next, _ := m.Update(keyMsg("right"))
	m = next.(Model)
	next, _ = m.Update(keyMsg(" "))
	m = next.(Model)

	// Press 'd' to open Dump Preview / Confirm view.
	next, _ = m.Update(keyMsg("d"))
	m = next.(Model)
	if m.view != viewDumpConfirm {
		t.Fatalf("expected viewDumpConfirm, got %v", m.view)
	}
	confirmView := m.View()
	if !strings.Contains(confirmView, "mysqldump") {
		t.Errorf("dump confirm view should show equivalent mysqldump command, got:\n%s", confirmView)
	}

	// Start dump with enter and drain progress channel commands until Done.
	next, cmd := m.Update(keyMsg("enter"))
	m = next.(Model)
	if m.view != viewDumping {
		t.Fatalf("expected viewDumping, got %v", m.view)
	}

	// Wait for dump messages by executing returned waitForProgress commands.
	deadline := time.Now().Add(10 * time.Second)
	for !m.dumpDone && time.Now().Before(deadline) {
		if cmd == nil {
			break
		}
		msg := cmd()
		// BatchMsg returns multiple commands; unwrap if needed.
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				if sub == nil {
					continue
				}
				subMsg := sub()
				if dp, ok := subMsg.(dumpProgressMsg); ok {
					next, cmd = m.Update(dp)
					m = next.(Model)
				}
			}
			continue
		}
		next, cmd = m.Update(msg)
		m = next.(Model)
	}

	if !m.dumpDone {
		t.Fatalf("dump did not finish before deadline")
	}
	if m.dumpErr != nil {
		t.Fatalf("unexpected dump error: %v", m.dumpErr)
	}
	if _, err := os.Stat(m.lastDumpPath); err != nil {
		t.Fatalf("expected output dump file %q to exist: %v", m.lastDumpPath, err)
	}
	dumpView := m.View()
	if !strings.Contains(dumpView, "Dump completed successfully") {
		t.Errorf("expected success banner in dump view, got:\n%s", dumpView)
	}

	// Return to main view.
	next, _ = m.Update(keyMsg("enter"))
	m = next.(Model)
	if m.view != viewMain {
		t.Fatalf("expected viewMain after finishing dump")
	}

	// Open Restore modal; path should be prefilled with lastDumpPath.
	next, _ = m.Update(keyMsg("r"))
	m = next.(Model)
	if m.view != viewRestore {
		t.Fatalf("expected viewRestore, got %v", m.view)
	}
	if m.restorePathInput.Value() != m.lastDumpPath {
		t.Fatalf("restore path = %q, want %q", m.restorePathInput.Value(), m.lastDumpPath)
	}

	// Move to confirmation field and submit wrong DB name -> must reject.
	next, _ = m.Update(keyMsg("tab"))
	m = next.(Model)
	for _, r := range "wrong_db" {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	next, _ = m.Update(keyMsg("enter"))
	m = next.(Model)
	if m.restoreRunning {
		t.Fatalf("restore must not start when confirmation does not match target DB")
	}
	if m.restoreErr == nil {
		t.Fatalf("expected validation error on confirmation mismatch")
	}

	// Close restore modal and open help modal.
	next, _ = m.Update(keyMsg("esc"))
	m = next.(Model)
	next, _ = m.Update(keyMsg("?"))
	m = next.(Model)
	if m.view != viewHelp {
		t.Fatalf("expected viewHelp, got %v", m.view)
	}
	if !strings.Contains(m.View(), "Keyboard Shortcuts") {
		t.Errorf("help modal missing title")
	}
	next, _ = m.Update(keyMsg("q"))
	m = next.(Model)
	if m.view != viewMain {
		t.Fatalf("expected viewMain after closing help")
	}
}
