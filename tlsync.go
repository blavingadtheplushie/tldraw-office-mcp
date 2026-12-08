// tlsync.go — minimal client for tldraw's tlsync websocket protocol (v8).
//
// Wire format: JSON text frames. Large messages are chunked as "{N}_data" where
// N counts the remaining chunks after the current one. Client messages:
// {"type":"connect","connectRequestId":…,"lastServerClock":-1,"protocolVersion":8,"schema":…}
// {"type":"push","requestId":…,"diff":{"puts":{id:record},"deletes":[ids]}}
// {"type":"ping"}  → server answers {"type":"pong"}
// Server answers connect with {"type":"connect","diff":{"puts":{…}}} containing
// the full board state, then streams {"type":"data","data":[patch…]} updates.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// debug enables verbose websocket logging to stderr.
var debug = os.Getenv("TLMCP_DEBUG") != ""

// SerializedSchema is the schema the client declares at connect time. It must
// be <= the server's versions (the server migrates records up for us).
type SerializedSchema struct {
	SchemaVersion int               `json:"schemaVersion"`
	Sequences     map[string]int    `json:"sequences"`
}

// defaultSchema mirrors tldraw office v1.26.0 (store 5, instance 26, geo 14…).
func defaultSchema() SerializedSchema {
	return SerializedSchema{
		SchemaVersion: 2,
		Sequences: map[string]int{
			"com.tldraw.store":                5,
			"com.tldraw.asset":                1,
			"com.tldraw.camera":               1,
			"com.tldraw.document":             2,
			"com.tldraw.instance":             26,
			"com.tldraw.instance_page_state":  5,
			"com.tldraw.page":                 1,
			"com.tldraw.instance_presence":    6,
			"com.tldraw.pointer":              1,
			"com.tldraw.shape":                4,
			"com.tldraw.user":                 1,
			"com.tldraw.asset.image":          6,
			"com.tldraw.asset.video":          5,
			"com.tldraw.asset.bookmark":       2,
			"com.tldraw.shape.arrow":          8,
			"com.tldraw.shape.bookmark":       4,
			"com.tldraw.shape.draw":           5,
			"com.tldraw.shape.embed":          4,
			"com.tldraw.shape.frame":          1,
			"com.tldraw.shape.geo":            14,
			"com.tldraw.shape.group":          0,
			"com.tldraw.shape.highlight":      4,
			"com.tldraw.shape.image":          7,
			"com.tldraw.shape.line":           5,
			"com.tldraw.shape.note":           15,
			"com.tldraw.shape.text":           4,
			"com.tldraw.shape.video":          6,
			"com.tldraw.binding.arrow":        1,
			"com.tldraw.comment-thread":       3,
			"com.tldraw.comment":              1,
			"com.tldraw.comment-reaction":     1,
		},
	}
}

// Record is a tldraw store record (shape, page, document, …).
type Record map[string]any

// Diff is a tlsync diff: puts by id, deletes by id.
type Diff struct {
	Puts   map[string]Record `json:"puts,omitempty"`
	Deletes []string         `json:"deletes,omitempty"`
}

type connectMessage struct {
	Type              string           `json:"type"`
	ConnectRequestID  string           `json:"connectRequestId"`
	LastServerClock   float64          `json:"lastServerClock"`
	ProtocolVersion   int              `json:"protocolVersion"`
	Schema            json.RawMessage `json:"schema"`
}

// networkDiff is the tlsync wire format: {"id": ["put", record] | ["patch", patch] | ["remove"]}.
type networkDiff map[string]json.RawMessage

// pushMessage is the client push: requestId, clientClock, diff, origin.
type pushMessage struct {
	Type        string      `json:"type"`
	RequestID   string      `json:"requestId"`
	ClientClock int64       `json:"clientClock"`
	Diff        networkDiff `json:"diff"`
	Origin      string      `json:"origin"`
}

type pingMessage struct {
	Type string `json:"type"`
}

