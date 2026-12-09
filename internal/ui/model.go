package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/leonardovalde/dumpster/internal/config"
	"github.com/leonardovalde/dumpster/internal/dump"
	"github.com/leonardovalde/dumpster/internal/engine"
)

// Options configures the Bubble Tea TUI session.
type Options struct {
	Config         *config.Config
	InitialContext string
	Demo           bool
	Version        string
}

type viewMode int

const (
	viewMain viewMode = iota
	viewContexts
	viewOptions
	viewDumpConfirm
	viewDumping
	viewRestore
	viewHelp
)

type paneFocus int

const (
	focusDatabases paneFocus = iota
	focusTables
)

type inputMode int

const (
	inputNone inputMode = iota
	inputFilter
	inputCommand
)

// Async Bubble Tea messages.
type connectedMsg struct {
	reqID   int
	ctxCfg  config.ContextConfig
	eng     engine.Engine
	version string
	dbs     []engine.Database
	err     error
}

type tablesLoadedMsg struct {
	reqID  int
	db     string
	tables []engine.Table
	err    error
}

type dumpProgressMsg struct {
	progress dump.Progress
	ch       <-chan dump.Progress
	closed   bool
}

type restoreEventMsg struct {
	logLine string
	done    bool
	err     error
	ch      <-chan restoreEvent
	closed  bool
}

type restoreEvent struct {
	logLine string
	done    bool
	err     error
}

// Model is the root Bubble Tea model for dumpster.
type Model struct {
	opts  Options
	theme theme

	width  int
	height int

	view       viewMode
	returnView viewMode
	focus      paneFocus
	input      inputMode

	// Engine and connection state.
	engine        engine.Engine
	activeCtx     config.ContextConfig
	hasCtx        bool
	serverVersion string
	connecting    bool
	connReqID     int

	// Databases and tables state.
	databases     []engine.Database
	dbCursor      int
	dbOffset      int
	dbFilter      string
	activeDB      string
	tables        []engine.Table
	tableCursor   int
	tableOffset   int
	tableFilter   string
	selected      map[string]bool
	loadingTables bool
	tableReqID    int

	// Context switcher state.
	ctxCursor int

	// Dump options state.
	dumpOpts  engine.DumpOptions
	optCursor int

	// Dump preview & execution state.
	pendingOutputPath string
	pendingDumpCmd    string
	dumpProg          dump.Progress
	dumpLogs          []string
	dumpLogOffset     int
	dumpDone          bool
	dumpErr           error
	dumpCancel        context.CancelFunc
	lastDumpPath      string

	// Restore modal state.
	restorePathInput    textinput.Model
	restoreConfirmInput textinput.Model
	restoreFocusField   int // 0 = path, 1 = confirm DB name
	restoreRunning      bool
	restoreDone         bool
	restoreErr          error
	restoreLogs         []string
	restoreCancel       context.CancelFunc

	// Shared interactive components.
	filterInput textinput.Model
	cmdInput    textinput.Model
	progressBar progress.Model
	spinner     spinner.Model

	// Status banner message.
	statusMsg string
	statusErr string

	// Testability hooks.
	now func() time.Time
}

// NewModel constructs the initial Bubble Tea model from opts.
func NewModel(opts Options) Model {
	if opts.Config == nil {
		opts.Config = &config.Config{
			OutputDir: config.DefaultOutputDir(),
		}
	}

	fi := textinput.New()
	fi.Prompt = "/ "
	fi.Placeholder = "filter..."
	fi.CharLimit = 128

	ci := textinput.New()
	ci.Prompt = ":"
	ci.Placeholder = "ctx | options | help | q"
	ci.CharLimit = 64

	rp := textinput.New()
	rp.Prompt = ""
	rp.Placeholder = filepath.Join(opts.Config.ResolvedOutputDir(), "dump.sql.gz")
	rp.CharLimit = 512
	rp.Width = 56

	rc := textinput.New()
	rc.Prompt = ""
	rc.Placeholder = "type database name to confirm"
	rc.CharLimit = 128
	rc.Width = 40

	prog := progress.New(
		progress.WithGradient("#00D7FF", "#50FA7B"),
		progress.WithFillCharacters('█', '░'),
	)
	prog.ShowPercentage = true

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colorPrimary)

	m := Model{
		opts:                opts,
		theme:               defaultTheme(),
		width:               100,
		height:              30,
		view:                viewMain,
		focus:               focusDatabases,
		selected:            make(map[string]bool),
		dumpOpts:            engine.DefaultDumpOptions("mysql"),
		filterInput:         fi,
		cmdInput:            ci,
		restorePathInput:    rp,
		restoreConfirmInput: rc,
		progressBar:         prog,
		spinner:             sp,
		now:                 time.Now,
	}

	// Select initial context if configured.
	if opts.InitialContext != "" {
		if ctxCfg, err := opts.Config.FindContext(opts.InitialContext); err == nil {
			m.activeCtx = *ctxCfg
			m.hasCtx = true
			m.connecting = true
			m.connReqID = 1
			m.dumpOpts = engine.DefaultDumpOptions(ctxCfg.Engine)
		} else {
			m.statusErr = err.Error()
			if len(opts.Config.Contexts) > 0 {
				m.view = viewContexts
			}
		}
	} else if len(opts.Config.Contexts) > 0 {
		m.activeCtx = opts.Config.Contexts[0]
		m.hasCtx = true
		m.connecting = true
		m.connReqID = 1
		m.dumpOpts = engine.DefaultDumpOptions(m.activeCtx.Engine)
	} else {
		m.view = viewContexts
	}

	return m
}

// Run launches the Bubble Tea program in alt-screen mode and cleanly closes
// the active database engine on exit.
func Run(opts Options) error {
	m := NewModel(opts)
	p := tea.NewProgram(m, tea.WithAltScreen())
	finalModel, err := p.Run()
	if fm, ok := finalModel.(Model); ok {
		fm.Close()
	}
	return err
}

// Close cancels any running background operation and closes the active engine.
func (m *Model) Close() {
	if m.dumpCancel != nil {
		m.dumpCancel()
		m.dumpCancel = nil
	}
	if m.restoreCancel != nil {
		m.restoreCancel()
		m.restoreCancel = nil
	}
	if m.engine != nil {
		_ = engine.Close(m.engine)
		m.engine = nil
	}
}

// Init kicks off the initial context connection and spinner ticks.
func (m Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	cmds = append(cmds, m.spinner.Tick)
	if m.hasCtx && m.connecting {
		cmds = append(cmds, m.connectCmd(m.connReqID, m.activeCtx))
	}
	return tea.Batch(cmds...)
}

