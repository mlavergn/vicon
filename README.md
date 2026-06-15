# Vicon

Vicon is a Go CLI that provides unified access to Vico Smart Camera streams —
both **saved** library events (devices, events, recorded clips) and **live**
WebRTC video recorded to disk.

A single email/password login yields one JWT that powers both the data API
(`vicohome.io`) and the live-streaming API (`vicoo.tech`).

This project builds on two upstream projects that did most of the hard work:

- vico-cli: https://github.com/dydx/vico-cli
- vicostream: https://github.com/bbielsa/vicostream

## Build

```bash
make build        # -> ./vicon  (go build -o vicon ./src)
make test         # unit tests
make fmt          # gofmt -w ./src
make lint         # gofmt -l + golint
```

Requires Go 1.23.6+. Pure Go, no cgo (`CGO_ENABLED=0` builds cleanly).

## Authentication

Credentials are passed as flags on **every** command (no environment variables):

```bash
--email <you@example.com> --password <secret>
```

A successful login caches the token at `~/.vicon/auth.json` (24h), so subsequent
commands reuse it without a re-login network call; the flags are still required
so the token can be refreshed non-interactively — both when the cache expires and
when the server rejects a still-cached token (e.g. it was kicked offline by a
newer session, including `stream`'s live ticket request, which re-logs in and
retries once).

```bash
./vicon login --email you@example.com --password secret
```

> Note: passing a password as a flag exposes it to shell history and `ps`. Treat
> the account as you would any CLI-credentialed service.

## Saved access

```bash
# Devices
./vicon devices list                       --email E --password P [--format table|json]
./vicon devices get <serial>               --email E --password P [--format table|json]

# Events (default window: last 24h; times: "2006-01-02 15:04:05" or RFC3339)
./vicon events list                        --email E --password P [--start S] [--end T] [--format ...]
./vicon events get <traceId>               --email E --password P [--format ...]
./vicon events search --field F --value V  --email E --password P [--start S] [--end T] [--format ...]

# Download a recorded clip (HLS .m3u8 is remuxed to a single .mp4)
./vicon events download <traceId>          --email E --password P [--output FILE] [--force]
```

`search` fields: `serialNumber` (exact, case-insensitive), `deviceName` and
`birdName` (substring, case-insensitive).

## Live streaming

Records a live camera stream to disk, stopping on `Ctrl-C`, when the camera drops
the connection, or if the peer connection fails.

Battery cameras sleep and are woken on demand, so the first attempt can fail to
connect (no media → `stream` reports "nothing saved" and writes no file). Just
retry — the second attempt usually connects since the camera is already awake.

```bash
# Default: fragmented MP4
./vicon stream <serial> --email E --password P [--output FILE]
#   -> <serial>-<unixtime>.mp4

# Raw Annex-B H.264 (smallest path; play with ffplay -f h264)
./vicon stream <serial> --email E --password P --raw [--output FILE]
#   -> <serial>-<unixtime>.h264
ffplay -f h264 <serial>-<unixtime>.h264
```

The MP4 is muxed in pure Go (no ffmpeg/cgo) as a **fragmented** MP4. It plays in
VLC, ffplay/ffmpeg, and modern browsers. The camera's PCMU audio is captured too
and recorded as an LPCM audio track (`--raw` is video-only H.264). Existing
output files are not overwritten unless `--force` is given.

`stream` requests the camera's high-resolution main channel by default
(`--size high --resolution 2304x1296`). The camera's auto-bitrate may still
downgrade it (e.g. to the 640x360 sub channel) based on bandwidth. Dial it down
explicitly if desired:

```bash
./vicon stream <serial> --email E --password P --size low --resolution 640x360
```

## Saved clip downloads (HLS)

An event's `videoUrl` is an HLS playlist (`.m3u8`) referencing MPEG-TS segments.
`events download` fetches the playlist and segments, then **remuxes them into a
single `.mp4`** (H.264 video + AAC audio) in pure Go — no ffmpeg. Output defaults
to `<traceId>.mp4`.

## Known limitations

- **Live `stream`** (H.264 video + LPCM audio) is verified end-to-end against a
  real camera. The HLS download remux is unit-tested with synthetic MPEG-TS; a
  real-account run is still useful to confirm A/V sync on actual clips.

## Layout

The application lives entirely in `src/` (one struct per file, per `GOSTYLE.md`).
It was consolidated from the two upstream projects linked above, which have since
been removed.
