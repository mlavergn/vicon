# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Layout

The whole app is the **unified `vicon` CLI in `src/`** (`package main`,
`github.com/mlavergn/vicon`): saved-data access (devices, events, clips) and live
WebRTC recording. It was consolidated from two upstream projects —
[vico-cli](https://github.com/dydx/vico-cli) (data API) and
[vicostream](https://github.com/bbielsa/vicostream) (WebRTC) — which have since
been removed; all work happens in `src/`.

`TESTING.md` is the acceptance checklist: this project verifies via manual
acceptance tests against a live account, not just `go test`.

## Build / test / lint

Use the **top-level `Makefile`** (builds `src/`):

- `make build` → `go build -o vicon ./src`
- `make test` → `go test ./src/...`
- `make fmt` → `gofmt -w ./src`
- `make lint` → `gofmt -l ./src` + `golint -set_exit_status ./src/...` (install: `go install golang.org/x/lint/golint@latest`)

Pure Go — `CGO_ENABLED=0 go build ./src` must pass (no cgo/ffmpeg). `make build`
injects the version from the `VERSION` file via ldflags (`main.version`).

## Auth model

The unified app takes credentials as **`--email` / `--password` flags on every
command — no environment variables**. A successful login caches the JWT at
`~/.vicon/auth.json` (24h). The same token authenticates both hosts: the data API
(`api-us.vicohome.io`, `Authorization: <token>`) and the live API
(`api-us.vicoo.tech`, `Authorization: Bearer <token>`).

Both halves recover from the auth-refresh result codes -1024..-1027
(`ACCOUNT_GET_KICKED` / token missing|invalid|expired — e.g. a cached token that
was kicked offline by a newer session), but via two paths: the data API retries
transparently inside `AuthClient.execute`, while the live ticket fetch has no
built-in retry, so `TicketClient.fetchTicket` surfaces a `TicketAuthError` that
`CLI.stream` catches to `forceLogin` and retry the fetch once.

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