// Update handles Bubble Tea messages and user input.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		barW := m.width - 14
		if barW > 64 {
			barW = 64
		}
		if barW < 20 {
			barW = 20
		}
		m.progressBar.Width = barW
		inputW := minInt(m.width-16, 72)
		if inputW < 24 {
			inputW = 24
		}
		m.restorePathInput.Width = inputW
		m.restoreConfirmInput.Width = minInt(inputW, 44)
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		if m.connecting || m.loadingTables || (m.view == viewDumping && !m.dumpDone) || m.restoreRunning {
			return m, cmd
		}
		return m, nil

	case progress.FrameMsg:
		pm, cmd := m.progressBar.Update(msg)
		if updated, ok := pm.(progress.Model); ok {
			m.progressBar = updated
		}
		return m, cmd

	case connectedMsg:
		if msg.reqID != m.connReqID {
			if msg.eng != nil {
				_ = engine.Close(msg.eng)
			}
			return m, nil
		}
		m.connecting = false
		if msg.err != nil {
			m.statusErr = fmt.Sprintf("Connection failed (%s): %v", msg.ctxCfg.Name, msg.err)
			m.statusMsg = ""
			return m, nil
		}
		if m.engine != nil && m.engine != msg.eng {
			_ = engine.Close(m.engine)
		}
		m.engine = msg.eng
		m.activeCtx = msg.ctxCfg
		m.hasCtx = true
		m.serverVersion = msg.version
		m.databases = msg.dbs
		m.dbCursor = 0
		m.dbOffset = 0
		m.dbFilter = ""
		m.tables = nil
		m.tableCursor = 0
		m.tableOffset = 0
		m.tableFilter = ""
		m.activeDB = ""
		m.selected = make(map[string]bool)
		m.dumpOpts = engine.DefaultDumpOptions(msg.ctxCfg.Engine)
		m.dumpOpts.Conn = connConfigFromContext(msg.ctxCfg)
		m.statusErr = ""
		m.statusMsg = fmt.Sprintf("Connected to %s", msg.ctxCfg.Name)
		m.view = viewMain
		m.focus = focusDatabases

		// Highlight default database if specified on context.
		if msg.ctxCfg.Database != "" {
			for i, db := range m.databases {
				if db.Name == msg.ctxCfg.Database {
					m.dbCursor = i
					break
				}
			}
		}

		if len(m.databases) > 0 {
			m.loadingTables = true
			m.tableReqID++
			targetDB := m.databases[m.dbCursor].Name
			return m, tea.Batch(m.loadTablesCmd(m.tableReqID, m.engine, targetDB), m.spinner.Tick)
		}
		return m, nil

	case tablesLoadedMsg:
		if msg.reqID != m.tableReqID {
			return m, nil
		}
		m.loadingTables = false
		if msg.err != nil {
			m.statusErr = fmt.Sprintf("Failed to list tables in %s: %v", msg.db, msg.err)
			return m, nil
		}
		m.activeDB = msg.db
		m.tables = msg.tables
		m.tableCursor = 0
		m.tableOffset = 0
		m.tableFilter = ""
		m.selected = make(map[string]bool)
		m.statusErr = ""
		return m, nil

	case dumpProgressMsg:
		p := msg.progress
		if p.CurrentTable != "" {
			m.dumpProg.CurrentTable = p.CurrentTable
		}
		if p.CurrentTableRows > 0 {
			m.dumpProg.CurrentTableRows = p.CurrentTableRows
		}
		if p.CurrentTableDone > 0 || p.CurrentTable != "" {
			m.dumpProg.CurrentTableDone = p.CurrentTableDone
		}
		if p.BytesWritten > 0 {
			m.dumpProg.BytesWritten = p.BytesWritten
		}
		if p.CompressedBytes > 0 {
			m.dumpProg.CompressedBytes = p.CompressedBytes
		}
		if p.EstimatedBytes > 0 {
			m.dumpProg.EstimatedBytes = p.EstimatedBytes
		}
		if p.Percent > m.dumpProg.Percent || p.Done {
			m.dumpProg.Percent = p.Percent
		}
		if p.TotalTables > 0 {
			m.dumpProg.TotalTables = p.TotalTables
		}
		if p.CompletedTables > 0 {
			m.dumpProg.CompletedTables = p.CompletedTables
		}
		if p.Elapsed > 0 {
			m.dumpProg.Elapsed = p.Elapsed
		}
		if p.OutputPath != "" {
			m.dumpProg.OutputPath = p.OutputPath
		}
		if p.LogLine != "" {
			m.appendDumpLog(p.LogLine)
		}

		if p.Done || msg.closed {
			m.dumpDone = true
			if p.Err != nil {
				m.dumpErr = p.Err
			}
			if m.dumpErr == nil {
				m.dumpProg.Percent = 1.0
				outPath := m.dumpProg.OutputPath
				if outPath == "" {
					outPath = m.pendingOutputPath
				}
				m.lastDumpPath = outPath
				m.statusMsg = fmt.Sprintf("Dump saved: %s", outPath)
			}
			m.dumpCancel = nil
			return m, nil
		}
		return m, waitForProgress(msg.ch)

	case restoreEventMsg:
		if msg.logLine != "" {
			m.restoreLogs = append(m.restoreLogs, msg.logLine)
			if len(m.restoreLogs) > 200 {
				m.restoreLogs = m.restoreLogs[len(m.restoreLogs)-200:]
			}
		}
		if msg.done || msg.closed {
			m.restoreRunning = false
			m.restoreDone = true
			m.restoreErr = msg.err
			m.restoreCancel = nil
			if msg.err == nil {
				m.statusMsg = fmt.Sprintf("Restore completed into %s", m.activeDB)
			}
			return m, nil
		}
		return m, waitForRestore(msg.ch)

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.view {
	case viewMain:
		return m.handleMainKey(msg)
	case viewContexts:
		return m.handleContextsKey(msg)
	case viewOptions:
		return m.handleOptionsKey(msg)
	case viewDumpConfirm:
		return m.handleDumpConfirmKey(msg)
	case viewDumping:
		return m.handleDumpingKey(msg)
	case viewRestore:
		return m.handleRestoreKey(msg)
	case viewHelp:
		return m.handleHelpKey(msg)
	default:
		return m, nil
	}
}

func (m Model) handleMainKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Active inline filter or command input intercepts keys first.
	if m.input == inputFilter {
		switch msg.String() {
		case "enter":
			m.input = inputNone
			m.filterInput.Blur()
			return m, nil
		case "esc":
			m.input = inputNone
			m.filterInput.Blur()
			m.filterInput.SetValue("")
			if m.focus == focusDatabases {
				m.dbFilter = ""
				m.dbCursor = 0
				m.dbOffset = 0
			} else {
				m.tableFilter = ""
				m.tableCursor = 0
				m.tableOffset = 0
			}
			return m, nil
		case "ctrl+c":
			m.Close()
			return m, tea.Quit
		}
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		val := m.filterInput.Value()
		if m.focus == focusDatabases {
			m.dbFilter = val
			m.dbCursor = 0
			m.dbOffset = 0
		} else {
			m.tableFilter = val
			m.tableCursor = 0
			m.tableOffset = 0
		}
		return m, cmd
	}

	if m.input == inputCommand {
		switch msg.String() {
		case "enter":
			raw := strings.TrimSpace(m.cmdInput.Value())
			m.input = inputNone
			m.cmdInput.Blur()
			m.cmdInput.SetValue("")
			return m.executeCommand(raw)
		case "esc":
			m.input = inputNone
			m.cmdInput.Blur()
			m.cmdInput.SetValue("")
			return m, nil
		case "ctrl+c":
			m.Close()
			return m, tea.Quit
		}
		var cmd tea.Cmd
		m.cmdInput, cmd = m.cmdInput.Update(msg)
		return m, cmd
	}

	// Normal navigation & actions in main view.
	switch msg.String() {
	case "ctrl+c", "q":
		m.Close()
		return m, tea.Quit

	case "?":
		m.view = viewHelp
		return m, nil

	case "/":
		m.input = inputFilter
		if m.focus == focusDatabases {
			m.filterInput.SetValue(m.dbFilter)
			m.filterInput.Placeholder = "filter databases..."
		} else {
			m.filterInput.SetValue(m.tableFilter)
			m.filterInput.Placeholder = "filter tables..."
		}
		m.filterInput.CursorEnd()
		m.filterInput.Focus()
		return m, textinput.Blink

	case ":":
		m.input = inputCommand
		m.cmdInput.SetValue("")
		m.cmdInput.Focus()
		return m, textinput.Blink

	case "tab":
		if m.focus == focusDatabases {
			m.focus = focusTables
			return m.ensureHighlightedDBLoaded()
		}
		m.focus = focusDatabases
		return m, nil

	case "left", "h":
		m.focus = focusDatabases
		return m, nil

	case "right", "l":
		m.focus = focusTables
		return m.ensureHighlightedDBLoaded()

	case "up", "k":
		if m.focus == focusDatabases {
			dbs := m.filteredDatabases()
			if len(dbs) > 0 && m.dbCursor > 0 {
				m.dbCursor--
				m.dbOffset = ensureVisible(m.dbCursor, m.dbOffset, m.mainListHeight())
				return m.ensureHighlightedDBLoaded()
			}
		} else {
			tables := m.filteredTables()
			if len(tables) > 0 && m.tableCursor > 0 {
				m.tableCursor--
				m.tableOffset = ensureVisible(m.tableCursor, m.tableOffset, m.mainListHeight())
			}
		}
		return m, nil

	case "down", "j":
		if m.focus == focusDatabases {
			dbs := m.filteredDatabases()
			if len(dbs) > 0 && m.dbCursor < len(dbs)-1 {
				m.dbCursor++
				m.dbOffset = ensureVisible(m.dbCursor, m.dbOffset, m.mainListHeight())
				return m.ensureHighlightedDBLoaded()
			}
		} else {
			tables := m.filteredTables()
			if len(tables) > 0 && m.tableCursor < len(tables)-1 {
				m.tableCursor++
				m.tableOffset = ensureVisible(m.tableCursor, m.tableOffset, m.mainListHeight())
			}
		}
		return m, nil

	case "g", "home":
		if m.focus == focusDatabases {
			m.dbCursor = 0
			m.dbOffset = 0
			return m.ensureHighlightedDBLoaded()
		}
		m.tableCursor = 0
		m.tableOffset = 0
		return m, nil

	case "G", "end":
		if m.focus == focusDatabases {
			dbs := m.filteredDatabases()
			if len(dbs) > 0 {
				m.dbCursor = len(dbs) - 1
				m.dbOffset = ensureVisible(m.dbCursor, m.dbOffset, m.mainListHeight())
				return m.ensureHighlightedDBLoaded()
			}
		} else {
			tables := m.filteredTables()
			if len(tables) > 0 {
				m.tableCursor = len(tables) - 1
				m.tableOffset = ensureVisible(m.tableCursor, m.tableOffset, m.mainListHeight())
			}
		}
		return m, nil

	case "enter":
		if m.focus == focusDatabases {
			m.focus = focusTables
			return m.ensureHighlightedDBLoaded()
		}
		m.toggleCurrentTable()
		return m, nil

	case " ":
		if m.focus == focusTables {
			m.toggleCurrentTable()
		} else {
			m.focus = focusTables
			return m.ensureHighlightedDBLoaded()
		}
		return m, nil

	case "a":
		m.toggleSelectAllVisible()
		return m, nil

	case "o":
		if m.engine == nil {
			m.statusErr = "Connect to a context first (:ctx)"
			return m, nil
		}
		m.returnView = viewMain
		m.optCursor = 0
		m.view = viewOptions
		return m, nil

	case "d":
		return m.openDumpConfirm()

	case "r":
		return m.openRestoreModal()

	case "esc":
		// Clear active filters if any are applied.
		if m.focus == focusTables && m.tableFilter != "" {
			m.tableFilter = ""
			m.tableCursor = 0
			m.tableOffset = 0
		} else if m.focus == focusDatabases && m.dbFilter != "" {
			m.dbFilter = ""
			m.dbCursor = 0
			m.dbOffset = 0
		}
		m.statusErr = ""
		m.statusMsg = ""
		return m, nil
	}

	return m, nil
}

