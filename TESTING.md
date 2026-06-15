# Testing

Acceptance checklist for the unified `vicon` CLI, in the style of
`vico-cli/TESTING.md`. Each case is marked:

- `[PASS]` — verified locally (no account needed) or covered by `go test`.
- `[TODO]` — requires a live Vicohome account / camera to verify; commands and
  expected behavior are specified, run them against your account to confirm.

Build first: `make build` (produces `./vicon`).

## Unit tests `[PASS]`

```bash
go test ./src/...
# ok  github.com/mlavergn/vicon/src
```

Covers: token cache round-trip/expiry, login-response parsing, auth-error
classification, device/event map decoding, event search matching, time-range
parsing, clip-URL extension, and the fragmented-MP4 muxer (synthetic H.264 →
parse the `.mp4` back to one H.264 track with SPS/PPS round-trip; `--raw`
Annex-B framing; keyframe-wait; overwrite refusal).

## CLI structure

### Credentials required on every command `[PASS]`

```bash
➜ ./vicon login
Error: --email and --password are required        # exit 1
➜ ./vicon devices list
Error: --email and --password are required        # exit 1
```

### `./vicon --help` lists the command tree `[PASS]`

```bash
➜ ./vicon --help
Available Commands:
  completion  Generate the autocompletion script for the specified shell
  devices     List and inspect cameras on the account
  events      List, search, and download library events
  help        Help about any command
  login       Verify credentials and cache an auth token
  stream      Record a live camera stream to disk (stop with Ctrl-C)
```

### `./vicon events search` requires field/value `[PASS]`

```bash
➜ ./vicon events search --email E --password P
Error: --field and --value are required           # exit 1
```

## Login

### `./vicon login` caches a token `[TODO]`

```bash
➜ ./vicon login --email E --password P
Login successful; token cached at ~/.vicon/auth.json
# Verify: ls -l ~/.vicon/auth.json  (mode 0600)
```

## Devices

### `./vicon devices list` `[TODO]`

```bash
➜ ./vicon devices list --email E --password P
Serial Number                        Model                Name                 Network         IP              Battery
----------------------------------------------------------------------------------------------------------------
<serial>                             <model>              <name>               <network>       <ip>            100%
```

### `./vicon devices list --format json` `[TODO]`
### `./vicon devices get <serial>` (and `--format json`) `[TODO]`

## Events

### `./vicon events list` (default last 24h) `[TODO]`

```bash
➜ ./vicon events list --email E --password P
Trace ID                             Timestamp            Device Name               Bird Name                 Bird Latin
--------------------------------------------------------------------------------------------------
<traceId>                            2025-05-17 18:11:24  <device>                  <bird>                    <latin>
```

### `./vicon events list --start <> --end <>` (and `--format json`) `[TODO]`
### `./vicon events get <traceId>` (and `--format json`) `[TODO]`
### `./vicon events search --field birdName --value robin` `[TODO]`

Fields: `serialNumber` (exact), `deviceName`/`birdName` (substring).

### `./vicon events download <traceId>` `[TODO / KNOWN LIMITATION]`

The event `videoUrl` is an HLS playlist (`.m3u8`), so this currently saves the
playlist, not a flat video. The command prints a hint when the output is HLS.
To get a single file today: `ffmpeg -i "<videoUrl>" -c copy clip.mp4`.

```bash
➜ ./vicon events download <traceId> --email E --password P
Downloaded <traceId>.m3u8
Note: this is an HLS playlist, not a standalone video. See README "Known limitations".
```

## Live streaming

### `./vicon stream <serial>` → fragmented MP4 `[PASS]`

Verified live against a real camera: full handshake (AUTH → JOIN_LIVE → camera
wake → offer/answer → ICE connected → DataChannel `startLive` → H264 + PCMU
tracks), recorded until the camera dropped (`PEER_OUT`), file finalized cleanly.

```bash
➜ ./vicon stream <serial> --email E --password P
# ...signaling logs on stderr...
Saved <serial>-<unixtime>.mp4
```

Structural validation of a real capture (640x360 H264, 6 GOPs, 171 frames,
~11.8s, ~14.5 fps): the gated `TestVerifyCapture` parses the init segment and
all fragments via mediacommon. Run it with an **absolute** path (`go test` uses
the package dir as cwd):

```bash
VICON_MP4="$(pwd)/<serial>-<unixtime>.mp4" go test ./src/ -run TestVerifyCapture -v
# track: H264 640x360 timescale=90000 ... fragments=6 samples=171 keyframes=6 duration=11.77s
```

Playback (needs a decoder vicon doesn't bundle): VLC, or `ffplay <file>` after
`brew install ffmpeg`.

### `./vicon stream <serial> --raw` → Annex-B H.264 `[TODO]`

```bash
➜ ./vicon stream <serial> --email E --password P --raw
^C
Saved <serial>-<unixtime>.h264
ffplay -f h264 <serial>-<unixtime>.h264
```

### Stop conditions `[TODO]`

- `Ctrl-C` (SIGINT) finalizes the file and exits.
- Camera drop (`PEER_OUT`) finalizes the file and exits.
- `--output FILE` writes to a chosen path; refuses to overwrite without `--force`.
