# API Switch

A neutral Windows desktop tool built with **Go + Wails v2 + React + TypeScript** for safely configuring and switching custom AI API endpoints across **Codex**, **Claude Code**, and **DeepSeek Harness (DSH)**.

## Highlights

- **Strict neutrality**: No built-in third-party presets, affiliate links, or hardcoded providers. Every endpoint, credential, and model ID is user-supplied or discovered from the endpoint you configure.
- **Scoped configuration ownership**: Updates only connection fields (Base URL, credential/env reference, protocol/auth mode, model selection) while preserving existing MCP servers, plugins, permissions, hooks, profiles, and TOML/YAML comments.
- **Format-preserving writers**:
  - **Codex (`config.toml`)**: Span-based in-place TOML patcher validated with `go-toml/v2`.
  - **DSH (`config.yaml` / `models.yaml`)**: `yaml.Node` tree merger with collision-safe credential env naming and local schema validation.
  - **Claude Code (`settings.json`)**: Key-preserving `json.RawMessage` merger with duplicate-key checks and distinct `ANTHROPIC_AUTH_TOKEN` / `ANTHROPIC_API_KEY` handling.
- **Windows safety primitives**: Atomic same-volume writes (`MoveFileExW` + `FlushFileBuffers`), user-only DACL permissions, cross-process named mutex locking (`CreateMutexW`), Windows DPAPI secret storage (`CryptProtectData`), transactional WAL (`tx.json`), timestamped backups, and startup crash recovery.
- **Two workflows**: A guided **Simple Mode** (4-step setup wizard + interactive spotlight onboarding) and a **Full Mode** (provider library, client matrix, redacted diff preview, backup restore, and 4-layer endpoint diagnostics).

## Requirements

- Windows 11 x64 (uses built-in WebView2 Runtime)
- Go 1.27.3 (matching `go.mod`)
- Node.js `^20.19.0 || >=22.12.0` & npm (matching `frontend/package-lock.json`)
- [Wails v2 CLI](https://wails.io/) (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`)

## Security & Credential Storage Scope

- **Stored profile secrets (`profiles.json`)**: API keys saved inside API Switch's own profile store are encrypted with Windows DPAPI (`CryptProtectData`, scoped to the current Windows user).
- **Target client configs & backups**: Writing to Codex, Claude Code, or DSH places credentials into each target client's native configuration format (`config.toml`, `settings.json`, or DSH `.credentials.yaml`). Pre-write `.orig` backups retain the original target file contents so rollback is lossless; backup directories and files are restricted with current-user Windows DACLs. Configure backup retention via Settings (`BackupKeep`) and delete old backup directories manually when decommissioning credentials.
- **DSH schema validation trust boundary**: Live DSH schema verification only looks under standard `%LOCALAPPDATA%\Programs\DeepSeek Harness`, `%ProgramFiles%\DeepSeek Harness`, or an explicitly configured directory (`DSH_INSTALL_DIR` / Settings) that passes symlink and Electron `resources/app*` layout checks. Only point this setting to a trusted DeepSeek Harness installation.

## Build & Test

```powershell
# Frontend typecheck & build
cd frontend
npm ci --no-audit --no-fund
npm run typecheck
npm run build
cd ..

# Backend vet & unit tests (DSH live schema integration tests skip automatically if DSH is not installed)
go vet ./...
go test -count=1 ./...

# Optional: run full live DSH schema integration tests against a local DSH installation
$env:DSH_INSTALL_DIR = "C:\Path\To\DeepSeek Harness"
go test -count=1 ./...

# Build single Windows executable
wails build -clean
```

Static neutrality & secret-hygiene gate:

```powershell
node scripts/check_neutrality.mjs
```

## License & Third-Party Notices

Released under the [MIT License](LICENSE). Third-party dependency licenses and icon notes are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