func (m Model) executeCommand(raw string) (tea.Model, tea.Cmd) {
	cmd := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), ":"))
	switch cmd {
	case "":
		return m, nil
	case "ctx", "context", "contexts":
		m.openContextSwitcher()
		return m, nil
	case "q", "quit", "exit":
		m.Close()
		return m, tea.Quit
	case "help", "h", "?":
		m.view = viewHelp
		return m, nil
	case "o", "opt", "options":
		if m.engine == nil {
			m.statusErr = "Connect to a context first (:ctx)"
			return m, nil
		}
		m.returnView = viewMain
		m.optCursor = 0
		m.view = viewOptions
		return m, nil
	case "d", "dump":
		return m.openDumpConfirm()
	case "r", "restore":
		return m.openRestoreModal()
	default:
		m.statusErr = fmt.Sprintf("Unknown command :%s (try :ctx, :options, :help, :q)", cmd)
		return m, nil
	}
}

func (m *Model) openContextSwitcher() {
	m.ctxCursor = 0
	for i, c := range m.opts.Config.Contexts {
		if m.hasCtx && c.Name == m.activeCtx.Name {
			m.ctxCursor = i
			break
		}
	}
	m.view = viewContexts
}

func (m Model) handleContextsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	ctxs := m.opts.Config.Contexts
	switch msg.String() {
	case "ctrl+c":
		m.Close()
		return m, tea.Quit
	case "esc", "q":
		if m.engine != nil {
			m.view = viewMain
			return m, nil
		}
		m.Close()
		return m, tea.Quit
	case "up", "k":
		if len(ctxs) > 0 && m.ctxCursor > 0 {
			m.ctxCursor--
		}
		return m, nil
	case "down", "j":
		if len(ctxs) > 0 && m.ctxCursor < len(ctxs)-1 {
			m.ctxCursor++
		}
		return m, nil
	case "enter":
		if len(ctxs) == 0 || m.ctxCursor < 0 || m.ctxCursor >= len(ctxs) {
			return m, nil
		}
		chosen := ctxs[m.ctxCursor]
		m.connecting = true
		m.connReqID++
		m.statusErr = ""
		m.statusMsg = fmt.Sprintf("Connecting to %s...", chosen.Name)
		m.view = viewMain
		return m, tea.Batch(m.connectCmd(m.connReqID, chosen), m.spinner.Tick)
	}
	return m, nil
}

type optionItem struct {
	key         string
	label       string
	value       string
	enabled     bool
	isBool      bool
	description string
}

func (m Model) optionItems() []optionItem {
	items := []optionItem{
		{
			key:         "mode",
			label:       "Dump mode",
			value:       string(m.dumpOpts.Mode),
			description: "Cycle: schema+data → schema-only → data-only",
		},
		{
			key:         "gzip",
			label:       "Gzip compression",
			enabled:     m.dumpOpts.Gzip,
			isBool:      true,
			description: "Compress output stream as .gz",
		},
	}

	if m.isPostgres() {
		items = append(items,
			optionItem{
				key:         "no-owner",
				label:       "No owner (--no-owner)",
				enabled:     m.dumpOpts.NoOwner,
				isBool:      true,
				description: "Skip commands to set object ownership",
			},
			optionItem{
				key:         "no-privileges",
				label:       "No privileges (--no-privileges)",
				enabled:     m.dumpOpts.NoPrivileges,
				isBool:      true,
				description: "Skip GRANT/REVOKE privilege statements",
			},
			optionItem{
				key:         "clean",
				label:       "Clean (--clean)",
				enabled:     m.dumpOpts.Clean,
				isBool:      true,
				description: "Drop database objects before recreating",
			},
			optionItem{
				key:         "format",
				label:       "Format (-F)",
				value:       m.pgFormat(),
				description: "Cycle: plain (SQL text) ↔ custom (pg_restore archive)",
			},
		)
	} else {
		items = append(items,
			optionItem{
				key:         "single-transaction",
				label:       "Single transaction (--single-transaction)",
				enabled:     m.dumpOpts.SingleTransaction,
				isBool:      true,
				description: "Consistent InnoDB snapshot without locking tables",
			},
			optionItem{
				key:         "routines",
				label:       "Routines (--routines)",
				enabled:     m.dumpOpts.Routines,
				isBool:      true,
				description: "Include stored procedures and functions",
			},
			optionItem{
				key:         "triggers",
				label:       "Triggers (--triggers)",
				enabled:     m.dumpOpts.Triggers,
				isBool:      true,
				description: "Include table triggers",
			},
			optionItem{
				key:         "no-tablespaces",
				label:       "No tablespaces (--no-tablespaces)",
				enabled:     m.dumpOpts.NoTablespaces,
				isBool:      true,
				description: "Avoid PROCESS privilege errors on managed MySQL",
			},
		)
	}

	return items
}

func (m *Model) toggleOption(key string) {
	switch key {
	case "mode":
		m.dumpOpts.Mode = m.dumpOpts.Mode.Next()
	case "gzip":
		m.dumpOpts.Gzip = !m.dumpOpts.Gzip
	case "single-transaction":
		m.dumpOpts.SingleTransaction = !m.dumpOpts.SingleTransaction
	case "routines":
		m.dumpOpts.Routines = !m.dumpOpts.Routines
	case "triggers":
		m.dumpOpts.Triggers = !m.dumpOpts.Triggers
	case "no-tablespaces":
		m.dumpOpts.NoTablespaces = !m.dumpOpts.NoTablespaces
	case "no-owner":
		m.dumpOpts.NoOwner = !m.dumpOpts.NoOwner
	case "no-privileges":
		m.dumpOpts.NoPrivileges = !m.dumpOpts.NoPrivileges
	case "clean":
		m.dumpOpts.Clean = !m.dumpOpts.Clean
	case "format":
		if m.pgFormat() == "custom" {
			m.dumpOpts.Format = "plain"
		} else {
			m.dumpOpts.Format = "custom"
		}
	}
}

func (m Model) handleOptionsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	items := m.optionItems()
	switch msg.String() {
	case "ctrl+c":
		m.Close()
		return m, tea.Quit
	case "esc", "q", "o":
		if m.returnView == viewDumpConfirm {
			m.refreshDumpPreview()
			m.view = viewDumpConfirm
		} else {
			m.view = viewMain
		}
		return m, nil
	case "up", "k":
		if m.optCursor > 0 {
			m.optCursor--
		}
		return m, nil
	case "down", "j":
		if m.optCursor < len(items)-1 {
			m.optCursor++
		}
		return m, nil
	case " ", "enter", "left", "right", "h", "l":
		if m.optCursor >= 0 && m.optCursor < len(items) {
			m.toggleOption(items[m.optCursor].key)
		}
		return m, nil
	}
	return m, nil
}

func (m Model) openDumpConfirm() (tea.Model, tea.Cmd) {
	if m.engine == nil {
		m.statusErr = "Not connected to a database context"
		return m, nil
	}
	if m.activeDB == "" {
		m.statusErr = "Select a database first"
		return m, nil
	}
	m.refreshDumpPreview()
	m.view = viewDumpConfirm
	return m, nil
}

func (m *Model) refreshDumpPreview() {
	opts := m.currentDumpOptions()
	filename := dump.OutputFilename(m.activeDB, opts, m.now())
	m.pendingOutputPath = filepath.Join(m.opts.Config.ResolvedOutputDir(), filename)
	if m.engine != nil {
		cmdStr, err := dump.FormatEquivalentCommand(m.engine, opts, m.pendingOutputPath)
		if err != nil {
			m.pendingDumpCmd = fmt.Sprintf("(command preview unavailable: %v)", err)
		} else {
			m.pendingDumpCmd = cmdStr
		}
	}
}

func (m Model) handleDumpConfirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.Close()
		return m, tea.Quit
	case "esc", "q":
		m.view = viewMain
		return m, nil
	case "o":
		m.returnView = viewDumpConfirm
		m.optCursor = 0
		m.view = viewOptions
		return m, nil
	case "enter":
		return m.startDump()
	}
	return m, nil
}

func (m Model) startDump() (tea.Model, tea.Cmd) {
	opts := m.currentDumpOptions()
	tablesForProgress := m.tablesForDumpProgress()
	outPath := m.pendingOutputPath
	if outPath == "" {
		outPath = filepath.Join(m.opts.Config.ResolvedOutputDir(), dump.OutputFilename(m.activeDB, opts, m.now()))
		m.pendingOutputPath = outPath
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.dumpCancel = cancel
	m.dumpProg = dump.Progress{
		OutputPath:  outPath,
		TotalTables: len(tablesForProgress),
	}
	m.dumpLogs = nil
	m.dumpLogOffset = 0
	m.dumpDone = false
	m.dumpErr = nil
	m.view = viewDumping

	ch := make(chan dump.Progress, 64)
	eng := m.engine

	go func() {
		defer close(ch)
		sentDone := false
		err := dump.Run(ctx, eng, opts, tablesForProgress, outPath, func(p dump.Progress) {
			if p.Done {
				sentDone = true
			}
			if p.Done || p.LogLine != "" || p.Err != nil {
				ch <- p
				return
			}
			select {
			case ch <- p:
			default:
			}
		})
		if !sentDone {
			ch <- dump.Progress{
				Done:       true,
				Err:        err,
				OutputPath: outPath,
				Percent:    1.0,
			}
		}
	}()

	return m, tea.Batch(waitForProgress(ch), m.spinner.Tick)
}

func (m Model) handleDumpingKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "esc":
		if !m.dumpDone {
			if m.dumpCancel != nil {
				m.dumpCancel()
				m.dumpCancel = nil
				m.appendDumpLog("Cancelling dump...")
			}
			return m, nil
		}
		m.view = viewMain
		return m, nil
	case "enter", "q":
		if m.dumpDone {
			m.view = viewMain
			return m, nil
		}
		return m, nil
	case "up", "k":
		if m.dumpLogOffset > 0 {
			m.dumpLogOffset--
		}
		return m, nil
	case "down", "j":
		maxOff := len(m.dumpLogs) - 8
		if maxOff < 0 {
			maxOff = 0
		}
		if m.dumpLogOffset < maxOff {
			m.dumpLogOffset++
		}
		return m, nil
	}
	return m, nil
}

