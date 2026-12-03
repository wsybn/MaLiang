# Testing

## Go backend

Run from `backend/` with Go 1.26 or later.

```sh
go build ./...
go vet ./...
go test ./...
go test -race ./...
go test -cover ./...
```

Use `go test -v ./internal/httpapi` for HTTP and WebSocket behavior. The Python migration fixtures in `testdata/parity/` contain synthetic inputs and reference outputs. Use isolated copies when checking persisted data.

## Browser and repository tests

Run `pnpm test` from the repository root for the regular suites. In `frontend/`, `pnpm run test:qa` exercises the existing UI fixtures. `pnpm run test:go-backend` builds the Go service, starts Vite and a local Responses API replay, uploads a screenshot and inspects the downloaded ZIP. The integration test needs Go on PATH, frontend dependencies, a Puppeteer-compatible browser and the `unzip` utility. Install the Puppeteer browser with `pnpm exec puppeteer browsers install chrome` when required. Only the external model response is simulated.
