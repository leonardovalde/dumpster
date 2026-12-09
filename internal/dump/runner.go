package dump

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/leonardovalde/dumpster/internal/engine"
)

const (
	maxScanLineLen    = 512
	emitInterval      = 50 * time.Millisecond
	maxStderrTail     = 10
	simChunksPerTable = 6
)

// Progress represents a live snapshot of a running or completed dump.
type Progress struct {
	CurrentTable     string
	CurrentTableRows int64
	CurrentTableDone int64
	BytesWritten     int64
	CompressedBytes  int64
	EstimatedBytes   int64
	Percent          float64 // 0.0 to 1.0
	CompletedTables  int
	TotalTables      int
	Elapsed          time.Duration
	LogLine          string
	Done             bool
	Err              error
	OutputPath       string
}

// OutputFilename builds a sanitized, timestamped filename for the given database and dump options.
func OutputFilename(db string, opts engine.DumpOptions, now time.Time) string {
	safeDB := sanitizeFilename(db)
	ts := now.Format("2006-01-02_1504")

	ext := ".sql"
	if strings.EqualFold(opts.Format, "custom") {
		ext = ".dump"
	} else if opts.Gzip {
		ext = ".sql.gz"
	}
	return fmt.Sprintf("%s_%s%s", safeDB, ts, ext)
}

// FormatEquivalentCommand returns a copy-pasteable shell command equivalent to what Run executes.
// It references the password environment variable and never emits a raw password.
func FormatEquivalentCommand(eng engine.Engine, opts engine.DumpOptions, outputPath string) (string, error) {
	if eng == nil {
		return "", errors.New("dump: engine is required")
	}

	cmd, err := eng.BuildDumpCommand(opts)
	if err != nil {
		return "", err
	}

	base := formatCmdWithEnv(eng, opts.Conn, cmd)
	if strings.TrimSpace(outputPath) == "" {
		return base, nil
	}

	quotedOut := engine.ShellQuote(outputPath)
	if opts.Gzip && !strings.EqualFold(opts.Format, "custom") {
		return fmt.Sprintf("%s | gzip > %s", base, quotedOut), nil
	}
	return fmt.Sprintf("%s > %s", base, quotedOut), nil
}

// FormatRestoreCommand returns a copy-pasteable shell command equivalent to Restore.
// It references the password environment variable and never emits a raw password.
func FormatRestoreCommand(eng engine.Engine, opts engine.RestoreOptions) (string, error) {
	if eng == nil {
		return "", errors.New("restore: engine is required")
	}

	cmd, err := eng.BuildRestoreCommand(opts)
	if err != nil {
		return "", err
	}

	base := formatCmdWithEnv(eng, opts.Conn, cmd)
	isCustom := strings.EqualFold(opts.Format, "custom") || strings.HasSuffix(strings.ToLower(opts.FilePath), ".dump")
	isGzip := opts.Gzip || strings.HasSuffix(strings.ToLower(opts.FilePath), ".gz")

	if !isCustom && strings.TrimSpace(opts.FilePath) != "" {
		quotedFile := engine.ShellQuote(opts.FilePath)
		if isGzip {
			return fmt.Sprintf("gunzip -c %s | %s", quotedFile, base), nil
		}
		return fmt.Sprintf("%s < %s", base, quotedFile), nil
	}
	return base, nil
}

