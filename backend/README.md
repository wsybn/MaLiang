# Self-hosted Go backend

Use Go 1.26 or later. Run commands from the `backend/` directory. Process environment variables take precedence over the nearest `.env`.

```sh
go mod download
go run ./cmd/dev --port 7001
```

The development launcher reloads on source changes. Pass `--max-port-attempts 20` to try subsequent ports when the first is occupied. Build the standalone service with `go build -o server ./cmd/server`; it accepts the same host and port flags. Install Chrome or Chromium for desktop and mobile screenshot previews. HEIF decoding uses `heif-dec` or `heif-convert`.

## Data

| Setting | Purpose |
|---|---|
| `SCREENSHOT_TO_CODE_DATA_DIR` | Design systems, default `~/.screenshot-to-code` |
| `LOCAL_ASSET_DIR`, `LOCAL_ASSET_BASE_URL` | Saved image directory and public base address |
| `LOGS_PATH`, `PROMPT_REPORTS_ENABLED` | Run index, snapshots and prompt reports under `run_logs` |
| `SNAPSHOT_TRUSTED_IMAGE_ORIGINS` | Additional private image origins for run snapshots, e.g. `https://images.internal:8443,https://media.internal` |
| `EVALS_DIR` | Inputs, sets and new results, default `./evals_data` |
| `EVALS_EXTRA_RESULTS_DIRS` | Additional read-only historical result directories; separate paths with a colon on macOS/Linux or a semicolon on Windows |

Existing SQLite and JSON data can use the same directories as before. For Docker, mount the required data directories and set their container paths. Grant the backend container user (UID 10001) write access to mutable data.

See [Evaluation](../Evaluation.md) for the three command-line tools and [Testing](../TESTING.md) for regression checks.
