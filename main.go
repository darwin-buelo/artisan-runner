package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"lumaprints/shipnitro/tools/artisan-runner/internal/app"
	"lumaprints/shipnitro/tools/artisan-runner/internal/store"
	"lumaprints/shipnitro/tools/artisan-runner/internal/ui"
)

func main() {
	var (
		data = flag.String("data", env("ARTISAN_RUNNER_DATA", defaultDataPath()), "data file")
	)
	flag.Parse()

	mgr := app.NewManager()
	st := store.New(*data)
	if tasks, err := st.Load(); err == nil {
		mgr.SetTasks(tasks)
	}

	if err := ui.Run(mgr, st); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func defaultDataPath() string {
	// Put the data file in the user config directory so the compiled binary is standalone
	// (no dependency on the current working directory).
	//
	// Windows: %AppData%\\artisan-runner\\tasks.json
	// macOS:   ~/Library/Application Support/artisan-runner/tasks.json
	// Linux:   ~/.config/artisan-runner/tasks.json
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		// fallback to a relative path
		return filepath.FromSlash("./data/tasks.json")
	}
	return filepath.Join(dir, "artisan-runner", "tasks.json")
}