// Run executes a database dump, streaming output to outputPath (with optional gzip compression)
// and invoking onProgress with live status updates.
func Run(
	ctx context.Context,
	eng engine.Engine,
	opts engine.DumpOptions,
	selectedTables []engine.Table,
	outputPath string,
	onProgress func(Progress),
) error {
	if eng == nil {
		return errors.New("dump: engine is required")
	}
	if strings.TrimSpace(outputPath) == "" {
		return errors.New("dump: output path is required")
	}

	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		err = fmt.Errorf("create output directory: %w", err)
		emitError(onProgress, outputPath, err)
		return err
	}

	file, err := os.Create(outputPath)
	if err != nil {
		err = fmt.Errorf("create output file: %w", err)
		emitError(onProgress, outputPath, err)
		return err
	}

	success := false
	fileClosed := false
	defer func() {
		if !fileClosed {
			_ = file.Close()
		}
		if !success {
			_ = os.Remove(outputPath)
		}
	}()

	compressedCounter := &countingWriter{w: file}
	useGzip := opts.Gzip && !strings.EqualFold(opts.Format, "custom")

	var dest io.Writer = compressedCounter
	var gz *gzip.Writer
	if useGzip {
		gz = gzip.NewWriter(compressedCounter)
		dest = gz
	}

	tablesForTracking := selectedTables
	if len(tablesForTracking) == 0 && len(opts.Tables) > 0 {
		tablesForTracking = opts.Tables
	}

	sim, isSim := eng.(engine.StreamSimulator)
	tracker := newProgressTracker(dest, compressedCounter, tablesForTracking, opts.Mode, outputPath, isSim, onProgress)

	var runErr error
	if isSim {
		runErr = sim.SimulateDump(ctx, opts, tablesForTracking, tracker, func(msg string) {
			tracker.emitLog(msg)
		})
	} else {
		runErr = runExternalDump(ctx, eng, opts, tracker)
	}

	if runErr != nil {
		if gz != nil {
			_ = gz.Close()
		}
		_ = file.Close()
		fileClosed = true
		tracker.emitFinal(runErr)
		return runErr
	}

	if gz != nil {
		if err := gz.Close(); err != nil {
			_ = file.Close()
			fileClosed = true
			err = fmt.Errorf("finalize gzip stream: %w", err)
			tracker.emitFinal(err)
			return err
		}
	}

	if err := file.Close(); err != nil {
		fileClosed = true
		err = fmt.Errorf("close output file: %w", err)
		tracker.emitFinal(err)
		return err
	}
	fileClosed = true
	success = true

	tracker.emitFinal(nil)
	return nil
}

// Restore restores a database from a plain SQL, gzipped SQL, or custom-format dump file.
func Restore(ctx context.Context, eng engine.Engine, opts engine.RestoreOptions, onLog func(string)) error {
	if eng == nil {
		return errors.New("restore: engine is required")
	}
	if strings.TrimSpace(opts.FilePath) == "" {
		return errors.New("restore: file path is required")
	}

	rawCmd, err := eng.BuildRestoreCommand(opts)
	if err != nil {
		return err
	}
	if len(rawCmd.Args) == 0 {
		return errors.New("restore: empty restore command")
	}

	binName := rawCmd.Args[0]
	binPath, err := exec.LookPath(binName)
	if err != nil {
		return fmt.Errorf("%s not found in PATH: install the %s client tools to restore backups", binName, eng.Name())
	}

	isCustom := strings.EqualFold(opts.Format, "custom") || strings.HasSuffix(strings.ToLower(opts.FilePath), ".dump")
	isGzip := opts.Gzip || strings.HasSuffix(strings.ToLower(opts.FilePath), ".gz")

	var inputFile *os.File
	var gzReader *gzip.Reader
	var stdinReader io.Reader

	if isCustom {
		if _, err := os.Stat(opts.FilePath); err != nil {
			return fmt.Errorf("open dump file %s: %w", opts.FilePath, err)
		}
	} else {
		f, err := os.Open(opts.FilePath)
		if err != nil {
			return fmt.Errorf("open dump file %s: %w", opts.FilePath, err)
		}
		inputFile = f
		defer inputFile.Close()

		if isGzip {
			gz, err := gzip.NewReader(f)
			if err != nil {
				return fmt.Errorf("open gzip stream %s: %w", opts.FilePath, err)
			}
			gzReader = gz
			defer gzReader.Close()
			stdinReader = gz
		} else {
			stdinReader = f
		}
	}

	cmd := exec.CommandContext(ctx, binPath, rawCmd.Args[1:]...)
	cmd.Env = rawCmd.Env
	cmd.Dir = rawCmd.Dir
	if stdinReader != nil {
		cmd.Stdin = stdinReader
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("create stdout pipe: %w", err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("create stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", binName, err)
	}

	var (
		logMu      sync.Mutex
		stderrTail []string
		wg         sync.WaitGroup
	)

	emit := func(line string, isStderr bool) {
		line = strings.TrimSpace(line)
		if line == "" {
			return
		}
		logMu.Lock()
		if isStderr {
			stderrTail = appendTail(stderrTail, line, maxStderrTail)
		}
		if onLog != nil {
			onLog(line)
		}
		logMu.Unlock()
	}

	wg.Add(2)
	go func() {
		defer wg.Done()
		scanLines(stdoutPipe, func(line string) { emit(line, false) })
	}()
	go func() {
		defer wg.Done()
		scanLines(stderrPipe, func(line string) { emit(line, true) })
	}()

	wg.Wait()
	waitErr := cmd.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}
	if waitErr != nil {
		if len(stderrTail) > 0 {
			return fmt.Errorf("%s failed: %w (%s)", binName, waitErr, strings.Join(stderrTail, "; "))
		}
		return fmt.Errorf("%s failed: %w", binName, waitErr)
	}
	return nil
}