func (m Model) openRestoreModal() (tea.Model, tea.Cmd) {
	if m.engine == nil {
		m.statusErr = "Not connected to a database context"
		return m, nil
	}
	if m.activeDB == "" {
		m.statusErr = "Select a target database first"
		return m, nil
	}

	if m.lastDumpPath != "" {
		m.restorePathInput.SetValue(m.lastDumpPath)
	} else if strings.TrimSpace(m.restorePathInput.Value()) == "" {
		m.restorePathInput.SetValue(m.opts.Config.ResolvedOutputDir() + string(os.PathSeparator))
	}
	m.restorePathInput.CursorEnd()
	m.restoreConfirmInput.SetValue("")
	m.restoreConfirmInput.Placeholder = fmt.Sprintf("type %q to confirm", m.activeDB)
	m.restoreFocusField = 0
	m.restorePathInput.Focus()
	m.restoreConfirmInput.Blur()
	m.restoreRunning = false
	m.restoreDone = false
	m.restoreErr = nil
	m.restoreLogs = nil
	m.view = viewRestore

	return m, textinput.Blink
}

func (m Model) currentRestoreOptions() engine.RestoreOptions {
	path := config.ExpandPath(strings.TrimSpace(m.restorePathInput.Value()))
	lower := strings.ToLower(path)
	gzipped := strings.HasSuffix(lower, ".gz")
	format := "plain"
	if strings.HasSuffix(lower, ".dump") || strings.HasSuffix(lower, ".backup") || strings.HasSuffix(lower, ".fc") {
		format = "custom"
	}
	return engine.RestoreOptions{
		Conn:     connConfigFromContext(m.activeCtx),
		Database: m.activeDB,
		FilePath: path,
		Gzip:     gzipped,
		Format:   format,
	}
}

func (m Model) handleRestoreKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.restoreRunning {
		switch msg.String() {
		case "ctrl+c", "esc":
			if m.restoreCancel != nil {
				m.restoreCancel()
				m.restoreCancel = nil
				m.restoreLogs = append(m.restoreLogs, "Cancelling restore...")
			}
		}
		return m, nil
	}

	if m.restoreDone {
		switch msg.String() {
		case "enter", "esc", "q":
			m.view = viewMain
			return m, nil
		case "ctrl+c":
			m.Close()
			return m, tea.Quit
		}
		return m, nil
	}

	switch msg.String() {
	case "ctrl+c":
		m.Close()
		return m, tea.Quit
	case "esc":
		m.restorePathInput.Blur()
		m.restoreConfirmInput.Blur()
		m.view = viewMain
		return m, nil
	case "tab", "shift+tab", "up", "down":
		if m.restoreFocusField == 0 {
			m.restoreFocusField = 1
			m.restorePathInput.Blur()
			m.restoreConfirmInput.Focus()
		} else {
			m.restoreFocusField = 0
			m.restoreConfirmInput.Blur()
			m.restorePathInput.Focus()
		}
		return m, textinput.Blink
	case "enter":
		path := strings.TrimSpace(m.restorePathInput.Value())
		if path == "" {
			m.restoreErr = errors.New("dump file path is required")
			m.restoreFocusField = 0
			m.restorePathInput.Focus()
			m.restoreConfirmInput.Blur()
			return m, nil
		}
		confirm := strings.TrimSpace(m.restoreConfirmInput.Value())
		if m.restoreFocusField == 0 && confirm != m.activeDB {
			m.restoreFocusField = 1
			m.restorePathInput.Blur()
			m.restoreConfirmInput.Focus()
			m.restoreErr = nil
			return m, textinput.Blink
		}
		if confirm != m.activeDB {
			m.restoreErr = fmt.Errorf("confirmation mismatch: type %q exactly to proceed", m.activeDB)
			return m, nil
		}
		return m.startRestore()
	}

	var cmd tea.Cmd
	m.restoreErr = nil
	if m.restoreFocusField == 0 {
		m.restorePathInput, cmd = m.restorePathInput.Update(msg)
	} else {
		m.restoreConfirmInput, cmd = m.restoreConfirmInput.Update(msg)
	}
	return m, cmd
}

func (m Model) startRestore() (tea.Model, tea.Cmd) {
	restoreOpts := m.currentRestoreOptions()
	ctx, cancel := context.WithCancel(context.Background())
	m.restoreCancel = cancel
	m.restoreRunning = true
	m.restoreDone = false
	m.restoreErr = nil
	m.restoreLogs = []string{fmt.Sprintf("Starting restore into %s from %s...", restoreOpts.Database, restoreOpts.FilePath)}
	m.restorePathInput.Blur()
	m.restoreConfirmInput.Blur()

	ch := make(chan restoreEvent, 64)
	eng := m.engine

	go func() {
		defer close(ch)
		err := dump.Restore(ctx, eng, restoreOpts, func(line string) {
			if line != "" {
				ch <- restoreEvent{logLine: line}
			}
		})
		ch <- restoreEvent{done: true, err: err}
	}()

	return m, tea.Batch(waitForRestore(ch), m.spinner.Tick)
}

func (m Model) handleHelpKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.Close()
		return m, tea.Quit
	case "esc", "q", "?", "enter":
		m.view = viewMain
		return m, nil
	}
	return m, nil
}

// --- Engine & async commands ---

