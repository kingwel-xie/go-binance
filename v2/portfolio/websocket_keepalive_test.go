package portfolio

import (
	"net/http"
	"net/http/httptest"
	"strings"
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

// TestWsServeKeepaliveDoesNotCloseHealthyStream is the regression test for the
// old pong/ticker race: a healthy connection receiving pongs must stay open
// past the keepalive timeout, and an explicit stop must remain silent.
func TestWsServeKeepaliveDoesNotCloseHealthyStream(t *testing.T) {
	origKeepalive, origTimeout := WebsocketKeepalive, WebsocketTimeout
	defer func() {
		WebsocketKeepalive = origKeepalive
		WebsocketTimeout = origTimeout
	}()
	WebsocketKeepalive = true
	WebsocketTimeout = 200 * time.Millisecond

	srv := testWsServer(t, func(c *websocket.Conn) {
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
		t.Fatal("healthy keepalive stream was closed")
	case err := <-errCh:
		t.Fatalf("healthy keepalive stream reported error: %v", err)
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

func TestWsServeReportsTransportError(t *testing.T) {
	origKeepalive := WebsocketKeepalive
	defer func() { WebsocketKeepalive = origKeepalive }()
	WebsocketKeepalive = false

	srv := testWsServer(t, func(c *websocket.Conn) {
		_ = c.WriteMessage(websocket.TextMessage, []byte("hello"))
	})

	got := make(chan string, 1)
	errCh := make(chan error, 1)
	doneC, _, err := wsServe(&WsConfig{Endpoint: testWsURL(srv)}, func(msg []byte) {
		got <- string(msg)
	}, func(err error) {
		errCh <- err
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	select {
	case msg := <-got:
		if msg != "hello" {
			t.Fatalf("unexpected message %q", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no message delivered")
	}
	select {
	case <-errCh:
	case <-time.After(2 * time.Second):
		t.Fatal("transport error was not reported")
	}
	select {
	case <-doneC:
	case <-time.After(2 * time.Second):
		t.Fatal("doneC did not close after transport error")
	}
}
