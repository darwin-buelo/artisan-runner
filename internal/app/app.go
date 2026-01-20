package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Task struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Workdir string `json:"workdir"`
	Args    string `json:"args"` // artisan args string, e.g. "queue:work --once"
}

type RunStatus string

const (
	RunRunning   RunStatus = "running"
	RunExited    RunStatus = "exited"
	RunFailed    RunStatus = "failed"
	RunCancelled RunStatus = "cancelled"
)

type Run struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"taskId"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt,omitempty"`
	Status    RunStatus `json:"status"`
	ExitCode  int       `json:"exitCode,omitempty"`
	Error     string    `json:"error,omitempty"`
}

type Manager struct {
	mu sync.Mutex

	tasks map[string]Task
	runs  map[string]*runState
}

type runState struct {
	run Run

	ctx    context.Context
	cancel context.CancelFunc

	buf   *ringBuffer
	bcast *broadcaster
}

func NewManager() *Manager {
	return &Manager{
		tasks: map[string]Task{},
		runs:  map[string]*runState{},
	}
}

func (m *Manager) SetTasks(tasks []Task) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tasks = map[string]Task{}
	for _, t := range tasks {
		m.tasks[t.ID] = t
	}
}

func (m *Manager) Tasks() []Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Task, 0, len(m.tasks))
	for _, t := range m.tasks {
		out = append(out, t)
	}
	return out
}

func (m *Manager) AddTask(name, workdir, args string) (Task, error) {
	name = strings.TrimSpace(name)
	workdir = strings.TrimSpace(workdir)
	args = strings.TrimSpace(args)
	if name == "" {
		return Task{}, errors.New("name is required")
	}
	if workdir == "" {
		return Task{}, errors.New("workdir is required")
	}
	if args == "" {
		return Task{}, errors.New("artisan args are required")
	}

	abs, err := filepath.Abs(workdir)
	if err != nil {
		return Task{}, fmt.Errorf("invalid workdir: %w", err)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return Task{}, fmt.Errorf("workdir not found: %w", err)
	}
	if !st.IsDir() {
		return Task{}, errors.New("workdir must be a directory")
	}
	if _, err := os.Stat(filepath.Join(abs, "artisan")); err != nil {
		return Task{}, fmt.Errorf("no artisan file found in workdir: %w", err)
	}

	id := newID("task")
	t := Task{ID: id, Name: name, Workdir: abs, Args: args}

	m.mu.Lock()
	m.tasks[id] = t
	m.mu.Unlock()
	return t, nil
}

func (m *Manager) DeleteTask(taskID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tasks, taskID)
}
func (m *Manager) StartTask(taskID string) (Run, error) {
	m.mu.Lock()
	t, ok := m.tasks[taskID]
	if !ok {
		m.mu.Unlock()
		return Run{}, errors.New("task not found")
	}
	for _, rs := range m.runs {
		if rs.run.TaskID == taskID && rs.run.Status == RunRunning {
			m.mu.Unlock()
			return Run{}, errors.New("task already running")
		}
	}

	runID := newID("run")
	ctx, cancel := context.WithCancel(context.Background())
	rs := &runState{
		run: Run{ID: runID, TaskID: taskID, StartedAt: time.Now(), Status: RunRunning},
		ctx: ctx, cancel: cancel,
		buf:   newRingBuffer(4000),
		bcast: newBroadcaster(),
	}
	m.runs[runID] = rs
	m.mu.Unlock()

	go m.execRun(rs, t)
	return rs.run, nil
}

func (m *Manager) StopTask(taskID string) error {
	m.mu.Lock()
	var rs *runState
	for _, r := range m.runs {
		if r.run.TaskID == taskID && r.run.Status == RunRunning {
			rs = r
			break
		}
	}
	m.mu.Unlock()
	if rs == nil {
		return errors.New("no running task")
	}
	rs.cancel()
	return nil
}

func (m *Manager) StopRun(runID string) error {
	m.mu.Lock()
	rs, ok := m.runs[runID]
	m.mu.Unlock()
	if !ok {
		return errors.New("run not found")
	}
	if rs.run.Status != RunRunning {
		return errors.New("run is not running")
	}
	rs.cancel()
	return nil
}

func (m *Manager) Run(runID string) (Run, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rs, ok := m.runs[runID]
	if !ok {
		return Run{}, false
	}
	return rs.run, true
}

func (m *Manager) Runs() []Run {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Run, 0, len(m.runs))
	for _, rs := range m.runs {
		out = append(out, rs.run)
	}
	return out
}