func (m Model) connectCmd(reqID int, ctxCfg config.ContextConfig) tea.Cmd {
	isDemo := m.opts.Demo
	return func() tea.Msg {
		eng, err := instantiateEngine(ctxCfg.Engine, isDemo)
		if err != nil {
			return connectedMsg{reqID: reqID, ctxCfg: ctxCfg, err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		connCfg := connConfigFromContext(ctxCfg)
		if err := eng.Connect(ctx, connCfg); err != nil {
			_ = engine.Close(eng)
			return connectedMsg{reqID: reqID, ctxCfg: ctxCfg, err: err}
		}

		dbs, err := eng.ListDatabases(ctx)
		if err != nil {
			_ = engine.Close(eng)
			return connectedMsg{reqID: reqID, ctxCfg: ctxCfg, err: err}
		}

		return connectedMsg{
			reqID:   reqID,
			ctxCfg:  ctxCfg,
			eng:     eng,
			version: engine.Version(eng),
			dbs:     dbs,
		}
	}
}

func (m Model) loadTablesCmd(reqID int, eng engine.Engine, db string) tea.Cmd {
	return func() tea.Msg {
		if eng == nil {
			return tablesLoadedMsg{reqID: reqID, db: db, err: errors.New("no active engine")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		tables, err := eng.ListTables(ctx, db)
		return tablesLoadedMsg{
			reqID:  reqID,
			db:     db,
			tables: tables,
			err:    err,
		}
	}
}

func waitForProgress(ch <-chan dump.Progress) tea.Cmd {
	return func() tea.Msg {
		p, ok := <-ch
		if !ok {
			return dumpProgressMsg{
				progress: dump.Progress{Done: true},
				closed:   true,
			}
		}
		return dumpProgressMsg{progress: p, ch: ch}
	}
}

func waitForRestore(ch <-chan restoreEvent) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return restoreEventMsg{done: true, closed: true}
		}
		return restoreEventMsg{
			logLine: ev.logLine,
			done:    ev.done,
			err:     ev.err,
			ch:      ch,
		}
	}
}

func instantiateEngine(engineName string, demoMode bool) (engine.Engine, error) {
	if demoMode && !strings.HasPrefix(strings.ToLower(engineName), "demo-") {
		if eng, err := engine.New("demo-" + engineName); err == nil {
			return eng, nil
		}
	}
	return engine.New(engineName)
}

func connConfigFromContext(c config.ContextConfig) engine.ConnConfig {
	pw, _ := c.ResolvePassword()
	return engine.ConnConfig{
		Host:        c.Host,
		Port:        c.Port,
		User:        c.User,
		Password:    pw,
		PasswordEnv: c.PasswordEnv,
		Database:    c.Database,
		SSLMode:     c.SSLMode,
	}
}

// --- Selection & filtering helpers ---

func (m Model) ensureHighlightedDBLoaded() (Model, tea.Cmd) {
	dbs := m.filteredDatabases()
	if len(dbs) == 0 || m.dbCursor < 0 || m.dbCursor >= len(dbs) {
		return m, nil
	}
	target := dbs[m.dbCursor].Name
	if target == m.activeDB && !m.loadingTables {
		return m, nil
	}
	if m.engine == nil {
		return m, nil
	}
	m.loadingTables = true
	m.tableReqID++
	return m, tea.Batch(m.loadTablesCmd(m.tableReqID, m.engine, target), m.spinner.Tick)
}

func (m Model) filteredDatabases() []engine.Database {
	if strings.TrimSpace(m.dbFilter) == "" {
		return m.databases
	}
	q := strings.ToLower(strings.TrimSpace(m.dbFilter))
	out := make([]engine.Database, 0, len(m.databases))
	for _, db := range m.databases {
		if strings.Contains(strings.ToLower(db.Name), q) {
			out = append(out, db)
		}
	}
	return out
}

func (m Model) filteredTables() []engine.Table {
	if strings.TrimSpace(m.tableFilter) == "" {
		return m.tables
	}
	q := strings.ToLower(strings.TrimSpace(m.tableFilter))
	out := make([]engine.Table, 0, len(m.tables))
	for _, t := range m.tables {
		if strings.Contains(strings.ToLower(t.DisplayName()), q) ||
			strings.Contains(strings.ToLower(t.QualifiedName()), q) {
			out = append(out, t)
		}
	}
	return out
}

func (m *Model) toggleCurrentTable() {
	tables := m.filteredTables()
	if len(tables) == 0 || m.tableCursor < 0 || m.tableCursor >= len(tables) {
		return
	}
	key := tables[m.tableCursor].QualifiedName()
	if m.selected[key] {
		delete(m.selected, key)
	} else {
		m.selected[key] = true
	}
}

func (m *Model) toggleSelectAllVisible() {
	tables := m.filteredTables()
	if len(tables) == 0 {
		return
	}
	allSelected := true
	for _, t := range tables {
		if !m.selected[t.QualifiedName()] {
			allSelected = false
			break
		}
	}
	if allSelected {
		for _, t := range tables {
			delete(m.selected, t.QualifiedName())
		}
	} else {
		for _, t := range tables {
			m.selected[t.QualifiedName()] = true
		}
	}
}

func (m Model) selectedTables() []engine.Table {
	var out []engine.Table
	for _, t := range m.tables {
		if m.selected[t.QualifiedName()] {
			out = append(out, t)
		}
	}
	return out
}

func (m Model) selectedStats() (count int, totalBytes int64) {
	for _, t := range m.tables {
		if m.selected[t.QualifiedName()] {
			count++
			totalBytes += t.SizeBytes
		}
	}
	return count, totalBytes
}

func (m Model) currentDumpOptions() engine.DumpOptions {
	opts := m.dumpOpts
	opts.Conn = connConfigFromContext(m.activeCtx)
	opts.Database = m.activeDB
	sel := m.selectedTables()
	// Empty Tables slice means dump the entire database.
	if len(sel) > 0 && len(sel) < len(m.tables) {
		opts.Tables = sel
	} else {
		opts.Tables = nil
	}
	return opts
}

func (m Model) tablesForDumpProgress() []engine.Table {
	sel := m.selectedTables()
	if len(sel) > 0 {
		return sel
	}
	return m.tables
}

func (m Model) isPostgres() bool {
	return strings.Contains(strings.ToLower(m.activeCtx.Engine), "postgres")
}

func (m Model) pgFormat() string {
	if m.dumpOpts.Format == "" {
		return "plain"
	}
	return m.dumpOpts.Format
}

func (m *Model) appendDumpLog(line string) {
	const maxLogs = 200
	m.dumpLogs = append(m.dumpLogs, line)
	if len(m.dumpLogs) > maxLogs {
		m.dumpLogs = m.dumpLogs[len(m.dumpLogs)-maxLogs:]
	}
	// Auto-scroll log to bottom.
	if len(m.dumpLogs) > 8 {
		m.dumpLogOffset = len(m.dumpLogs) - 8
	} else {
		m.dumpLogOffset = 0
	}
}

func (m Model) mainListHeight() int {
	fixed := 8 // top border, pane header, separator, mid divider, options, divider, footer, bottom border
	if m.input != inputNone || m.statusErr != "" || m.statusMsg != "" {
		fixed++
	}
	h := m.height - fixed
	if h < 3 {
		h = 3
	}
	return h
}

func ensureVisible(cursor, offset, viewHeight int) int {
	if viewHeight < 1 {
		return 0
	}
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+viewHeight {
		offset = cursor - viewHeight + 1
	}
	if offset < 0 {
		offset = 0
	}
	return offset
}

// --- Rendering (View) ---

// View renders the active TUI screen.
func (m Model) View() string {
	switch m.view {
	case viewContexts:
		return m.renderContextsView()
	case viewOptions:
		return m.renderOptionsView()
	case viewDumpConfirm:
		return m.renderDumpConfirmView()
	case viewDumping:
		return m.renderDumpingView()
	case viewRestore:
		return m.renderRestoreView()
	case viewHelp:
		return m.renderHelpView()
	default:
		return m.renderMainView()
	}
}

func (m Model) frameWidth() int {
	w := m.width
	if w <= 0 {
		w = 100
	}
	if w < 44 {
		w = 44
	}
	return w
}

func (m Model) renderHeaderBorder(totalW int) string {
	border := m.theme.borderActive
	var leftParts []string
	leftParts = append(leftParts, m.theme.brand.Render("dumpster"))

	if m.hasCtx {
		ver := m.serverVersion
		if ver == "" {
			ver = m.activeCtx.Engine
		}
		ctxStr := fmt.Sprintf("%s %s %s",
			m.theme.ctxLabel.Render("─ ctx:"),
			m.theme.ctxName.Render(m.activeCtx.Name),
			m.theme.ctxVersion.Render("("+ver+")"),
		)
		leftParts = append(leftParts, ctxStr)
	} else {
		leftParts = append(leftParts, m.theme.ctxLabel.Render("─ no context"))
	}

	if m.opts.Demo {
		leftParts = append(leftParts, m.theme.demoBadge.Render("DEMO"))
	}

	left := " " + strings.Join(leftParts, " ") + " "
	right := " " + m.theme.shortcutKey.Render("<?>") + " " + m.theme.helpHint.Render("help") + " "

	innerW := totalW - 2
	fill := innerW - lipgloss.Width(left) - lipgloss.Width(right)
	if fill < 1 {
		// Compact fallback for very narrow terminals.
		left = " " + m.theme.brand.Render("dumpster") + " "
		fill = innerW - lipgloss.Width(left) - lipgloss.Width(right)
		if fill < 0 {
			fill = 0
		}
	}

	return border.Render("┌") + left + border.Render(strings.Repeat("─", fill)) + right + border.Render("┐")
}

func (m Model) renderMainView() string {
	totalW := m.frameWidth()
	innerW := totalW - 2 // excluding outer │ and │

	leftW := innerW / 4
	if leftW < 20 {
		leftW = 20
	}
	if leftW > 32 {
		leftW = 32
	}
	if innerW < 48 {
		leftW = innerW / 3
		if leftW < 12 {
			leftW = 12
		}
	}
	rightW := innerW - leftW - 1 // 1 column for center │
	if rightW < 20 {
		rightW = 20
	}

	listH := m.mainListHeight()

	outerBorder := m.theme.borderActive
	dbBorder := m.theme.borderInactive
	tblBorder := m.theme.borderInactive
	if m.focus == focusDatabases {
		dbBorder = m.theme.borderActive
	} else {
		tblBorder = m.theme.borderActive
	}
	midPipe := m.theme.borderActive.Render("│")

	var lines []string

	// Top header border.
	lines = append(lines, m.renderHeaderBorder(totalW))

	// Pane headers.
	dbTitleStyle := m.theme.paneTitleInactive
	tblTitleStyle := m.theme.paneTitleInactive
	if m.focus == focusDatabases {
		dbTitleStyle = m.theme.paneTitleActive
	} else {
		tblTitleStyle = m.theme.paneTitleActive
	}

	dbHeaderText := "Databases"
	if m.dbFilter != "" {
		dbHeaderText += " " + m.theme.filterBadge.Render("/"+Truncate(m.dbFilter, 10))
	}
	leftHeader := padRight(" "+dbTitleStyle.Render(dbHeaderText), leftW)

	rightHeader := m.renderTablePaneHeader(rightW, tblTitleStyle)
	lines = append(lines, outerBorder.Render("│")+leftHeader+midPipe+rightHeader+outerBorder.Render("│"))

	// Pane underline separators.
	leftSep := " " + dbBorder.Render(strings.Repeat("─", maxInt(leftW-2, 1))) + " "
	rightSep := " " + tblBorder.Render(strings.Repeat("─", maxInt(rightW-2, 1))) + " "
	lines = append(lines, outerBorder.Render("│")+leftSep+midPipe+rightSep+outerBorder.Render("│"))

	// Build pane content rows.
	leftRows := m.renderDatabaseRows(leftW, listH)
	rightRows := m.renderTableRows(rightW, listH)

	for i := 0; i < listH; i++ {
		lines = append(lines, outerBorder.Render("│")+leftRows[i]+midPipe+rightRows[i]+outerBorder.Render("│"))
	}

	// Divider joining the two panes.
	lines = append(lines,
		outerBorder.Render("├")+
			outerBorder.Render(strings.Repeat("─", leftW))+
			outerBorder.Render("┴")+
			outerBorder.Render(strings.Repeat("─", rightW))+
			outerBorder.Render("┤"),
	)

	// Options summary bar.
	optLine := m.renderOptionsSummary(innerW - 2)
	lines = append(lines, outerBorder.Render("│")+" "+padRight(optLine, innerW-2)+" "+outerBorder.Render("│"))

	// Optional inline input (filter/command) or status message row.
	if m.input == inputFilter {
		scope := "tables"
		if m.focus == focusDatabases {
			scope = "databases"
		}
		bar := m.theme.filterPrompt.Render("Filter ("+scope+"): ") + m.filterInput.View()
		lines = append(lines, outerBorder.Render("│")+" "+padRight(bar, innerW-2)+" "+outerBorder.Render("│"))
	} else if m.input == inputCommand {
		bar := m.theme.commandPrompt.Render("Command ") + m.cmdInput.View()
		lines = append(lines, outerBorder.Render("│")+" "+padRight(bar, innerW-2)+" "+outerBorder.Render("│"))
	} else if m.statusErr != "" {
		bar := m.theme.statusErr.Render("✗ " + Truncate(m.statusErr, innerW-4))
		lines = append(lines, outerBorder.Render("│")+" "+padRight(bar, innerW-2)+" "+outerBorder.Render("│"))
	} else if m.statusMsg != "" {
		bar := m.theme.statusInfo.Render("● " + Truncate(m.statusMsg, innerW-4))
		lines = append(lines, outerBorder.Render("│")+" "+padRight(bar, innerW-2)+" "+outerBorder.Render("│"))
	}

	// Divider above footer.
	lines = append(lines, outerBorder.Render("├")+outerBorder.Render(strings.Repeat("─", innerW))+outerBorder.Render("┤"))

	// Footer shortcut bar.
	footer := m.renderFooterShortcuts(innerW - 2)
	lines = append(lines, outerBorder.Render("│")+" "+padRight(footer, innerW-2)+" "+outerBorder.Render("│"))

	// Bottom border.
	lines = append(lines, outerBorder.Render("└")+outerBorder.Render(strings.Repeat("─", innerW))+outerBorder.Render("┘"))

	return strings.Join(lines, "\n")
}

func (m Model) renderTablePaneHeader(width int, titleStyle lipgloss.Style) string {
	dbLabel := m.activeDB
	if dbLabel == "" {
		dbLabel = "─"
	}

	left := " " + titleStyle.Render("Tables: "+dbLabel)
	if m.tableFilter != "" {
		left += " " + m.theme.filterBadge.Render("/"+Truncate(m.tableFilter, 12))
	}

	selCount, selBytes := m.selectedStats()
	if len(m.tables) > 0 && selCount > 0 {
		summary := fmt.Sprintf("%d/%d selected • %s", selCount, len(m.tables), FormatBytes(selBytes))
		if width-lipgloss.Width(left) > len(summary)+24 {
			left += "  " + m.theme.selectedSummary.Render(summary)
		}
	}

	const rowsColW = 11
	const sizeColW = 9
	right := m.theme.colHeader.Render(padLeft("Rows", rowsColW)) + " " +
		m.theme.colHeader.Render(padLeft("Size", sizeColW)) + " "

	return padRight(fitLine(left, right, width), width)
}

func (m Model) renderDatabaseRows(width, height int) []string {
	rows := make([]string, height)
	if m.connecting {
		rows[0] = padRight(" "+m.spinner.View()+" "+m.theme.statusInfo.Render("Connecting..."), width)
		for i := 1; i < height; i++ {
			rows[i] = strings.Repeat(" ", width)
		}
		return rows
	}

	dbs := m.filteredDatabases()
	if len(dbs) == 0 {
		msg := "No databases"
		if m.dbFilter != "" {
			msg = "No matching DBs"
		}
		rows[0] = padRight(" "+m.theme.rowDim.Render(msg), width)
		for i := 1; i < height; i++ {
			rows[i] = strings.Repeat(" ", width)
		}
		return rows
	}

	offset := ensureVisible(m.dbCursor, m.dbOffset, height)
	nameMax := width - 4
	if nameMax < 4 {
		nameMax = 4
	}

	for i := 0; i < height; i++ {
		idx := offset + i
		if idx >= len(dbs) {
			rows[i] = strings.Repeat(" ", width)
			continue
		}
		db := dbs[idx]
		isCursor := idx == m.dbCursor
		isActive := db.Name == m.activeDB

		prefix := "  "
		if isCursor || isActive {
			prefix = "> "
		}
		label := Truncate(db.Name, nameMax)
		raw := " " + prefix + label

		if isCursor && m.focus == focusDatabases {
			rows[i] = m.theme.cursorActive.Render(padRight(raw, width))
		} else if isCursor {
			rows[i] = m.theme.cursorInactive.Render(padRight(raw, width))
		} else if isActive {
			styled := " " + m.theme.dbCursor.Render("> ") + m.theme.rowText.Render(label)
			rows[i] = padRight(styled, width)
		} else {
			styled := "   " + m.theme.rowDim.Render(label)
			rows[i] = padRight(styled, width)
		}
	}

	return rows
}

func (m Model) renderTableRows(width, height int) []string {
	rows := make([]string, height)
	if m.connecting || m.loadingTables {
		msg := "Loading tables..."
		if m.connecting {
			msg = "Waiting for connection..."
		}
		rows[0] = padRight(" "+m.spinner.View()+" "+m.theme.statusInfo.Render(msg), width)
		for i := 1; i < height; i++ {
			rows[i] = strings.Repeat(" ", width)
		}
		return rows
	}

	tables := m.filteredTables()
	if len(tables) == 0 {
		msg := "No tables found"
		if m.tableFilter != "" {
			msg = fmt.Sprintf("No tables matching %q", m.tableFilter)
		}
		rows[0] = padRight(" "+m.theme.rowDim.Render(msg), width)
		for i := 1; i < height; i++ {
			rows[i] = strings.Repeat(" ", width)
		}
		return rows
	}

	offset := ensureVisible(m.tableCursor, m.tableOffset, height)

	const rowsColW = 11
	const sizeColW = 9
	// Layout: " [x] <name>  <rows:11> <size:9> "
	nameColW := width - (1 + 4 + 2 + rowsColW + 1 + sizeColW + 1)
	if nameColW < 8 {
		nameColW = 8
	}

	for i := 0; i < height; i++ {
		idx := offset + i
		if idx >= len(tables) {
			rows[i] = strings.Repeat(" ", width)
			continue
		}
		t := tables[idx]
		checked := m.selected[t.QualifiedName()]
		isCursor := idx == m.tableCursor

		name := Truncate(t.DisplayName(), nameColW)
		rowStr := padLeft(FormatInt(t.RowCount), rowsColW)
		sizeStr := padLeft(FormatBytes(t.SizeBytes), sizeColW)

		if isCursor && m.focus == focusTables {
			checkMark := "[ ]"
			if checked {
				checkMark = "[x]"
			}
			line := fmt.Sprintf(" %s %s  %s %s ", checkMark, padRight(name, nameColW), rowStr, sizeStr)
			rows[i] = m.theme.cursorActive.Render(padRight(line, width))
			continue
		}

		checkRendered := m.theme.checkOff.Render("[ ]")
		nameRendered := m.theme.rowText.Render(padRight(name, nameColW))
		if checked {
			checkRendered = m.theme.checkOn.Render("[x]")
		}

		if isCursor {
			checkMark := "[ ]"
			if checked {
				checkMark = "[x]"
			}
			line := fmt.Sprintf(" %s %s  %s %s ", checkMark, padRight(name, nameColW), rowStr, sizeStr)
			rows[i] = m.theme.cursorInactive.Render(padRight(line, width))
			continue
		}

		line := fmt.Sprintf(" %s %s  %s %s ",
			checkRendered,
			nameRendered,
			m.theme.rowNum.Render(rowStr),
			m.theme.rowNum.Render(sizeStr),
		)
		rows[i] = padRight(line, width)
	}

	return rows
}

func (m Model) renderOptionsSummary(maxW int) string {
	chip := func(label string, on bool) string {
		if on {
			return "[" + m.theme.optionOn.Render(label+" ✓") + "]"
		}
		return "[" + m.theme.optionOff.Render(label+" ✗") + "]"
	}

	parts := []string{
		m.theme.optionLabel.Render("Options:"),
		"[" + m.theme.optionChip.Render(string(m.dumpOpts.Mode)) + "]",
	}

	if m.isPostgres() {
		parts = append(parts,
			chip("no-owner", m.dumpOpts.NoOwner),
			"["+m.theme.optionChip.Render("format: "+m.pgFormat())+"]",
			chip("gzip", m.dumpOpts.Gzip),
		)
		if m.dumpOpts.Clean {
			parts = append(parts, chip("clean", true))
		}
		if m.dumpOpts.NoPrivileges {
			parts = append(parts, chip("no-privileges", true))
		}
	} else {
		parts = append(parts,
			chip("single-transaction", m.dumpOpts.SingleTransaction),
			chip("routines", m.dumpOpts.Routines),
			chip("gzip", m.dumpOpts.Gzip),
		)
		if m.dumpOpts.NoTablespaces {
			parts = append(parts, chip("no-tablespaces", true))
		}
	}

	left := strings.Join(parts, "  ")

	// Right-aligned selected summary when tables are loaded.
	selCount, selBytes := m.selectedStats()
	if len(m.tables) > 0 {
		var rightText string
		if selCount > 0 {
			rightText = m.theme.selectedSummary.Render(fmt.Sprintf("%d/%d selected • %s", selCount, len(m.tables), FormatBytes(selBytes)))
		} else {
			var allBytes int64
			for _, t := range m.tables {
				allBytes += t.SizeBytes
			}
			rightText = m.theme.rowDim.Render(fmt.Sprintf("all %d tables • %s", len(m.tables), FormatBytes(allBytes)))
		}
		if lipgloss.Width(left)+lipgloss.Width(rightText)+2 <= maxW {
			return fitLine(left, rightText, maxW)
		}
	}

	return left
}

func (m Model) renderFooterShortcuts(maxW int) string {
	type shortcut struct {
		key  string
		desc string
	}
	shortcuts := []shortcut{
		{"<space>", "mark"},
		{"<a>", "all"},
		{"<d>", "dump"},
		{"<r>", "restore"},
		{"<o>", "options"},
		{"</>", "filter"},
		{"<:ctx>", "context"},
		{"<q>", "quit"},
	}

	var out strings.Builder
	curW := 0
	for i, sc := range shortcuts {
		item := m.theme.shortcutKey.Render(sc.key) + " " + m.theme.shortcutDesc.Render(sc.desc)
		sep := ""
		if i > 0 {
			sep = "  "
		}
		w := lipgloss.Width(sep) + lipgloss.Width(item)
		if curW+w > maxW {
			break
		}
		out.WriteString(sep)
		out.WriteString(item)
		curW += w
	}
	return out.String()
}

// --- Modal Views ---

func (m Model) centerModal(content string) string {
	w := m.frameWidth()
	h := m.height
	if h < 12 {
		h = 12
	}
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, content)
}