// server messages
type serverMessage struct {
	Type string `json:"type"`
	// connect
	ConnectRequestID string          `json:"connectRequestId,omitempty"`
	HydrationType    string          `json:"hydrationType,omitempty"`
	ProtocolVersion  int             `json:"protocolVersion,omitempty"`
	Schema           json.RawMessage `json:"schema,omitempty"`
	ServerClock      float64         `json:"serverClock,omitempty"`
	Diff             *Diff           `json:"diff,omitempty"`
	IsReadonly       bool            `json:"isReadonly,omitempty"`
	// push_result (NOTE: the server does NOT echo requestId — match by clientClock)
	RequestID string          `json:"requestId,omitempty"`
	ClientClock int64         `json:"clientClock,omitempty"`
	Action   json.RawMessage `json:"action,omitempty"`
	// data
	Data []json.RawMessage `json:"data,omitempty"`
	// reject
	Reason string `json:"reason,omitempty"`
}

// Session is a live tlsync session on one board.
type Session struct {
	conn        *websocket.Conn
	boardID     string
	mu          sync.Mutex
	records     map[string]Record // hydrated state, by record id
	serverClock float64
	connected   chan struct{} // closed on connect
	// push_result tracking: requestId → chan
	pending     map[string]chan *pushResult
	clientClock int64
	err         error
}

type pushResult struct {
	Action string          // "commit" | "discard" | "rebaseWithDiff"
	Raw    json.RawMessage // full action payload
}

// Connect opens a websocket to /connect/:boardId and performs the handshake.
// The token may be passed as ?token= query param (accepted by the server).
// The schema is fetched from the board's snapshot endpoint: a hardcoded
// schema gets rejected with close code 4099 CLIENT_TOO_OLD when the board's
// sequences are newer than ours.
func Connect(ctx context.Context, base, boardID, token string) (*Session, error) {
	// fetch the board's exact schema via the rest snapshot endpoint
	snap, err := NewClient(base, token).Snapshot(ctx, boardID)
	if err != nil {
		return nil, fmt.Errorf("fetch board schema: %w", err)
	}
	return ConnectWithSchema(ctx, base, boardID, token, snap.Schema)
}

// ConnectWithSchema connects with an explicit serialized schema (raw JSON).
func ConnectWithSchema(ctx context.Context, base, boardID, token string, schema json.RawMessage) (*Session, error) {
	wsBase := strings.Replace(base, "https://", "wss://", 1)
	if strings.HasPrefix(base, "http://") {
		wsBase = strings.Replace(base, "http://", "ws://", 1)
	}
	url := fmt.Sprintf("%s/connect/%s?sessionId=%s&token=%s", wsBase, boardID, urlQueryEscape(randomID()), urlQueryEscape(token))
	ctx2, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx2, url, &websocket.DialOptions{})
	if err != nil {
		if resp != nil {
			return nil, fmt.Errorf("ws dial: %w (HTTP %d)", err, resp.StatusCode)
		}
		return nil, fmt.Errorf("ws dial: %w", err)
	}
	// the connect reply contains the full board state and can be several MB.
	// default read limit is 32 KiB, which silently kills big boards.
	conn.SetReadLimit(64 << 20)
	s := &Session{
		conn:      conn,
		boardID:   boardID,
		records:   map[string]Record{},
		connected: make(chan struct{}),
		pending:   map[string]chan *pushResult{},
	}
	reqID := randomID()
	cm := connectMessage{
		Type:             "connect",
		ConnectRequestID: reqID,
		LastServerClock:  -1,
		ProtocolVersion:  8,
		Schema:           json.RawMessage(schema),
	}
	if err := s.sendJSON(cm); err != nil {
		conn.Close(websocket.StatusNormalClosure, "bye")
		return nil, fmt.Errorf("send connect: %w", err)
	}
	// read loop
	go s.readLoop()
	// wait for the connect reply (or error)
	select {
	case <-s.connected:
		return s, nil
	case <-ctx.Done():
		conn.Close(websocket.StatusNormalClosure, "bye")
		return nil, ctx.Err()
	case <-time.After(20 * time.Second):
		conn.Close(websocket.StatusNormalClosure, "bye")
		return nil, fmt.Errorf("timeout waiting for connect reply")
	}
}

