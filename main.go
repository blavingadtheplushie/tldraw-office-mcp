// main.go — MCP server exposing tldraw office tools over stdio.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	base := flag.String("url", os.Getenv("TLDRAW_URL"), "tldraw office server base URL")
	token := flag.String("token", os.Getenv("TLDRAW_TOKEN"), "desktop bearer token")
	httpAddr := flag.String("http", os.Getenv("TLDRAW_MCP_HTTP"), "serve MCP over streamable HTTP on this address (empty = stdio)")
	flag.Parse()

	if *base == "" || *token == "" {
		fmt.Fprintln(os.Stderr, "usage: tldraw-office-mcp -url https://… -token … (or TLDRAW_URL / TLDRAW_TOKEN)")
		os.Exit(1)
	}

	client := NewClient(*base, *token)

	server := mcp.NewServer(&mcp.Implementation{Name: "tldraw-office", Version: "1.0.0"}, &mcp.ServerOptions{
		Instructions: "Tools for a self-hosted tldraw office server: list/create/rename/delete boards, draw shapes live (tlsync websocket), read snapshots.",
	})

	// ---- list_boards ----
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_boards",
		Description: "List all boards on the tldraw office server (id, name, occupants, favorite).",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[struct{}]) (*mcp.CallToolResultFor[any], error) {
		boards, err := client.ListBoards(ctx)
		if err != nil {
			return nil, err
		}
		var b strings.Builder
		for _, bd := range boards {
			fmt.Fprintf(&b, "%s  %q  occupants:%d favorite:%v\n", bd.BoardID, bd.Name, bd.Occupants, bd.Favorite)
		}
		return textResult(b.String()), nil
	})

	// ---- create_board ----
	mcp.AddTool(server, &mcp.Tool{
		Name:        "create_board",
		Description: "Create a new empty board. Returns its boardId.",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[CreateBoardArgs]) (*mcp.CallToolResultFor[any], error) {
		res, err := client.CreateBoard(ctx, req.Arguments.Name)
		if err != nil {
			return nil, err
		}
		return textResult(fmt.Sprintf("created %s (%s)", res.BoardID, res.Name)), nil
	})

	// ---- rename_board ----
	mcp.AddTool(server, &mcp.Tool{
		Name:        "rename_board",
		Description: "Rename a board.",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[RenameBoardArgs]) (*mcp.CallToolResultFor[any], error) {
		if err := client.RenameBoard(ctx, req.Arguments.BoardID, req.Arguments.Name); err != nil {
			return nil, err
		}
		return textResult("renamed"), nil
	})

	// ---- delete_board ----
	mcp.AddTool(server, &mcp.Tool{
		Name:        "delete_board",
		Description: "Delete a board (irreversible).",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[BoardIDArgs]) (*mcp.CallToolResultFor[any], error) {
		if err := client.DeleteBoard(ctx, req.Arguments.BoardID); err != nil {
			return nil, err
		}
		return textResult("deleted"), nil
	})

	// ---- get_snapshot ----
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_snapshot",
		Description: "Get a board's full state: schema + all records (shapes, pages, …).",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[BoardIDArgs]) (*mcp.CallToolResultFor[any], error) {
		snap, err := client.Snapshot(ctx, req.Arguments.BoardID)
		if err != nil {
			return nil, err
		}
		data, _ := json.MarshalIndent(snap, "", "  ")
		return textResult(string(data)), nil
	})

	// ---- draw_shapes ----
	mcp.AddTool(server, &mcp.Tool{
		Name:        "draw_shapes",
		Description: "Draw shapes live on a board over the tlsync websocket: rectangles/ellipses (geo), text, notes, arrows. Shapes appear immediately in open browsers. Each shape: kind (geo|text|note|arrow), x, y, w, h, geo (rectangle|ellipse|triangle|diamond|…), color, fill, text (\\n = new paragraph), points (arrow only: [[x,y],…]).",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[DrawArgs]) (*mcp.CallToolResultFor[any], error) {
		return drawShapes(ctx, client, req.Arguments)
	})

	// ---- server_info ----
	mcp.AddTool(server, &mcp.Tool{
		Name:        "server_info",
		Description: "Server info: name, origin, sign-in mode, license state.",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[struct{}]) (*mcp.CallToolResultFor[any], error) {
		info, err := client.Info(ctx)
		if err != nil {
			return nil, err
		}
		var b strings.Builder
		fmt.Fprintf(&b, "name=%q origin=%q signIn=%v", info.Name, info.Origin, info.SignIn)
		if info.License != nil {
			fmt.Fprintf(&b, " license=%s readOnly=%v endsAt=%s", info.License.State, info.License.ReadOnly, info.License.EndsAt)
		}
		return textResult(b.String()), nil
	})

	// ---- script tools ----
	mcp.AddTool(server, &mcp.Tool{
		Name:        "script_list",
		Description: "List the files of a board's script (scriptables: server-side JS defining custom interactive shapes).",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[BoardIDArgs]) (*mcp.CallToolResultFor[any], error) {
		files, err := client.ScriptList(ctx, req.Arguments.BoardID)
		if err != nil {
			return nil, err
		}
		var b strings.Builder
		if len(files) == 0 {
			b.WriteString("no script files (empty script)")
		}
		for _, f := range files {
			fmt.Fprintf(&b, "%s  %d bytes  sha256=%s\n", f.Path, f.Size, f.Sha)
		}
		return textResult(b.String()), nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "script_read",
		Description: "Read one script file of a board's script (e.g. schema.js).",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[ScriptPathArgs]) (*mcp.CallToolResultFor[any], error) {
		content, _, err := client.ScriptRead(ctx, req.Arguments.BoardID, req.Arguments.Path)
		if err != nil {
			return nil, err
		}
		return textResult(content), nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "script_write",
		Description: "Write (create or replace) one script file of a board's script. The FIRST file of an empty script must be main.js (entry point). Content is JavaScript (ESM) run in the board's sandbox: it can define custom interactive shapes. etag: omit (or \"*\") to create a new file; pass the file's current sha256 (from script_list) to replace it.",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[ScriptWriteArgs]) (*mcp.CallToolResultFor[any], error) {
		etag := req.Arguments.Etag
		if etag == "" {
			etag = "*"
		}
		if err := client.ScriptWrite(ctx, req.Arguments.BoardID, req.Arguments.Path, req.Arguments.Content, etag); err != nil {
			return nil, err
		}
		return textResult("written " + req.Arguments.Path), nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "script_delete",
		Description: "Delete one script file of a board's script. etag: the sha256 from script_list (required by the server's If-Match precondition).",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[ScriptDeleteArgs]) (*mcp.CallToolResultFor[any], error) {
		if err := client.ScriptDelete(ctx, req.Arguments.BoardID, req.Arguments.Path, req.Arguments.Etag); err != nil {
			return nil, err
		}
		return textResult("deleted " + req.Arguments.Path), nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "remove_shapes",
		Description: "Remove shapes from a board by id (e.g. shape:581a3ba798293471d3b9, from draw_shapes or get_snapshot).",
	}, func(ctx context.Context, ss *mcp.ServerSession, req *mcp.CallToolParamsFor[RemoveShapesArgs]) (*mcp.CallToolResultFor[any], error) {
		sess, err := Connect(ctx, client.Base, req.Arguments.BoardID, client.Token)
		if err != nil {
			return nil, err
		}
		defer sess.Close()
		res, err := sess.Push(ctx, Diff{Deletes: req.Arguments.ShapeIDs})
		if err != nil {
			return nil, err
		}
		return textResult(fmt.Sprintf("removed %d shapes (%s)", len(req.Arguments.ShapeIDs), res.Action)), nil
	})

	// run over stdio, or streamable HTTP if -http given
	if *httpAddr != "" {
		handler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server { return server }, nil)
		fmt.Fprintln(os.Stderr, "tldraw-office-mcp listening on", *httpAddr)
		if err := http.ListenAndServe(*httpAddr, handler); err != nil {
			fmt.Fprintln(os.Stderr, "http:", err)
			os.Exit(1)
		}
		return
	}
	if err := server.Run(context.Background(), mcp.NewStdioTransport()); err != nil {
		fmt.Fprintln(os.Stderr, "server:", err)
		os.Exit(1)
	}
}

