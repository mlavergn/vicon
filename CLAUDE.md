# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Layout

The active project is the **unified `vicon` CLI in `src/`** (`package main`,
`github.com/mlavergn/vicon`) — it provides saved-data access (devices, events,
clips) and live WebRTC recording, consolidating two upstream projects:

- `vico-cli/` — reference Cobra CLI for the Vicohome data API.
- `vicostream/` — reference WebRTC (pion/webrtc) streamer.

`vico-cli/` and `vicostream/` are kept only as **source material** and will be
removed once `src/` is fully validated; do new work in `src/`, not in them.
`PLAN.md` tracks the consolidation. `vico-cli/TESTING.md` is the model for the
root `TESTING.md` acceptance checklist (this project verifies via manual
acceptance tests against a live account, not just `go test`).

## Build / test / lint

Use the **top-level `Makefile`** (builds `src/`):

- `make build` → `go build -o vicon ./src`
- `make test` → `go test ./src/...`
- `make fmt` → `gofmt -w ./src`
- `make lint` → `gofmt -l ./src` + `golint -set_exit_status ./src/...` (install: `go install golang.org/x/lint/golint@latest`)

Pure Go — `CGO_ENABLED=0 go build ./src` must pass (no cgo/ffmpeg). The
`vico-cli/` and `vicostream/` subdirs have their own legacy Makefiles.

## Auth model

The unified app takes credentials as **`--email` / `--password` flags on every
command — no environment variables**. A successful login caches the JWT at
`~/.vicon/auth.json` (24h) and auto-refreshes on API error codes -1024..-1027.
The same token authenticates both hosts: the data API (`api-us.vicohome.io`,
`Authorization: <token>`) and the live API (`api-us.vicoo.tech`,
`Authorization: Bearer <token>`).

(The legacy subprojects still use env vars: `vico-cli` reads
`VICOHOME_EMAIL`/`VICOHOME_PASSWORD`; `vicostream` reads `VICO_TOKEN`/`VICO_SN`.)

## Go style (non-default — `gofmt` won't catch these)

`./GOSTYLE.md` is the authoritative guide (a local gitignored symlink, so it may
be absent for others). Key conventions Claude would otherwise get wrong:

- One primary struct per file; file name is the struct's role in `lower_snake_case` (`http_client.go` → `HTTPClient`).
- Behavior is namespaced on structs: no free-standing functions except `NewXxx` constructors.
- **Methods are `lowerCamelCase` (unexported)** — even the "public" API. Only `NewXxx` constructors are exported. In `package main` unexported identifiers are still reachable across files.
- **Constants are `PascalCase` or `ALL_CAPS`**, never `lowerCamelCase` (e.g. `LoginURL`, `H264ClockRate`, `ErrorTokenExpired`).
- Every method receiver is named `id`, uniformly.
- `NewXxx` returns the struct **by value** (small/stateless types); return `*T` only when the struct holds non-copyable state (mutex, channels, file/conn handles).
- Mutating methods use pointer receivers, read-only/dispatch methods use value receivers — keep a given type consistent.
- Fields are `lowerCamelCase` (unexported) — **except** JSON DTO structs, whose fields must be exported (PascalCase) with `json:` tags so `encoding/json` can marshal them.
- Import order: stdlib, blank line, third-party; underscore driver imports last.
