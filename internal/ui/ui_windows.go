//go:build windows
// +build windows

package ui

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"lumaprints/shipnitro/tools/artisan-runner/internal/app"
	"lumaprints/shipnitro/tools/artisan-runner/internal/store"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

type taskRow struct {
	ID      string
	Name    string
	Workdir string
	Args    string
	Status  string
	RunID   string
}

type taskTableModel struct {
	walk.TableModelBase
	walk.SorterBase

	mu   sync.Mutex
	rows []taskRow
}

func (m *taskTableModel) RowCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rows)
}

func (m *taskTableModel) Value(row, col int) any {
	m.mu.Lock()
	defer m.mu.Unlock()
	if row < 0 || row >= len(m.rows) {
		return ""
	}
	r := m.rows[row]
	switch col {
	case 0:
		return r.Name
	case 1:
		return r.Workdir
	case 2:
		return r.Args
	case 3:
		return r.Status
	default:
		return ""
	}
}

func (m *taskTableModel) Sort(col int, order walk.SortOrder) error {
	m.SorterBase.Sort(col, order)
	return nil
}

func (m *taskTableModel) SetRows(rows []taskRow) (changed bool) {
	m.mu.Lock()
	// Avoid resetting the table (which causes selection/focus churn) if nothing changed.
	same := len(m.rows) == len(rows)
	if same {
		for i := range rows {
			if m.rows[i] != rows[i] {
				same = false
				break
			}
		}
	}
	if same {
		m.mu.Unlock()
		return false
	}
	m.rows = rows
	m.mu.Unlock()
	m.PublishRowsReset()
	return true
}

func (m *taskTableModel) RowAt(idx int) (taskRow, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if idx < 0 || idx >= len(m.rows) {
		return taskRow{}, false
	}
	return m.rows[idx], true
}

type runTab struct {
	taskID string
	runID  string

	cancel func()
	done   chan struct{}

	out  *walk.TextEdit
	page *walk.TabPage

	runLbl   *walk.TextLabel
	stopBtn  *walk.PushButton
	closeBtn *walk.PushButton
}