func (s *Session) sendJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	// chunk if needed (server max assembled message ~1M chars; be safe at 512k)
	const maxChunk = 512 * 1024
	wctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if len(data) <= maxChunk {
		return s.conn.Write(wctx, websocket.MessageText, data)
	}
	// split into chunks: "N_chunk" with N = remaining chunks after this one
	chunks := (len(data) + maxChunk - 1) / maxChunk
	for i := 0; i < chunks; i++ {
		start := i * maxChunk
		end := start + maxChunk
		if end > len(data) {
			end = len(data)
		}
		remaining := chunks - i - 1
		frame := fmt.Sprintf("%d_%s", remaining, data[start:end])
		if err := s.conn.Write(wctx, websocket.MessageText, []byte(frame)); err != nil {
			return err
		}
	}
	return nil
}

// readLoop processes incoming frames until the socket closes.
func (s *Session) readLoop() {
	var assembler chunkAssembler
	for {
		typ, data, err := s.conn.Read(context.Background())
		if err != nil {
			s.mu.Lock()
			s.err = err
			// fail all pending pushes: nobody will answer them
			for id, ch := range s.pending {
				ch <- &pushResult{Action: "error: " + err.Error()}
				delete(s.pending, id)
			}
			s.mu.Unlock()
			return
		}
		if typ != websocket.MessageText {
			continue
		}
		msgStr := string(data)
		if debug {
			fmt.Fprintf(os.Stderr, "ws recv: %s\n", truncate([]byte(msgStr), 300))
		}
		// handle chunked messages
		if !strings.HasPrefix(msgStr, "{") {
			assembled, err := assembler.handle(msgStr)
			if err != nil {
				s.mu.Lock()
				s.err = err
				s.mu.Unlock()
				return
			}
			if assembled == nil {
				continue
			}
			msgStr = *assembled
		}
		var msg serverMessage
		if err := json.Unmarshal([]byte(msgStr), &msg); err != nil {
			continue // ignore unknown frames
		}
		switch msg.Type {
		case "connect":
			s.applyDiff(msg.Diff)
			s.mu.Lock()
			s.serverClock = msg.ServerClock
			s.mu.Unlock()
			close(s.connected)
		case "data":
			for _, raw := range msg.Data {
				var inner serverMessage
				if err := json.Unmarshal(raw, &inner); err != nil {
					continue
				}
				switch inner.Type {
				case "patch":
					s.applyDiff(inner.Diff)
				case "push_result":
					s.deliverPushResult(&inner)
				}
			}
		case "patch":
			s.applyDiff(msg.Diff)
		case "push_result":
			s.deliverPushResult(&msg)
		case "pong":
			// keepalive
		case "reject":
			s.mu.Lock()
			s.err = fmt.Errorf("rejected: %s", msg.Reason)
			s.mu.Unlock()
			return
		}
	}
}

// deliverPushResult routes a push_result to the waiting Push call.
// The server does not echo requestId, so we match on clientClock.
func (s *Session) deliverPushResult(msg *serverMessage) {
	s.mu.Lock()
	var ch chan *pushResult
	// exact clientClock match first
	for id, c := range s.pending {
		if id == fmt.Sprintf("clock:%d", msg.ClientClock) {
			ch = c
			delete(s.pending, id)
			break
		}
	}
	// fallback: if only one push is pending, it's for us
	if ch == nil && len(s.pending) == 1 {
		for id, c := range s.pending {
			ch = c
			delete(s.pending, id)
			break
		}
	}
	s.mu.Unlock()
	if ch == nil {
		return
	}
	action := "unknown"
	if len(msg.Action) > 0 {
		var a string
		if json.Unmarshal(msg.Action, &a) == nil {
			action = a
		} else {
			action = "rebaseWithDiff"
		}
	}
	ch <- &pushResult{Action: action, Raw: msg.Action}
}