func runExternalDump(ctx context.Context, eng engine.Engine, opts engine.DumpOptions, tracker *progressTracker) error {
	rawCmd, err := eng.BuildDumpCommand(opts)
	if err != nil {
		return err
	}
	if len(rawCmd.Args) == 0 {
		return errors.New("dump: empty dump command")
	}

	binName := rawCmd.Args[0]
	binPath, err := exec.LookPath(binName)
	if err != nil {
		return fmt.Errorf("%s not found in PATH: install the %s client tools to run dumps", binName, eng.Name())
	}

	cmd := exec.CommandContext(ctx, binPath, rawCmd.Args[1:]...)
	cmd.Env = rawCmd.Env
	cmd.Dir = rawCmd.Dir
	cmd.Stdout = tracker

	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("create stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", binName, err)
	}

	var (
		stderrMu   sync.Mutex
		stderrTail []string
		wg         sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		scanLines(stderrPipe, func(line string) {
			line = strings.TrimSpace(line)
			if line == "" {
				return
			}
			stderrMu.Lock()
			stderrTail = appendTail(stderrTail, line, maxStderrTail)
			stderrMu.Unlock()
			tracker.emitLog(line)
		})
	}()

	wg.Wait()
	waitErr := cmd.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}
	if waitErr != nil {
		stderrMu.Lock()
		tail := strings.Join(stderrTail, "; ")
		stderrMu.Unlock()
		if tail != "" {
			return fmt.Errorf("%s failed: %w (%s)", binName, waitErr, tail)
		}
		return fmt.Errorf("%s failed: %w", binName, waitErr)
	}
	return nil
}

type countingWriter struct {
	w     io.Writer
	count atomic.Int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.count.Add(int64(n))
	return n, err
}

func (c *countingWriter) Bytes() int64 {
	return c.count.Load()
}

type progressTracker struct {
	mu                     sync.Mutex
	dest                   io.Writer
	compressedCounter      *countingWriter
	startTime              time.Time
	mode                   engine.DumpMode
	outputPath             string
	isSimulator            bool
	onProgress             func(Progress)
	tableMap               map[string]engine.Table
	totalTables            int
	estimatedBytes         int64
	bytesWritten           int64
	currentTable           string
	currentTableKey        string
	currentTableRows       int64
	currentTableEstBytes   int64
	currentTableStartBytes int64
	currentTableSawData    bool
	currentTableDataWrites int
	seenTables             map[string]struct{}
	completedSet           map[string]struct{}
	lineBuf                []byte
	lastEmit               time.Time
}

func newProgressTracker(
	dest io.Writer,
	compressedCounter *countingWriter,
	selectedTables []engine.Table,
	mode engine.DumpMode,
	outputPath string,
	isSimulator bool,
	onProgress func(Progress),
) *progressTracker {
	tableMap := make(map[string]engine.Table, len(selectedTables)*3)
	var estBytes int64
	for _, t := range selectedTables {
		estBytes += t.SizeBytes
		addTableLookup(tableMap, t)
	}

	return &progressTracker{
		dest:              dest,
		compressedCounter: compressedCounter,
		startTime:         time.Now(),
		mode:              mode,
		outputPath:        outputPath,
		isSimulator:       isSimulator,
		onProgress:        onProgress,
		tableMap:          tableMap,
		totalTables:       len(selectedTables),
		estimatedBytes:    estBytes,
		seenTables:        make(map[string]struct{}),
		completedSet:      make(map[string]struct{}),
		lineBuf:           make([]byte, 0, maxScanLineLen),
	}
}

func addTableLookup(m map[string]engine.Table, t engine.Table) {
	keys := []string{
		strings.ToLower(t.DisplayName()),
		strings.ToLower(t.QualifiedName()),
		strings.ToLower(t.Name),
	}
	for _, k := range keys {
		if k != "" {
			if _, exists := m[k]; !exists {
				m[k] = t
			}
		}
	}
}