func (m Model) renderContextsView() string {
	modalW := minInt(m.frameWidth()-6, 78)
	if modalW < 40 {
		modalW = 40
	}

	var b strings.Builder
	b.WriteString(m.theme.modalTitle.Render("Contexts (:ctx)"))
	if m.opts.Demo {
		b.WriteString("  " + m.theme.demoBadge.Render("DEMO"))
	}
	b.WriteString("\n\n")

	if m.statusErr != "" {
		b.WriteString(m.theme.statusErr.Render("✗ "+m.statusErr) + "\n\n")
	}

	ctxs := m.opts.Config.Contexts
	if len(ctxs) == 0 {
		b.WriteString(m.theme.rowDim.Render("No contexts configured yet.\n\n"))
		b.WriteString(m.theme.rowText.Render("Create ~/.config/dumpster/config.yaml or launch with --demo:\n"))
		b.WriteString(m.theme.optionChip.Render("  dumpster --demo") + "\n")
	} else {
		for i, c := range ctxs {
			activeMark := "  "
			if m.hasCtx && m.engine != nil && c.Name == m.activeCtx.Name {
				activeMark = "● "
			}
			addr := fmt.Sprintf("%s@%s:%d", c.User, c.Host, c.Port)
			row := fmt.Sprintf(" %s%-18s %-12s %s", activeMark, Truncate(c.Name, 18), c.Engine, addr)
			if i == m.ctxCursor {
				b.WriteString(m.theme.cursorActive.Render(padRight(row, modalW-6)) + "\n")
			} else {
				if activeMark != "  " {
					b.WriteString(m.theme.statusOK.Render(" ● ") +
						m.theme.rowText.Render(fmt.Sprintf("%-18s ", Truncate(c.Name, 18))) +
						m.theme.ctxVersion.Render(fmt.Sprintf("%-12s ", c.Engine)) +
						m.theme.rowDim.Render(addr) + "\n")
				} else {
					b.WriteString("   " +
						m.theme.rowText.Render(fmt.Sprintf("%-18s ", Truncate(c.Name, 18))) +
						m.theme.ctxVersion.Render(fmt.Sprintf("%-12s ", c.Engine)) +
						m.theme.rowDim.Render(addr) + "\n")
				}
			}
		}
	}

	b.WriteString("\n")
	b.WriteString(m.theme.shortcutKey.Render("<↑/↓>") + " " + m.theme.shortcutDesc.Render("select") + "  " +
		m.theme.shortcutKey.Render("<enter>") + " " + m.theme.shortcutDesc.Render("connect") + "  " +
		m.theme.shortcutKey.Render("<esc>") + " " + m.theme.shortcutDesc.Render("back"))

	box := m.theme.modalBox.Width(modalW).Render(b.String())
	return m.centerModal(box)
}

