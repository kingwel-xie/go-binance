package options

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func testWsServer(t *testing.T, handler func(*websocket.Conn)) *httptest.Server {
	t.Helper()
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		handler(c)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func testWsURL(srv *httptest.Server) string {
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

// TestWsServeOptionsKeepalive: options keeps its server-ping model. Incoming
// server pings must keep the stream alive past WebsocketTimeout, the ping
// handler must answer with a pong, and an explicit stop stays silent.
func TestWsServeOptionsKeepalive(t *testing.T) {
	origKeepalive, origTimeout, origPong := WebsocketKeepalive, WebsocketTimeout, WebsocketPongTimeout
	defer func() {
		WebsocketKeepalive = origKeepalive
		WebsocketTimeout = origTimeout
		WebsocketPongTimeout = origPong
	}()
	WebsocketKeepalive = true
	WebsocketTimeout = 200 * time.Millisecond
	WebsocketPongTimeout = 100 * time.Millisecond

	srv := testWsServer(t, func(c *websocket.Conn) {
		stopPing := make(chan struct{})
		var once sync.Once
		stop := func() { once.Do(func() { close(stopPing) }) }
		defer stop()
		go func() {
			ticker := time.NewTicker(50 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopPing:
					return
				case <-ticker.C:
					if err := c.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second)); err != nil {
						return
					}
				}
			}
		}()
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	})

	errCh := make(chan error, 1)
	doneC, stopC, err := wsServe(&WsConfig{Endpoint: testWsURL(srv)}, func([]byte) {}, func(err error) {
		errCh <- err
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	select {
	case <-doneC:
		t.Fatal("healthy options keepalive stream was closed")
	case err := <-errCh:
		t.Fatalf("healthy options keepalive stream reported error: %v", err)
	case <-time.After(700 * time.Millisecond):
	}

	close(stopC)
	select {
	case <-doneC:
	case <-time.After(2 * time.Second):
		t.Fatal("stopC did not close the stream")
	}
	select {
	case err := <-errCh:
		t.Fatalf("administrative stop reported error: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
}