func textResult(s string) *mcp.CallToolResultFor[any] {
	return &mcp.CallToolResultFor[any]{
		Content: []mcp.Content{&mcp.TextContent{Text: s}},
	}
}

type CreateBoardArgs struct {
	Name string `json:"name" jsonschema:"Board name"`
}

type ScriptPathArgs struct {
	BoardID string `json:"board_id" jsonschema:"Board id (from list_boards)"`
	Path    string `json:"path" jsonschema:"Script file path, e.g. schema.js"`
}

type ScriptDeleteArgs struct {
	BoardID string `json:"board_id" jsonschema:"Board id (from list_boards)"`
	Path    string `json:"path" jsonschema:"Script file path to delete"`
	Etag    string `json:"etag" jsonschema:"sha256 of the current file content, from script_list (server requires If-Match)"`
}

type ScriptWriteArgs struct {
	BoardID string `json:"board_id" jsonschema:"Board id (from list_boards)"`
	Path    string `json:"path" jsonschema:"Script file path; the first file of an empty script MUST be main.js"`
	Content string `json:"content" jsonschema:"JavaScript (ESM) file content"`
	Etag    string `json:"etag,omitempty" jsonschema:"sha256 of the current file content (from script_list) to replace it; omit to create"`
}

type RenameBoardArgs struct {
	BoardID string `json:"board_id" jsonschema:"Board id (from list_boards)"`
	Name    string `json:"name" jsonschema:"New board name"`
}

