# zoes-device

Shows and drives iOS simulators and Android devices from a browser, and gives agents the same devices over MCP.

- **iOS simulators** through [idb_companion](https://github.com/facebook/idb) (gRPC): H.264 from VideoToolbox, HID touch, buttons and keys, accessibility tree.
- **Android** (emulators and USB devices) through the [scrcpy](https://github.com/Genymobile/scrcpy) server: H.264 from MediaCodec, touch, keys and text over scrcpy's control socket, `uiautomator` for the tree.
- **Adaptive stream:** the bitrate follows what the viewer's link delivers, and the picture shrinks with it so the frame rate stays at 60.
- **The page** decodes with WebCodecs, or with Media Source Extensions where WebCodecs is missing (plain http off
  loopback in Chromium). Add `?mse=1` to force the fallback.

## Needs

```sh
brew tap facebook/fb && brew install idb-companion   # iOS
brew install scrcpy                                  # Android (brings the server jar and adb)
```

## Use

```sh
go run ./cmd/zoes-device serve            # prints http://127.0.0.1:<port>/<token>/
go run ./cmd/zoes-device mcp              # MCP over stdio
go run ./cmd/zoes-device devices          # JSON list
```

Add `?device=<id>` to the page's address to open one device.

MCP tools: `device_list`, `device_screenshot`, `device_ui`, `device_tap`, `device_swipe`, `device_type`, `device_press`.

## Layout

| Package | Holds |
|---|---|
| `device` | The contract every backend meets: `Backend`, `Session`, `Stream`. |
| `ios`, `android` | The two backends. |
| `hub` | Shares one session per device between viewers and tools; closes it 30s after the last one leaves. |
| `live` | One viewer's stream: bitrate control, seamless switching, frame dropping. |
| `server` | The page and its HTTP and WebSocket API. Every address is relative, so it mounts under any prefix. |
| `tools`, `mcp` | Agent tools as plain data, and a stdio MCP server for them. |
| `internal/bench` | Headless viewer that measures fps, gaps and bitrate, optionally over a throttled link. |

How it plugs into Zoes: [docs/INTEGRATION.md](docs/INTEGRATION.md). Numbers: [docs/measurements.md](docs/measurements.md).

## Wire protocol

Server → page, binary: `[flags][seq u32 BE][AVCC access unit]`, flags bit 0 = key frame.
Server → page, text: `device` (info, screen), `config` (codec string, base64 avcC, bitrate, scale), `stats`, `error`.
Page → server, text: `ack {seq, backlog}` every 100ms, `touch {phase, x, y}` with x and y as 0–1 fractions, `press {button}`, `type {text}`, `key` (asks for a fresh key frame).

## Tests

```sh
go test ./...
ZOES_DEVICE_IOS=<udid> go test ./ios -run Simulator -v    # against a simulator
ZOES_DEVICE_ANDROID=1 go test ./android -v                # against adb's first device
```
