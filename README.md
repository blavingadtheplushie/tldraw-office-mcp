# tldraw-office-mcp

An [MCP](https://modelcontextprotocol.io) server for **self-hosted [tldraw office](https://office.tldraw.com)** — the team whiteboard with a file workspace.

It lets an AI agent (Claude, Blavingad, any MCP client) work on your office server directly:

- list / create / rename / delete boards
- **draw shapes live** on a board (text, notes, rectangles, arrows…) — changes appear in real time in every open browser
- read board snapshots
- manage **scriptables** (custom interactive shapes): list / read / write / delete script files

It is a headless Go reimplementation of what the tldraw office desktop app does: the same REST API, the same `tlsync` websocket protocol (v8), the same desktop PKCE auth — no Electron, no GUI, no browser.

## Why

The official agent path for tldraw office ("agent skills") requires the desktop app running on a machine, exposing a local API on `localhost:7236`. That doesn't work when your agent lives on a headless server. This project speaks to the office server directly, using the exact protocol the desktop app uses (reverse-engineered from the official server bundle and validated against real boards).

## Install

```bash
go build -o tldraw-office-mcp .
```

## Run

```bash
# stdio (classic MCP)
TLDRAW_URL=https://office.example.com \
TLDRAW_TOKEN=<desktop bearer token> \
./tldraw-office-mcp

# or streamable HTTP
./tldraw-office-mcp -url https://office.example.com -token … -http 127.0.0.1:7236
```

### Getting a token

If your server has sign-in disabled, any token works. If sign-in is enabled, you need a desktop token: the app does a PKCE handshake at `GET /auth/desktop?state=…&challenge=…` then `POST /auth/token`. The token is valid ~14 days and is accepted on all REST routes and on the websocket (`?token=`).

## Tools

| tool | what it does |
|---|---|
| `server_info` | server version, license state |
| `list_boards` | all boards: id, name, occupants, favorite |
| `create_board` | create a board |
| `rename_board` | rename a board |
| `delete_board` | delete a board |
| `get_snapshot` | full record dump of a board |
| `draw_shapes` | draw shapes live on a board (websocket push, waits for the server's `push_result` commit) |
| `script_list` | list a board's scriptable files |
| `script_read` | read a scriptable file |
| `script_write` | write a scriptable file (etag-aware: `*` to create, sha256 to replace) |
| `script_delete` | delete a scriptable file |

## Shape format (v8)

`draw_shapes` takes a JSON array of shape specs. Supported kinds: `text`, `note`, `geo` (rectangle, ellipse…), `arrow`, `frame`, `image`.

Notes on the current tldraw office record format:

- arrows: `start` / `end` / `bend` (not a `points` array), `arrowheadStart` / `arrowheadEnd`
- notes: fixed size, `align` (not `textAlign`), `fontSizeAdjustment` and `textLastEditedBy` are required
- text: `w` must be non-zero
- sort indices: radix keys, cannot end in `0`

## License

MIT. Not affiliated with tldraw — their server is a separate, licensed product.