func (m Model) renderOptionsView() string {
	modalW := minInt(m.frameWidth()-6, 86)
	if modalW < 46 {
		modalW = 46
	}
	innerW := modalW - 6

	var b strings.Builder
	b.WriteString(m.theme.modalTitle.Render(fmt.Sprintf("Dump Options ─ %s (%s)", m.activeCtx.Name, m.activeCtx.Engine)))
	b.WriteString("\n\n")

	items := m.optionItems()
	for i, it := range items {
		var valStr string
		if it.isBool {
			if it.enabled {
				valStr = "[✓]"
			} else {
				valStr = "[ ]"
			}
		} else {
			valStr = "[" + it.value + "]"
		}

		prefix := "  "
		if i == m.optCursor {
			prefix = "> "
		}

		if i == m.optCursor {
			line := fmt.Sprintf("%s%-38s %s", prefix, it.label, valStr)
			b.WriteString(m.theme.cursorActive.Render(padRight(line, innerW)) + "\n")
			b.WriteString("  " + m.theme.rowDim.Render(it.description) + "\n")
		} else {
			styledVal := m.theme.optionChip.Render(valStr)
			if it.isBool {
				if it.enabled {
					styledVal = m.theme.optionOn.Render(valStr)
				} else {
					styledVal = m.theme.optionOff.Render(valStr)
				}
			}
			b.WriteString(fmt.Sprintf("  %s %s\n", m.theme.rowText.Render(padRight(it.label, 38)), styledVal))
		}
	}

	// Live preview of equivalent command.
	b.WriteString("\n" + m.theme.modalSection.Render("Equivalent command") + "\n")
	opts := m.currentDumpOptions()
	previewDB := m.activeDB
	if previewDB == "" {
		previewDB = "database"
		opts.Database = previewDB
	}
	previewOut := filepath.Join(m.opts.Config.ResolvedOutputDir(), dump.OutputFilename(previewDB, opts, m.now()))
	cmdText := "(connect to preview command)"
	if m.engine != nil {
		if formatted, err := dump.FormatEquivalentCommand(m.engine, opts, previewOut); err == nil {
			cmdText = formatted
		} else {
			cmdText = err.Error()
		}
	}
	b.WriteString(m.theme.cmdBox.Width(innerW).Render(wrapText(cmdText, innerW-4)) + "\n\n")

	b.WriteString(m.theme.shortcutKey.Render("<↑/↓>") + " " + m.theme.shortcutDesc.Render("navigate") + "  " +
		m.theme.shortcutKey.Render("<space/enter>") + " " + m.theme.shortcutDesc.Render("toggle") + "  " +
		m.theme.shortcutKey.Render("<esc/q>") + " " + m.theme.shortcutDesc.Render("done"))

	box := m.theme.modalBox.Width(modalW).Render(b.String())
	return m.centerModal(box)
}

func (m Model) renderDumpConfirmView() string {
	modalW := minInt(m.frameWidth()-6, 90)
	if modalW < 48 {
		modalW = 48
	}
	innerW := modalW - 6

	sel := m.selectedTables()
	var tableSummary string
	var estBytes int64
	if len(sel) == 0 || len(sel) == len(m.tables) {
		for _, t := range m.tables {
			estBytes += t.SizeBytes
		}
		tableSummary = fmt.Sprintf("ALL tables (%d tables, ~%s)", len(m.tables), FormatBytes(estBytes))
	} else {
		names := make([]string, 0, len(sel))
		for _, t := range sel {
			names = append(names, t.DisplayName())
			estBytes += t.SizeBytes
		}
		joined := strings.Join(names, ", ")
		tableSummary = fmt.Sprintf("%d of %d tables (~%s): %s", len(sel), len(m.tables), FormatBytes(estBytes), Truncate(joined, innerW-36))
	}

	var b strings.Builder
	b.WriteString(m.theme.modalTitle.Render("Dump Preview & Confirm") + "\n\n")
	b.WriteString(m.theme.rowDim.Render("Context:  ") + m.theme.ctxName.Render(m.activeCtx.Name) + " " + m.theme.ctxVersion.Render("("+m.serverVersion+")") + "\n")
	b.WriteString(m.theme.rowDim.Render("Database: ") + m.theme.rowText.Render(m.activeDB) + "\n")
	b.WriteString(m.theme.rowDim.Render("Tables:   ") + m.theme.rowText.Render(tableSummary) + "\n")
	b.WriteString(m.theme.rowDim.Render("Output:   ") + m.theme.optionOn.Render(Truncate(m.pendingOutputPath, innerW-12)) + "\n")
	b.WriteString(m.theme.rowDim.Render("Mode:     ") + m.theme.optionChip.Render(string(m.dumpOpts.Mode)) +
		"  " + m.theme.rowDim.Render("Gzip: ") + m.theme.optionChip.Render(boolCheck(m.dumpOpts.Gzip)) + "\n\n")

	b.WriteString(m.theme.modalSection.Render("Equivalent command") + "\n")
	b.WriteString(m.theme.cmdBox.Width(innerW).Render(wrapText(m.pendingDumpCmd, innerW-4)) + "\n\n")

	b.WriteString(m.theme.shortcutKey.Render("<enter>") + " " + m.theme.statusOK.Render("start dump") + "  " +
		m.theme.shortcutKey.Render("<o>") + " " + m.theme.shortcutDesc.Render("options") + "  " +
		m.theme.shortcutKey.Render("<esc/q>") + " " + m.theme.shortcutDesc.Render("cancel"))

	box := m.theme.modalBox.Width(modalW).Render(b.String())
	return m.centerModal(box)
}