type BoardIDArgs struct {
	BoardID string `json:"board_id" jsonschema:"Board id (from list_boards)"`
}

type ShapeArg struct {
	Kind  string   `json:"kind" jsonschema:"geo|text|note|arrow"`
	X     float64  `json:"x" jsonschema:"x position"`
	Y     float64  `json:"y" jsonschema:"y position"`
	W     float64  `json:"w,omitempty" jsonschema:"width (geo/text)"`
	H     float64  `json:"h,omitempty" jsonschema:"height (geo)"`
	Geo   string   `json:"geo,omitempty" jsonschema:"rectangle|ellipse|triangle|diamond|pentagon|hexagon|octagon|star|rhombus|rhombus-2|oval|trapezoid|arrow-right|arrow-left|arrow-up|arrow-down|x-box|check-box|heart|cloud"`
	Color string   `json:"color,omitempty" jsonschema:"black|grey|light-violet|violet|blue|light-blue|yellow|orange|green|light-green|red|magenta"`
	Fill  string   `json:"fill,omitempty" jsonschema:"solid|semi|pattern|none"`
	Text  string   `json:"text,omitempty" jsonschema:"label text; \\n = new paragraph"`
	Dx    *float64 `json:"dx,omitempty" jsonschema:"arrow: end offset x from x"`
	Dy    *float64 `json:"dy,omitempty" jsonschema:"arrow: end offset y from y"`
}

type DrawArgs struct {
	BoardID string     `json:"board_id" jsonschema:"Board id (from list_boards)"`
	Shapes  []ShapeArg `json:"shapes" jsonschema:"Shapes to draw"`
}

type RemoveShapesArgs struct {
	BoardID  string   `json:"board_id" jsonschema:"Board id (from list_boards)"`
	ShapeIDs []string `json:"shape_ids" jsonschema:"Shape ids to remove (shape:…)"`
}

// drawShapes connects, finds the page, builds records, pushes them.
func drawShapes(ctx context.Context, client *Client, args DrawArgs) (*mcp.CallToolResultFor[any], error) {
	// find the page id from a snapshot
	snap, err := client.Snapshot(ctx, args.BoardID)
	if err != nil {
		return nil, err
	}
	pageID := ""
	for _, raw := range snap.Records {
		var rec struct {
			TypeName string `json:"typeName"`
			ID       string `json:"id"`
		}
		if json.Unmarshal(raw, &rec) == nil && rec.TypeName == "page" {
			pageID = rec.ID
			break
		}
	}
	if pageID == "" {
		return nil, fmt.Errorf("no page found in board")
	}

	// connect live
	sess, err := Connect(ctx, client.Base, args.BoardID, client.Token)
	if err != nil {
		return nil, err
	}
	defer sess.Close()

	// build records
	puts := map[string]Record{}
	for i, sa := range args.Shapes {
		var rec map[string]any
		lines := strings.Split(sa.Text, "\n")
		switch sa.Kind {
		case "geo", "":
			geo := sa.Geo
			if geo == "" {
				geo = "rectangle"
			}
			color := sa.Color
			if color == "" {
				color = "black"
			}
			fill := sa.Fill
			if fill == "" {
				fill = "semi"
			}
			w, h := sa.W, sa.H
			if w == 0 {
				w = 200
			}
			if h == 0 {
				h = 120
			}
			rec = GeoShape(pageID, indexFor(i), sa.X, sa.Y, w, h, geo, color, fill, lines)
		case "text":
			w := sa.W
			if w == 0 {
				w = 400
			}
			rec = TextShape(pageID, indexFor(i), sa.X, sa.Y, w, lines, "m")
		case "note":
			color := sa.Color
			if color == "" {
				color = "yellow"
			}
			rec = NoteShape(pageID, indexFor(i), sa.X, sa.Y, color, lines)
		case "arrow":
			color := sa.Color
			if color == "" {
				color = "black"
			}
			dx, dy := 100.0, 0.0
			if sa.Dx != nil {
				dx = *sa.Dx
			}
			if sa.Dy != nil {
				dy = *sa.Dy
			}
			rec = ArrowShape(pageID, indexFor(i), sa.X, sa.Y, dx, dy, color, lines)
		default:
			return nil, fmt.Errorf("unknown shape kind %q", sa.Kind)
		}
		puts[rec["id"].(string)] = rec
	}

	diff := Diff{Puts: puts}
	res, err := sess.Push(ctx, diff)
	if err != nil {
		return nil, err
	}
	if res.Action != "commit" {
		return nil, fmt.Errorf("server %s the push (action=%s) — shapes not persisted; check shape props", res.Action, string(res.Raw))
	}

	ids := make([]string, 0, len(puts))
	for id := range puts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return textResult(fmt.Sprintf("drew %d shapes live: %s", len(puts), strings.Join(ids, ", "))), nil
}