func (s *Session) applyDiff(d *Diff) {
	if d == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, rec := range d.Puts {
		s.records[id] = rec
	}
	for _, id := range d.Deletes {
		delete(s.records, id)
	}
}

// Push sends a diff to the server and waits for the push_result.
// Returns the action: "commit" (persisted), "discard" (rejected) or "rebaseWithDiff".
func (s *Session) Push(ctx context.Context, diff Diff) (*pushResult, error) {
	nd := networkDiff{}
	for id, rec := range diff.Puts {
		op, err := json.Marshal([]any{"put", rec})
		if err != nil {
			return nil, err
		}
		nd[id] = op
	}
	for _, id := range diff.Deletes {
		op, err := json.Marshal([]any{"remove"})
		if err != nil {
			return nil, err
		}
		nd[id] = op
	}
	reqID := randomID()
	clock := s.nextClock()
	ch := make(chan *pushResult, 1)
	s.mu.Lock()
	s.pending[fmt.Sprintf("clock:%d", clock)] = ch
	s.mu.Unlock()
	pm := pushMessage{Type: "push", RequestID: reqID, ClientClock: clock, Diff: nd, Origin: "remote"}
	if err := s.sendJSON(pm); err != nil {
		s.mu.Lock()
		delete(s.pending, fmt.Sprintf("clock:%d", clock))
		s.mu.Unlock()
		return nil, err
	}
	select {
	case res := <-ch:
		return res, nil
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pending, fmt.Sprintf("clock:%d", clock))
		s.mu.Unlock()
		return nil, ctx.Err()
	case <-time.After(30 * time.Second):
		s.mu.Lock()
		delete(s.pending, fmt.Sprintf("clock:%d", clock))
		s.mu.Unlock()
		return nil, fmt.Errorf("timeout waiting for push_result")
	}
}

// nextClock returns a unique client clock value for push correlation.
func (s *Session) nextClock() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clientClock++
	return s.clientClock
}

// Records returns a copy of the hydrated state.
func (s *Session) Records() map[string]Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]Record, len(s.records))
	for k, v := range s.records {
		out[k] = v
	}
	return out
}

// Close closes the websocket.
func (s *Session) Close() error {
	// NOTE: do NOT send a close frame. The tldraw office server keeps the
	// session in a ~30s grace period and rejects new connections from the
	// same user with close code 4099 (session conflict). Just drop the TCP
	// connection: the server reaps it, and a fresh sessionId avoids clashes.
	return s.conn.CloseNow()
}

// Err returns any fatal read error.
func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func randomID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// chunkAssembler reassembles "{N}_data" chunked frames.
type chunkAssembler struct {
	state        string // "idle" or "collecting"
	chunks       []string
	totalChunks  int
}

func (a *chunkAssembler) handle(msg string) (*string, error) {
	// chunk format: N_data (N = number of chunks remaining after this one)
	idx := strings.Index(msg, "_")
	if idx < 0 {
		return nil, fmt.Errorf("invalid chunk: %q", truncate([]byte(msg), 20))
	}
	nStr := msg[:idx]
	var n int
	if _, err := fmt.Sscanf(nStr, "%d", &n); err != nil {
		return nil, fmt.Errorf("invalid chunk number: %q", nStr)
	}
	data := msg[idx+1:]
	if a.state == "idle" {
		a.totalChunks = n + 1
		a.chunks = []string{data}
		a.state = "collecting"
	} else {
		a.chunks = append(a.chunks, data)
	}
	if len(a.chunks) == a.totalChunks {
		joined := strings.Join(a.chunks, "")
		a.state = "idle"
		a.chunks = nil
		return &joined, nil
	}
	return nil, nil
}