func (m Model) renderDumpingView() string {
	modalW := minInt(m.frameWidth()-6, 92)
	if modalW < 50 {
		modalW = 50
	}
	innerW := modalW - 6

	outFile := filepath.Base(m.dumpProg.OutputPath)
	if outFile == "" || outFile == "." {
		outFile = filepath.Base(m.pendingOutputPath)
	}

	var b strings.Builder
	titlePrefix := m.spinner.View() + " "
	if m.dumpDone {
		if m.dumpErr != nil {
			titlePrefix = m.theme.statusErr.Render("✗ ")
		} else {
			titlePrefix = m.theme.statusOK.Render("✓ ")
		}
	}
	b.WriteString(titlePrefix + m.theme.modalTitle.Render(fmt.Sprintf("Dumping: %s → %s", m.activeDB, outFile)) + "\n\n")

	// Progress bar line (README style).
	pct := m.dumpProg.Percent
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}
	barW := minInt(innerW-28, 44)
	if barW < 18 {
		barW = 18
	}
	bar := m.progressBar
	bar.Width = barW

	tableDetail := ""
	if m.dumpProg.CurrentTable != "" {
		if m.dumpProg.CurrentTableRows > 0 {
			tableDetail = fmt.Sprintf("%s (%s / %s rows)",
				m.dumpProg.CurrentTable,
				FormatInt(m.dumpProg.CurrentTableDone),
				FormatInt(m.dumpProg.CurrentTableRows),
			)
		} else {
			tableDetail = m.dumpProg.CurrentTable
		}
	} else if m.dumpProg.BytesWritten > 0 {
		tableDetail = fmt.Sprintf("%s written", FormatBytes(m.dumpProg.BytesWritten))
	} else if !m.dumpDone {
		tableDetail = "preparing..."
	}

	b.WriteString(" " + bar.ViewAs(pct) + "   " + m.theme.rowText.Render(tableDetail) + "\n\n")

	// Metrics row.
	var metrics []string
	if m.dumpProg.TotalTables > 0 {
		metrics = append(metrics, fmt.Sprintf("Tables: %d/%d", m.dumpProg.CompletedTables, m.dumpProg.TotalTables))
	}
	if m.dumpProg.BytesWritten > 0 {
		sizeInfo := fmt.Sprintf("Written: %s", FormatBytes(m.dumpProg.BytesWritten))
		if m.dumpProg.CompressedBytes > 0 {
			sizeInfo += fmt.Sprintf(" (%s gzip)", FormatBytes(m.dumpProg.CompressedBytes))
		}
		metrics = append(metrics, sizeInfo)
	}
	if m.dumpProg.Elapsed > 0 {
		metrics = append(metrics, fmt.Sprintf("Elapsed: %s", FormatDuration(m.dumpProg.Elapsed)))
	}
	if len(metrics) > 0 {
		b.WriteString(" " + m.theme.rowDim.Render(strings.Join(metrics, "  •  ")) + "\n\n")
	}

	// Generated command reference box.
	if m.pendingDumpCmd != "" {
		b.WriteString(m.theme.modalSection.Render("Command") + "\n")
		b.WriteString(m.theme.cmdBox.Width(innerW).Render(wrapText(m.pendingDumpCmd, innerW-4)) + "\n\n")
	}

	// Live log viewport (up to 8 lines).
	b.WriteString(m.theme.modalSection.Render("Live log") + "\n")
	const visibleLogs = 8
	start := m.dumpLogOffset
	if start < 0 {
		start = 0
	}
	if len(m.dumpLogs) == 0 {
		b.WriteString(m.theme.rowDim.Render("  (waiting for output...)") + "\n")
	} else {
		end := start + visibleLogs
		if end > len(m.dumpLogs) {
			end = len(m.dumpLogs)
		}
		for _, line := range m.dumpLogs[start:end] {
			b.WriteString("  " + m.theme.rowDim.Render(Truncate(line, innerW-2)) + "\n")
		}
	}

	// Completion or error banner.
	if m.dumpDone {
		b.WriteString("\n")
		if m.dumpErr != nil {
			b.WriteString(m.theme.bannerErr.Width(innerW).Render("Dump failed: "+m.dumpErr.Error()) + "\n")
		} else {
			outPath := m.dumpProg.OutputPath
			if outPath == "" {
				outPath = m.pendingOutputPath
			}
			finalSize := m.dumpProg.CompressedBytes
			if finalSize == 0 {
				finalSize = m.dumpProg.BytesWritten
			}
			if info, err := os.Stat(outPath); err == nil {
				finalSize = info.Size()
			}
			msg := fmt.Sprintf("Dump completed successfully!\nFile: %s (%s)", outPath, FormatBytes(finalSize))
			b.WriteString(m.theme.bannerOK.Width(innerW).Render(msg) + "\n")
		}
		b.WriteString("\n" + m.theme.shortcutKey.Render("<enter/esc/q>") + " " + m.theme.shortcutDesc.Render("return to browser"))
	} else {
		b.WriteString("\n" + m.theme.shortcutKey.Render("<esc/ctrl+c>") + " " + m.theme.shortcutDesc.Render("cancel dump") + "  " +
			m.theme.shortcutKey.Render("<↑/↓>") + " " + m.theme.shortcutDesc.Render("scroll log"))
	}

	box := m.theme.modalBox.Width(modalW).Render(b.String())
	return m.centerModal(box)
}

func (m Model) renderRestoreView() string {
	modalW := minInt(m.frameWidth()-6, 90)
	if modalW < 50 {
		modalW = 50
	}
	innerW := modalW - 6

	var b strings.Builder
	b.WriteString(m.theme.modalTitle.Render(fmt.Sprintf("Restore Dump ─ %s / %s", m.activeCtx.Name, m.activeDB)) + "\n\n")

	b.WriteString(m.theme.bannerWarn.Width(innerW).Render("Warning: restoring a dump can overwrite existing tables and data in "+m.activeDB+".") + "\n\n")

	// Path input.
	pathLabel := m.theme.rowDim.Render("Dump file path:")
	if m.restoreFocusField == 0 && !m.restoreRunning && !m.restoreDone {
		pathLabel = m.theme.paneTitleActive.Render("▸ Dump file path:")
	}
	b.WriteString(pathLabel + "\n")
	b.WriteString("  " + m.restorePathInput.View() + "\n\n")

	// Equivalent restore command preview.
	restoreOpts := m.currentRestoreOptions()
	cmdPreview := "(enter a dump file path)"
	if restoreOpts.FilePath != "" && m.engine != nil {
		if formatted, err := dump.FormatRestoreCommand(m.engine, restoreOpts); err == nil {
			cmdPreview = formatted
		} else {
			cmdPreview = err.Error()
		}
	}
	b.WriteString(m.theme.modalSection.Render("Equivalent restore command") + "\n")
	b.WriteString(m.theme.cmdBox.Width(innerW).Render(wrapText(cmdPreview, innerW-4)) + "\n\n")

	// Target database confirmation input.
	confirmLabel := m.theme.rowDim.Render(fmt.Sprintf("Type target database name (%s) to confirm:", m.activeDB))
	if m.restoreFocusField == 1 && !m.restoreRunning && !m.restoreDone {
		confirmLabel = m.theme.paneTitleActive.Render(fmt.Sprintf("▸ Type target database name (%s) to confirm:", m.activeDB))
	}
	b.WriteString(confirmLabel + "\n")
	b.WriteString("  " + m.restoreConfirmInput.View() + "\n")

	if len(m.restoreLogs) > 0 {
		b.WriteString("\n" + m.theme.modalSection.Render("Restore output") + "\n")
		start := len(m.restoreLogs) - 6
		if start < 0 {
			start = 0
		}
		for _, line := range m.restoreLogs[start:] {
			b.WriteString("  " + m.theme.rowDim.Render(Truncate(line, innerW-2)) + "\n")
		}
	}

	if m.restoreRunning {
		b.WriteString("\n" + m.spinner.View() + " " + m.theme.statusInfo.Render("Restoring...") + "  " +
			m.theme.shortcutKey.Render("<esc>") + " " + m.theme.shortcutDesc.Render("cancel"))
	} else if m.restoreDone {
		b.WriteString("\n")
		if m.restoreErr != nil {
			b.WriteString(m.theme.bannerErr.Width(innerW).Render("Restore failed: "+m.restoreErr.Error()) + "\n")
		} else {
			b.WriteString(m.theme.bannerOK.Width(innerW).Render("Restore completed into "+m.activeDB) + "\n")
		}
		b.WriteString("\n" + m.theme.shortcutKey.Render("<enter/esc/q>") + " " + m.theme.shortcutDesc.Render("return"))
	} else {
		if m.restoreErr != nil {
			b.WriteString("\n" + m.theme.statusErr.Render("✗ "+m.restoreErr.Error()) + "\n")
		}
		b.WriteString("\n" + m.theme.shortcutKey.Render("<tab>") + " " + m.theme.shortcutDesc.Render("next field") + "  " +
			m.theme.shortcutKey.Render("<enter>") + " " + m.theme.statusOK.Render("run restore") + "  " +
			m.theme.shortcutKey.Render("<esc>") + " " + m.theme.shortcutDesc.Render("cancel"))
	}

	box := m.theme.modalBox.Width(modalW).Render(b.String())
	return m.centerModal(box)
}

func (m Model) renderHelpView() string {
	modalW := minInt(m.frameWidth()-6, 72)
	if modalW < 42 {
		modalW = 42
	}

	type binding struct {
		key  string
		desc string
	}
	bindings := []binding{
		{"↑ ↓ / j k", "Move cursor up / down"},
		{"← → / h l / tab", "Switch between Databases and Tables panes"},
		{"enter", "Open database tables / toggle table selection"},
		{"space", "Mark / unmark current table"},
		{"a", "Mark / unmark all visible tables"},
		{"/", "Filter databases or tables (enter keeps, esc clears)"},
		{"o", "Open dump options (schema/data, gzip, engine flags)"},
		{"d", "Preview equivalent command & start dump"},
		{"r", "Restore a dump into the active database"},
		{":ctx", "Switch connection context (K9s command mode)"},
		{":options / :help / :q", "Run command via K9s command bar"},
		{"?", "Toggle this help screen"},
		{"q / esc / ctrl+c", "Back / cancel / quit"},
	}

	var b strings.Builder
	title := "dumpster ─ Keyboard Shortcuts"
	if m.opts.Version != "" {
		title += " (" + m.opts.Version + ")"
	}
	b.WriteString(m.theme.modalTitle.Render(title) + "\n\n")

	for _, item := range bindings {
		b.WriteString("  " + m.theme.shortcutKey.Render(padRight(item.key, 22)) + m.theme.rowText.Render(item.desc) + "\n")
	}

	b.WriteString("\n" + m.theme.shortcutKey.Render("<esc/q/?>") + " " + m.theme.shortcutDesc.Render("close help"))

	box := m.theme.modalBox.Width(modalW).Render(b.String())
	return m.centerModal(box)
}

func boolCheck(v bool) string {
	if v {
		return "✓"
	}
	return "✗"
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