func (p *progressTracker) Write(data []byte) (int, error) {
	n, err := p.dest.Write(data)
	if n > 0 {
		p.mu.Lock()
		p.bytesWritten += int64(n)
		tableChanged := p.scanChunkLocked(data[:n])
		if p.currentTableSawData {
			p.currentTableDataWrites++
		}

		now := time.Now()
		shouldEmit := tableChanged || p.isSimulator || now.Sub(p.lastEmit) >= emitInterval
		var snap Progress
		if shouldEmit && p.onProgress != nil {
			p.lastEmit = now
			snap = p.snapshotLocked("", false, nil)
		}
		p.mu.Unlock()

		if shouldEmit && p.onProgress != nil {
			p.onProgress(snap)
		}
	}
	return n, err
}

func (p *progressTracker) emitLog(line string) {
	if p.onProgress == nil {
		return
	}
	p.mu.Lock()
	p.lastEmit = time.Now()
	snap := p.snapshotLocked(line, false, nil)
	p.mu.Unlock()
	p.onProgress(snap)
}

func (p *progressTracker) emitFinal(err error) {
	if p.onProgress == nil {
		return
	}
	p.mu.Lock()
	if err == nil && p.currentTableKey != "" {
		p.completedSet[p.currentTableKey] = struct{}{}
	}
	snap := p.snapshotLocked("", true, err)
	p.mu.Unlock()
	p.onProgress(snap)
}

func (p *progressTracker) scanChunkLocked(chunk []byte) bool {
	tableChanged := false
	rem := chunk
	for len(rem) > 0 {
		idx := bytes.IndexByte(rem, '\n')
		if idx == -1 {
			p.appendLinePrefixLocked(rem)
			break
		}
		p.appendLinePrefixLocked(rem[:idx])
		if len(p.lineBuf) > 0 {
			if name, isData, ok := detectTableMarker(string(p.lineBuf)); ok {
				if p.handleTableMarkerLocked(name, isData) {
					tableChanged = true
				}
			}
			p.lineBuf = p.lineBuf[:0]
		}
		rem = rem[idx+1:]
	}
	return tableChanged
}

func (p *progressTracker) appendLinePrefixLocked(b []byte) {
	space := maxScanLineLen - len(p.lineBuf)
	if space <= 0 {
		return
	}
	if len(b) > space {
		b = b[:space]
	}
	p.lineBuf = append(p.lineBuf, b...)
}

func (p *progressTracker) handleTableMarkerLocked(rawName string, isData bool) bool {
	displayName, key, tbl, known := p.resolveTableLocked(rawName)
	p.seenTables[key] = struct{}{}

	if key == p.currentTableKey {
		if isData && !p.currentTableSawData {
			p.currentTableSawData = true
			p.currentTableStartBytes = p.bytesWritten
			p.currentTableDataWrites = 0
		}
		return false
	}

	// Mark previous table completed if we're in schema-only mode or finished streaming its data.
	if p.currentTableKey != "" && (p.mode == engine.DumpModeSchemaOnly || p.currentTableSawData) {
		p.completedSet[p.currentTableKey] = struct{}{}
	}

	p.currentTable = displayName
	p.currentTableKey = key
	p.currentTableStartBytes = p.bytesWritten
	p.currentTableSawData = isData
	p.currentTableDataWrites = 0
	if known {
		p.currentTableRows = tbl.RowCount
		p.currentTableEstBytes = tbl.SizeBytes
	} else {
		p.currentTableRows = 0
		p.currentTableEstBytes = 0
	}
	return true
}

func (p *progressTracker) resolveTableLocked(rawName string) (displayName string, key string, tbl engine.Table, known bool) {
	cleaned := cleanSQLIdentifier(rawName)
	lower := strings.ToLower(cleaned)

	if t, ok := p.tableMap[lower]; ok {
		return t.DisplayName(), strings.ToLower(t.DisplayName()), t, true
	}
	if strings.HasPrefix(lower, "public.") {
		bare := strings.TrimPrefix(cleaned, "public.")
		if t, ok := p.tableMap[strings.ToLower(bare)]; ok {
			return t.DisplayName(), strings.ToLower(t.DisplayName()), t, true
		}
		cleaned = bare
		lower = strings.ToLower(cleaned)
	}
	if dot := strings.LastIndex(cleaned, "."); dot >= 0 && dot+1 < len(cleaned) {
		bare := strings.ToLower(cleaned[dot+1:])
		if t, ok := p.tableMap[bare]; ok {
			return t.DisplayName(), strings.ToLower(t.DisplayName()), t, true
		}
	}
	return cleaned, lower, engine.Table{}, false
}