func (m *Manager) Subscribe(runID string) (backlog []string, ch <-chan string, cancel func(), ok bool) {
	m.mu.Lock()
	rs, ok := m.runs[runID]
	m.mu.Unlock()
	if !ok {
		return nil, nil, nil, false
	}
	backlog = rs.buf.Snapshot()
	c, unsub := rs.bcast.Subscribe()
	return backlog, c, unsub, true
}

func (m *Manager) execRun(rs *runState, t Task) {
	phpBin := strings.TrimSpace(os.Getenv("PHP_BIN"))
	if phpBin == "" {
		phpBin = "php"
	}

	args := splitArgs(t.Args)
	cmd := exec.CommandContext(rs.ctx, phpBin, append([]string{"artisan"}, args...)...)
	cmd.Dir = t.Workdir
	cmd.Env = append(os.Environ(), "APP_RUNNING_IN=artisan-runner")
	configureCmdForOS(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.finishRun(rs, RunFailed, 1, err)
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.finishRun(rs, RunFailed, 1, err)
		return
	}

	m.writeLine(rs, fmt.Sprintf("[runner] starting: %s artisan %s\n", phpBin, t.Args))
	if err := cmd.Start(); err != nil {
		m.finishRun(rs, RunFailed, 1, err)
		return
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		pumpTo(rs, stdout)
	}()
	go func() {
		defer wg.Done()
		pumpTo(rs, stderr)
	}()

	err = cmd.Wait()
	wg.Wait()

	if rs.ctx.Err() != nil {
		m.finishRun(rs, RunCancelled, exitCode(err), context.Canceled)
		return
	}
	if err != nil {
		m.finishRun(rs, RunFailed, exitCode(err), err)
		return
	}
	m.finishRun(rs, RunExited, 0, nil)
}

func (m *Manager) finishRun(rs *runState, status RunStatus, code int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rs.run.Status != RunRunning {
		return
	}
	rs.run.Status = status
	rs.run.EndedAt = time.Now()
	rs.run.ExitCode = code
	if err != nil && !errors.Is(err, context.Canceled) {
		rs.run.Error = err.Error()
	}
	m.writeLine(rs, fmt.Sprintf("\n[runner] finished: status=%s exit=%d\n", status, code))
	rs.bcast.Close()
}

func (m *Manager) writeLine(rs *runState, s string) {
	s = sanitizeOutput(s)
	rs.buf.Append(s)
	rs.bcast.Broadcast(s)
}

func pumpTo(rs *runState, r io.Reader) {
	// Stream bytes so output appears even if the process doesn't flush newline-terminated lines.
	// (bufio.Scanner waits for '\n', which makes terminal output appear “missing”.)
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			s := sanitizeOutput(string(buf[:n]))
			if s != "" {
				rs.buf.Append(s)
				rs.bcast.Broadcast(s)
			}
		}
		if err != nil {
			return
		}
	}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ee.ProcessState != nil {
			return ee.ProcessState.ExitCode()
		}
	}
	return 1
}
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := byte(0)
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if esc {
			cur.WriteByte(c)
			esc = false
			continue
		}
		if c == '\\' {
			esc = true
			continue
		}
		if inQuote != 0 {
			if c == inQuote {
				inQuote = 0
				continue
			}
			cur.WriteByte(c)
			continue
		}
		if c == '\'' || c == '"' {
			inQuote = c
			continue
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(b))
}

type broadcaster struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
	open bool
}

func newBroadcaster() *broadcaster {
	return &broadcaster{subs: map[chan string]struct{}{}, open: true}
}

func (b *broadcaster) Subscribe() (<-chan string, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ch := make(chan string, 200)
	if !b.open {
		close(ch)
		return ch, func() {}
	}
	b.subs[ch] = struct{}{}
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			// Only close if we still own it.
			if _, ok := b.subs[ch]; ok {
				delete(b.subs, ch)
				close(ch)
			}
		})
	}
}

func (b *broadcaster) Broadcast(msg string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.open {
		return
	}
	for ch := range b.subs {
		select {
		case ch <- msg:
		default:
		}
	}
}

func (b *broadcaster) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.open {
		return
	}
	b.open = false
	for ch := range b.subs {
		close(ch)
		delete(b.subs, ch)
	}
}

type ringBuffer struct {
	mu   sync.Mutex
	data []string
	max  int
}

func newRingBuffer(max int) *ringBuffer {
	return &ringBuffer{max: max}
}

func (r *ringBuffer) Append(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.data = append(r.data, s)
	if len(r.data) > r.max {
		r.data = r.data[len(r.data)-r.max:]
	}
}

func (r *ringBuffer) Snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.data))
	copy(out, r.data)
	return out
}
