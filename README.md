## Artisan Runner (Go)

Native Windows desktop app to run Laravel `artisan` commands in specific folders and watch live output.

### Features
- Create **tasks**: name + Laravel folder (`workdir`) + artisan args (e.g. `queue:work --tries=3`)
- Start/stop tasks from the dashboard
- Watch live stdout/stderr in multiple output tabs

### Run
From repo root:

```bash
cd tools/artisan-runner
./run.sh
```

Build the binaries:

```powershell
cd tools/artisan-runner
.\build.ps1
```

Then run `dist/artisan-runner.exe`.

### Config
- `ARTISAN_RUNNER_DATA` (default `./data/tasks.json`)
- `PHP_BIN` (default `php`) — set to `php.exe` or an absolute path if needed