func (p *progressTracker) snapshotLocked(logLine string, done bool, err error) Progress {
	totalTables := p.totalTables
	if totalTables == 0 && len(p.seenTables) > 0 {
		totalTables = len(p.seenTables)
	}

	completed := len(p.completedSet)
	if totalTables > 0 && completed > totalTables {
		completed = totalTables
	}

	var tableProgress float64
	if done && err == nil {
		tableProgress = 1.0
	} else if p.currentTable != "" {
		if p.isSimulator {
			if p.currentTableSawData {
				tableProgress = float64(p.currentTableDataWrites) / float64(simChunksPerTable+1)
			} else {
				tableProgress = 0.1
			}
		} else if p.currentTableEstBytes > 0 {
			delta := p.bytesWritten - p.currentTableStartBytes
			if delta > 0 {
				tableProgress = float64(delta) / float64(p.currentTableEstBytes)
			}
		}
		tableProgress = clampFloat(tableProgress, 0, 0.99)
	}

	var currentTableDone int64
	if p.currentTableRows > 0 {
		if done && err == nil {
			currentTableDone = p.currentTableRows
		} else {
			currentTableDone = int64(float64(p.currentTableRows) * tableProgress)
		}
	}

	var pct float64
	if done && err == nil {
		pct = 1.0
		if totalTables > 0 {
			completed = totalTables
		}
	} else if p.isSimulator && totalTables > 0 {
		pct = (float64(completed) + tableProgress) / float64(totalTables)
		pct = clampFloat(pct, 0, 0.99)
	} else {
		var bytePct float64
		if p.estimatedBytes > 0 {
			bytePct = float64(p.bytesWritten) / float64(p.estimatedBytes)
		}
		var tablePct float64
		if totalTables > 0 {
			tablePct = (float64(completed) + tableProgress) / float64(totalTables)
		}
		pct = bytePct
		if tablePct > pct {
			pct = tablePct
		}
		pct = clampFloat(pct, 0, 0.99)
	}

	return Progress{
		CurrentTable:     p.currentTable,
		CurrentTableRows: p.currentTableRows,
		CurrentTableDone: currentTableDone,
		BytesWritten:     p.bytesWritten,
		CompressedBytes:  p.compressedCounter.Bytes(),
		EstimatedBytes:   p.estimatedBytes,
		Percent:          pct,
		CompletedTables:  completed,
		TotalTables:      totalTables,
		Elapsed:          time.Since(p.startTime),
		LogLine:          logLine,
		Done:             done,
		Err:              err,
		OutputPath:       p.outputPath,
	}
}

// detectTableMarker inspects the beginning of a SQL dump line for MySQL or PostgreSQL table markers.
func detectTableMarker(line string) (tableName string, isData bool, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", false, false
	}

	// MySQL markers
	if rest, found := strings.CutPrefix(trimmed, "-- Table structure for table "); found {
		if name := extractFirstToken(rest); name != "" {
			return name, false, true
		}
	}
	if rest, found := strings.CutPrefix(trimmed, "-- Dumping data for table "); found {
		if name := extractFirstToken(rest); name != "" {
			return name, true, true
		}
	}

	// PostgreSQL comment markers
	// e.g. "-- Name: invoices; Type: TABLE; Schema: billing; Owner: -"
	if rest, found := strings.CutPrefix(trimmed, "-- Name: "); found {
		if strings.Contains(rest, "Type: TABLE;") {
			if name := parsePGCommentTable(rest); name != "" {
				return name, false, true
			}
		}
	}
	// e.g. "-- Data for Name: invoices; Type: TABLE DATA; Schema: billing; Owner: -"
	if rest, found := strings.CutPrefix(trimmed, "-- Data for Name: "); found {
		if name := parsePGCommentTable(rest); name != "" {
			return name, true, true
		}
	}

	// SQL DDL/DML markers (both MySQL and PostgreSQL)
	upper := strings.ToUpper(trimmed)
	if strings.HasPrefix(upper, "CREATE TABLE ") {
		rest := strings.TrimSpace(trimmed[len("CREATE TABLE "):])
		if strings.HasPrefix(strings.ToUpper(rest), "IF NOT EXISTS ") {
			rest = strings.TrimSpace(rest[len("IF NOT EXISTS "):])
		}
		if name := extractFirstToken(rest); name != "" {
			return name, false, true
		}
	}
	if strings.HasPrefix(upper, "INSERT INTO ") {
		rest := strings.TrimSpace(trimmed[len("INSERT INTO "):])
		if name := extractFirstToken(rest); name != "" {
			return name, true, true
		}
	}
	if strings.HasPrefix(upper, "COPY ") && strings.Contains(upper, " FROM STDIN") {
		rest := strings.TrimSpace(trimmed[len("COPY "):])
		if name := extractFirstToken(rest); name != "" {
			return name, true, true
		}
	}

	return "", false, false
}