// Run launches the native Windows UI and blocks until the window closes.
func Run(mgr *app.Manager, st *store.Store) error {
	// Walk initializes a subset of common controls, but on some Windows setups the tooltip
	// class can fail unless ICC_WIN95_CLASSES is explicitly included.
	// Without this, Walk can crash very early with: "TTM_ADDTOOL failed".
	var initCtrls win.INITCOMMONCONTROLSEX
	initCtrls.DwSize = uint32(unsafe.Sizeof(initCtrls))
	initCtrls.DwICC = win.ICC_WIN95_CLASSES | win.ICC_LINK_CLASS | win.ICC_LISTVIEW_CLASSES | win.ICC_PROGRESS_CLASS | win.ICC_TAB_CLASSES | win.ICC_TREEVIEW_CLASSES
	win.InitCommonControlsEx(&initCtrls)

	var (
		mw          *walk.MainWindow
		table       *walk.TableView
		tabs        *walk.TabWidget
		filterEdit  *walk.LineEdit
		nameEdit    *walk.LineEdit
		workdirEdit *walk.LineEdit
		argsEdit    *walk.LineEdit
		feedback    *walk.TextLabel
		statusLeft  *walk.StatusBarItem
		statusRight *walk.StatusBarItem
		mainSplit   *walk.Splitter
		leftSplit   *walk.Splitter
	)

	var (
		browseBtn        *walk.PushButton
		addBtn           *walk.PushButton
		startBtn         *walk.PushButton
		startSelectedBtn *walk.PushButton
		stopBtn          *walk.PushButton
		delBtn           *walk.PushButton
	)

	model := &taskTableModel{}
	openTabs := map[string]*runTab{} // taskID -> tab

	monoFont, _ := walk.NewFont("Consolas", 9, 0)
	baseFont := Font{Family: "Segoe UI", PointSize: 10}
	termBG, _ := walk.NewSolidColorBrush(walk.RGB(0, 0, 0))

	updateSelectionUI := func() {
		if table == nil {
			return
		}

		selected := table.SelectedIndexes()
		hasAny := len(selected) > 0 || table.CurrentIndex() >= 0

		if startBtn != nil {
			startBtn.SetEnabled(hasAny)
		}
		if stopBtn != nil {
			stopBtn.SetEnabled(hasAny)
		}
		if delBtn != nil {
			delBtn.SetEnabled(hasAny)
		}
		if startSelectedBtn != nil {
			startSelectedBtn.SetEnabled(len(selected) > 1)
		}

		if statusRight != nil {
			switch {
			case len(selected) > 1:
				statusRight.SetText(fmt.Sprintf("Selected: %d tasks", len(selected)))
			case table.CurrentIndex() >= 0:
				if r, ok := model.RowAt(table.CurrentIndex()); ok {
					statusRight.SetText("Selected: " + r.ID)
				} else {
					statusRight.SetText("Ready")
				}
			default:
				statusRight.SetText("Ready")
			}
		}
	}

	refreshTasks := func() {
		if table == nil {
			return
		}

		// Preserve selection by task IDs across refreshes.
		selectedIDs := map[string]struct{}{}
		for _, idx := range table.SelectedIndexes() {
			if r, ok := model.RowAt(idx); ok {
				selectedIDs[r.ID] = struct{}{}
			}
		}
		// Fallback to current row if nothing is selected.
		if len(selectedIDs) == 0 {
			if idx := table.CurrentIndex(); idx >= 0 {
				if r, ok := model.RowAt(idx); ok {
					selectedIDs[r.ID] = struct{}{}
				}
			}
		}

		tasks := mgr.Tasks()
		runs := mgr.Runs()
		filter := ""
		if filterEdit != nil {
			filter = strings.ToLower(strings.TrimSpace(filterEdit.Text()))
		}

		runningByTask := map[string]app.Run{}
		runningCount := 0
		for _, r := range runs {
			if r.Status != app.RunRunning {
				continue
			}
			runningCount++
			ex, ok := runningByTask[r.TaskID]
			if !ok || r.StartedAt.After(ex.StartedAt) {
				runningByTask[r.TaskID] = r
			}
		}

		rows := make([]taskRow, 0, len(tasks))
		for _, t := range tasks {
			status := "idle"
			runID := ""
			if r, ok := runningByTask[t.ID]; ok {
				status = "running"
				runID = r.ID
			}
			rows = append(rows, taskRow{
				ID:      t.ID,
				Name:    t.Name,
				Workdir: t.Workdir,
				Args:    t.Args,
				Status:  status,
				RunID:   runID,
			})
		}

		// Stable ordering: Go maps are randomized, so we sort to avoid the list “jumping”.
		sort.Slice(rows, func(i, j int) bool {
			// Running tasks first.
			if rows[i].Status != rows[j].Status {
				return rows[i].Status == "running"
			}
			ni := strings.ToLower(rows[i].Name)
			nj := strings.ToLower(rows[j].Name)
			if ni != nj {
				return ni < nj
			}
			return rows[i].ID < rows[j].ID
		})

		// Apply filter (name/workdir/args).
		if filter != "" {
			filtered := rows[:0]
			for _, r := range rows {
				hay := strings.ToLower(r.Name + " " + r.Workdir + " " + r.Args)
				if strings.Contains(hay, filter) {
					filtered = append(filtered, r)
				}
			}
			rows = filtered
		}

		changed := model.SetRows(rows)

		// Only restore selection when the model actually changed; otherwise we can
		// disrupt in-progress multi-selection gestures (it looks like it “deselects”).
		if changed && len(selectedIDs) > 0 {
			var idxs []int
			for i, r := range rows {
				if _, ok := selectedIDs[r.ID]; ok {
					idxs = append(idxs, i)
				}
			}
			if len(idxs) > 0 {
				_ = table.SetSelectedIndexes(idxs)
				// Don't force CurrentIndex here; it can clear multi-selection in some cases.
			}
		}

		if statusLeft != nil {
			statusLeft.SetText(fmt.Sprintf("Tasks: %d   Running: %d", len(tasks), runningCount))
		}
		updateSelectionUI()
	}

	openOrAttachRunTab := func(task app.Task, run app.Run) {
		rt, exists := openTabs[task.ID]

		normalizeForTextEdit := func(s string) string {
			// Windows EDIT controls expect CRLF for new lines.
			// Our backend sanitization strips '\r', so we convert '\n' -> "\r\n" for display.
			return strings.ReplaceAll(s, "\n", "\r\n")
		}

		isPinnedToBottom := func(out *walk.TextEdit) bool {
			// Check scrollbar position; if we're at the bottom, keep auto-following output.
			// If the user scrolls up, we stop auto-scrolling until they scroll back down.
			var si win.SCROLLINFO
			si.CbSize = uint32(unsafe.Sizeof(si))
			si.FMask = win.SIF_ALL
			if ok := win.GetScrollInfo(out.Handle(), win.SB_VERT, &si); !ok {
				// If we can't query, default to auto-following.
				return true
			}
			// Consider "pinned" if current position + page size is within 1 line of max.
			return int(si.NPos)+int(si.NPage) >= int(si.NMax)-1
		}

		appendText := func(out *walk.TextEdit, s string) {
			// Keep it simple; for large output we could cap length.
			shouldFollow := isPinnedToBottom(out)
			out.AppendText(normalizeForTextEdit(s))
			if shouldFollow {
				l := out.TextLength()
				out.SetTextSelection(l, l)
				out.ScrollToCaret()
			}
		}

		startStreaming := func(rt *runTab, run app.Run) {
			// Stop any previous stream.
			if rt.done != nil {
				select {
				case <-rt.done:
				default:
					close(rt.done)
				}
			}
			if rt.cancel != nil {
				rt.cancel()
			}

			backlog, ch, cancel, ok := mgr.Subscribe(run.ID)
			if !ok {
				return
			}

			rt.runID = run.ID
			rt.cancel = cancel
			rt.done = make(chan struct{})

			if rt.runLbl != nil {
				rt.runLbl.SetText(fmt.Sprintf("Run: %s", run.ID))
			}

			// Show a visual separator if this tab is being reused.
			appendText(rt.out, fmt.Sprintf("\n[runner] attached: run=%s\n", run.ID))

			if len(backlog) > 0 {
				appendText(rt.out, strings.Join(backlog, ""))
			}

			go func() {
				// Batch output updates to avoid flooding the UI thread (can freeze the app).
				var pending strings.Builder
				flush := func() {
					if pending.Len() == 0 {
						return
					}
					s := pending.String()
					pending.Reset()
					mw.Synchronize(func() {
						// If the tab was closed/disposed, don't touch the control.
						if rt.out == nil || rt.out.Handle() == 0 {
							return
						}
						appendText(rt.out, s)
					})
				}

				t := time.NewTicker(60 * time.Millisecond)
				defer t.Stop()

				for {
					select {
					case <-rt.done:
						return
					case <-t.C:
						flush()
					case msg, ok := <-ch:
						if !ok {
							flush()
							mw.Synchronize(func() {
								refreshTasks()
							})
							return
						}
						pending.WriteString(msg)
						// If output is very chatty, flush sooner to keep memory bounded.
						if pending.Len() > 128*1024 {
							flush()
						}
					}
				}
			}()
		}

		// Create the tab if it doesn't exist, otherwise reuse it.
		if !exists {
			page, err := walk.NewTabPage()
			if err != nil {
				return
			}
			page.SetTitle(task.Name)

			// IMPORTANT: The TabPage needs a layout, otherwise children won't be sized and
			// the tab will appear “empty”.
			vl := walk.NewVBoxLayout()
			// Add padding so the tab is more readable (terminal output isn't flush to edges).
			vl.SetMargins(walk.Margins{HNear: 12, VNear: 10, HFar: 12, VFar: 10})
			vl.SetSpacing(8)
			page.SetLayout(vl)

			header, err := walk.NewComposite(page)
			if err != nil {
				return
			}
			hl := walk.NewHBoxLayout()
			hl.SetMargins(walk.Margins{HNear: 0, VNear: 0, HFar: 0, VFar: 0})
			hl.SetSpacing(8)
			header.SetLayout(hl)

			runLbl, _ := walk.NewTextLabel(header)
			runLbl.SetText(fmt.Sprintf("Run: %s", run.ID))
			_, _ = walk.NewHSpacer(header)

			stopBtn, _ := walk.NewPushButton(header)
			stopBtn.SetText("Stop")
			closeBtn, _ := walk.NewPushButton(header)
			closeBtn.SetText("Close")

			out, err := walk.NewTextEditWithStyle(page, win.WS_VSCROLL|win.ES_AUTOVSCROLL)
			if err != nil {
				return
			}
			_ = out.SetReadOnly(true)
			if monoFont != nil {
				out.SetFont(monoFont)
			}
			out.SetTextColor(walk.RGB(220, 220, 220))
			if termBG != nil {
				out.SetBackground(termBG)
			}
			_ = vl.SetStretchFactor(out, 1)

			tabs.Pages().Add(page)
			tabs.SetCurrentIndex(tabs.Pages().Len() - 1)

			rt = &runTab{
				taskID:   task.ID,
				runID:    run.ID,
				out:      out,
				page:     page,
				runLbl:   runLbl,
				stopBtn:  stopBtn,
				closeBtn: closeBtn,
			}
			openTabs[task.ID] = rt

			// Attach handlers once; they use rt.runID (which we update on restart).
			stopBtn.Clicked().Attach(func() {
				_ = mgr.StopRun(rt.runID)
			})

			closeBtn.Clicked().Attach(func() {
				defer func() {
					// Never let a UI action crash the whole app.
					if r := recover(); r != nil {
						_ = walk.MsgBox(mw, "Close tab", fmt.Sprintf("Failed to close tab: %v", r), walk.MsgBoxIconWarning)
					}
				}()
				_ = mgr.StopRun(rt.runID)
				if rt.done != nil {
					select {
					case <-rt.done:
					default:
						close(rt.done)
					}
				}
				if rt.cancel != nil {
					rt.cancel()
				}
				delete(openTabs, task.ID)
				_ = tabs.Pages().Remove(page)
				refreshTasks()
			})
		}

		// Always (re)attach the tab to the latest run.
		startStreaming(rt, run)
	}

	onBrowse := func() {
		dlg := new(walk.FileDialog)
		dlg.Title = "Select Laravel folder (workdir)"
		dlg.FilePath = workdirEdit.Text()
		if ok, err := dlg.ShowBrowseFolder(mw); err == nil && ok {
			workdirEdit.SetText(dlg.FilePath)
		}
	}

	onAddTask := func() {
		t, err := mgr.AddTask(nameEdit.Text(), workdirEdit.Text(), argsEdit.Text())
		if err != nil {
			if feedback != nil {
				feedback.SetText(err.Error())
			} else {
				_ = walk.MsgBox(mw, "Add task", err.Error(), walk.MsgBoxIconWarning)
			}
			return
		}
		_ = st.Save(mgr.Tasks())
		nameEdit.SetText("")
		// keep workdir for convenience
		argsEdit.SetText("")
		refreshTasks()
		if feedback != nil {
			feedback.SetText(fmt.Sprintf("Created task: %s", t.Name))
		}
	}

	onDeleteTask := func() {
		idx := table.CurrentIndex()
		r, ok := model.RowAt(idx)
		if !ok {
			return
		}
		if walk.DlgCmdYes != walk.MsgBox(mw, "Delete task", fmt.Sprintf("Delete task \"%s\"?", r.Name), walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) {
			return
		}
		mgr.DeleteTask(r.ID)
		_ = st.Save(mgr.Tasks())
		refreshTasks()
	}

	onStart := func() {
		idx := table.CurrentIndex()
		r, ok := model.RowAt(idx)
		if !ok {
			return
		}
		run, err := mgr.StartTask(r.ID)
		if err != nil {
			_ = walk.MsgBox(mw, "Start task", err.Error(), walk.MsgBoxIconWarning)
			return
		}
		// Need the full task struct (including abs workdir) to show details.
		var task app.Task
		for _, t := range mgr.Tasks() {
			if t.ID == r.ID {
				task = t
				break
			}
		}
		refreshTasks()
		openOrAttachRunTab(task, run)
	}

	onStartSelected := func() {
		indexes := table.SelectedIndexes()
		if len(indexes) == 0 {
			if idx := table.CurrentIndex(); idx >= 0 {
				indexes = []int{idx}
			}
		}
		if len(indexes) == 0 {
			return
		}

		taskByID := map[string]app.Task{}
		for _, t := range mgr.Tasks() {
			taskByID[t.ID] = t
		}

		started := 0
		for _, idx := range indexes {
			r, ok := model.RowAt(idx)
			if !ok {
				continue
			}
			run, err := mgr.StartTask(r.ID)
			if err != nil {
				// Skip already-running tasks quietly.
				if strings.Contains(strings.ToLower(err.Error()), "already running") {
					continue
				}
				if feedback != nil {
					feedback.SetText(err.Error())
				} else {
					_ = walk.MsgBox(mw, "Start task", err.Error(), walk.MsgBoxIconWarning)
				}
				continue
			}
			started++
			if t, ok := taskByID[r.ID]; ok {
				openOrAttachRunTab(t, run)
			}
		}

		if started > 0 && feedback != nil {
			feedback.SetText(fmt.Sprintf("Started %d task(s)", started))
		}
		refreshTasks()
	}

	onStop := func() {
		idx := table.CurrentIndex()
		r, ok := model.RowAt(idx)
		if !ok {
			return
		}
		// Stop running task if any.
		if err := mgr.StopTask(r.ID); err != nil {
			_ = walk.MsgBox(mw, "Stop task", err.Error(), walk.MsgBoxIconWarning)
			return
		}
		refreshTasks()
	}

	err := (MainWindow{
		AssignTo: &mw,
		Title:    "Artisan Runner",
		MinSize:  Size{Width: 1100, Height: 720},
		Font:     baseFont,
		Layout:   VBox{Margins: Margins{Left: 12, Top: 12, Right: 12, Bottom: 12}, Spacing: 10},
		StatusBarItems: []StatusBarItem{
			{AssignTo: &statusLeft, Text: "Tasks: 0   Running: 0", Width: 260},
			{AssignTo: &statusRight, Text: "Ready", Width: 420},
		},
		Children: []Widget{
			TextLabel{Text: "Artisan Runner", Font: Font{PointSize: 11, Bold: true}},
			HSplitter{
				AssignTo:    &mainSplit,
				HandleWidth: 6,
				Children: []Widget{
					VSplitter{
						AssignTo:      &leftSplit,
						HandleWidth:   6,
						MinSize:       Size{Width: 460},
						StretchFactor: 1, // left panel ~25% of width
						Children: []Widget{
							GroupBox{
								Title:         "New task",
								StretchFactor: 1, // ~25% of height
								Layout:        Grid{Columns: 2, Spacing: 8},
								Children: []Widget{
									TextLabel{Text: "Name"},
									LineEdit{AssignTo: &nameEdit, CueBanner: "e.g. queue worker"},

									TextLabel{Text: "Laravel folder"},
									Composite{
										Layout: HBox{MarginsZero: true, Spacing: 8},
										Children: []Widget{
											LineEdit{AssignTo: &workdirEdit, Text: `C:\`, CueBanner: `C:\path\to\laravel`},
											PushButton{AssignTo: &browseBtn, Text: "Browse..."},
										},
									},

									TextLabel{Text: "Artisan args"},
									LineEdit{AssignTo: &argsEdit, CueBanner: "queue:work --tries=3"},

									VSpacer{},
									Composite{
										Layout: HBox{MarginsZero: true, Spacing: 8},
										Children: []Widget{
											TextLabel{AssignTo: &feedback, Text: "", TextColor: walk.RGB(160, 60, 60)},
											HSpacer{},
											PushButton{AssignTo: &addBtn, Text: "Add"},
										},
									},
								},
							},
							GroupBox{
								Title:         "Tasks",
								StretchFactor: 3, // ~75% of height
								Layout:        VBox{Margins: Margins{Left: 10, Top: 10, Right: 10, Bottom: 10}, Spacing: 8},
								Children: []Widget{
									LineEdit{
										AssignTo:  &filterEdit,
										CueBanner: "Search tasks… (name, folder, args)",
										OnTextChanged: func() {
											refreshTasks()
										},
									},
									TableView{
										AssignTo:       &table,
										Model:          model,
										MultiSelection: true,
										Columns: []TableViewColumn{
											{Title: "Name", Width: 140},
											{Title: "Status", Width: 70},
											{Title: "Workdir", Width: 220},
											{Title: "Args", Width: 240},
										},
										OnCurrentIndexChanged: func() {
											updateSelectionUI()
										},
										OnSelectedIndexesChanged: func() {
											updateSelectionUI()
										},
										OnItemActivated: func() { onStart() },
										StyleCell: func(style *walk.CellStyle) {
											// Subtle zebra rows.
											if style.Row()%2 == 0 {
												style.BackgroundColor = walk.RGB(248, 248, 248)
											}

											// Running rows get a soft green tint.
											if r, ok := model.RowAt(style.Row()); ok && r.Status == "running" {
												style.BackgroundColor = walk.RGB(236, 248, 239)
											}

											// Status column (1): green for running.
											if style.Col() == 1 {
												if r, ok := model.RowAt(style.Row()); ok && r.Status == "running" {
													style.TextColor = walk.RGB(0, 120, 60)
												}
											}
										},
									},
									Composite{
										Layout: HBox{MarginsZero: true, Spacing: 8},
										Children: []Widget{
											PushButton{AssignTo: &startBtn, Text: "Start", Enabled: false},
											PushButton{AssignTo: &startSelectedBtn, Text: "Start Selected", Enabled: false},
											PushButton{AssignTo: &stopBtn, Text: "Stop", Enabled: false},
											HSpacer{},
											PushButton{AssignTo: &delBtn, Text: "Delete", Enabled: false},
										},
									},
									TextLabel{Text: "Tip: double-click a task to Start and open an output tab."},
								},
							},
						},
					},
					GroupBox{
						Title:         "Output",
						StretchFactor: 3, // output ~75% of width
						Layout:        VBox{Margins: Margins{Left: 10, Top: 10, Right: 10, Bottom: 10}, Spacing: 8},
						Children: []Widget{
							TabWidget{AssignTo: &tabs},
							TextLabel{Text: "Each run opens a tab. Output auto-scrolls."},
						},
					},
				},
			},
		},
	}).Create()
	if err != nil {
		return err
	}

	// Set window/taskbar icon from embedded resources.
	//
	// Note: `rsrc` does not let us choose the icon resource id/name, and different setups
	// may expose different ids. So we try a few common ids/names.
	{
		var icon *walk.Icon
		for _, id := range []int{7, 1, 101} {
			if ic, err := walk.NewIconFromResourceId(id); err == nil {
				icon = ic
				break
			}
		}
		if icon == nil {
			for _, name := range []string{"MAINICON", "APPICON"} {
				if ic, err := walk.NewIconFromResource(name); err == nil {
					icon = ic
					break
				}
			}
		}
		if icon != nil {
			_ = mw.SetIcon(icon)
		}
	}

	// Wire events
	browseBtn.Clicked().Attach(onBrowse)
	addBtn.Clicked().Attach(onAddTask)
	startBtn.Clicked().Attach(onStart)
	startSelectedBtn.Clicked().Attach(onStartSelected)
	stopBtn.Clicked().Attach(onStop)
	delBtn.Clicked().Attach(onDeleteTask)

	// Refresh periodically to update status even if a run finishes without a tab open.
	refreshTasks()
	go func() {
		t := time.NewTicker(800 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			// Avoid spamming updates if window already closed.
			if mw == nil {
				return
			}
			mw.Synchronize(func() { refreshTasks() })
		}
	}()

	// Prevent accidental multiline inputs
	nameEdit.TextChanged().Attach(func() { nameEdit.SetText(strings.ReplaceAll(nameEdit.Text(), "\r", "")) })

	mw.Run()
	for _, rt := range openTabs {
		rt.cancel()
	}
	return nil
}