func parsePGCommentTable(rest string) string {
	parts := strings.Split(rest, ";")
	if len(parts) == 0 {
		return ""
	}
	name := strings.TrimSpace(parts[0])
	if name == "" {
		return ""
	}
	schema := ""
	for _, part := range parts[1:] {
		p := strings.TrimSpace(part)
		if s, found := strings.CutPrefix(p, "Schema: "); found {
			schema = strings.TrimSpace(s)
			break
		}
	}
	if schema != "" && schema != "public" && schema != "-" {
		return schema + "." + name
	}
	return name
}

func extractFirstToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	end := len(s)
	for i, r := range s {
		if r == ' ' || r == '\t' || r == '(' || r == ';' || r == '\r' || r == '\n' {
			end = i
			break
		}
	}
	return cleanSQLIdentifier(s[:end])
}

func cleanSQLIdentifier(ident string) string {
	ident = strings.TrimSpace(ident)
	ident = strings.Trim(ident, ";")
	parts := strings.Split(ident, ".")
	for i, part := range parts {
		part = strings.TrimSpace(part)
		part = strings.Trim(part, "`\"")
		parts[i] = part
	}
	return strings.Join(parts, ".")
}

func formatCmdWithEnv(eng engine.Engine, conn engine.ConnConfig, cmd *exec.Cmd) string {
	quoted := make([]string, 0, len(cmd.Args))
	for _, arg := range cmd.Args {
		quoted = append(quoted, engine.ShellQuote(arg))
	}
	cmdStr := strings.Join(quoted, " ")

	if prefix := passwordEnvPrefix(eng, conn, cmd.Env); prefix != "" {
		return prefix + " " + cmdStr
	}
	return cmdStr
}

func passwordEnvPrefix(eng engine.Engine, conn engine.ConnConfig, cmdEnv []string) string {
	engineName := strings.ToLower(eng.Name())
	var key string
	switch {
	case strings.Contains(engineName, "mysql") || hasEnvKey(cmdEnv, "MYSQL_PWD"):
		key = "MYSQL_PWD"
	case strings.Contains(engineName, "postgres") || hasEnvKey(cmdEnv, "PGPASSWORD"):
		key = "PGPASSWORD"
	default:
		return ""
	}

	passEnv := strings.TrimSpace(conn.PasswordEnv)
	if passEnv != "" {
		return fmt.Sprintf("%s=$%s", key, passEnv)
	}
	if hasEnvKey(cmdEnv, key) {
		return fmt.Sprintf("%s=$%s", key, key)
	}
	return ""
}

func hasEnvKey(env []string, key string) bool {
	prefix := key + "="
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			return true
		}
	}
	return false
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "dump"
	}
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	clean := strings.Trim(b.String(), "._")
	if clean == "" {
		return "dump"
	}
	return clean
}

func scanLines(r io.Reader, fn func(string)) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 256*1024)
	for scanner.Scan() {
		fn(scanner.Text())
	}
}

func appendTail(tail []string, line string, max int) []string {
	tail = append(tail, line)
	if len(tail) > max {
		tail = tail[len(tail)-max:]
	}
	return tail
}

func clampFloat(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func emitError(onProgress func(Progress), outputPath string, err error) {
	if onProgress != nil {
		onProgress(Progress{
			Done:       true,
			Err:        err,
			OutputPath: outputPath,
		})
	}
}
