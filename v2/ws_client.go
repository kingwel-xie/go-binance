package binance

import (
	"context"
	"errors"
	"fmt"
	"github.com/adshao/go-binance/v2/common"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type WsClientState int32

const (
	WsInit         WsClientState = 0
	WsConnecting   WsClientState = 1
	WsConnected    WsClientState = 2
	WsAdminClosing WsClientState = 3
)

// Endpoints
var (
	WsAPIMainURL    = "wss://ws-api.binance.com:443/ws-api/v3"
	WsAPITestnetURL = "wss://testnet.binance.vision/ws-api/v3"
)

// ErrWsAPIUnconfirmed marks a WS API call whose request frame was written to
// the socket but no response arrived before the deadline. The exchange may
// have accepted the request (e.g. an order that is now live), so the caller
// must reconcile the actual state instead of treating it as a plain failure.
var ErrWsAPIUnconfirmed = errors.New("ws api request written but no response before deadline")

type _ResponseMap struct {
	lock sync.Mutex
	d    map[string]chan *WsApiResponse
}

func (m *_ResponseMap) LoadAndDelete(id string) chan *WsApiResponse {
	m.lock.Lock()
	defer m.lock.Unlock()
	if a := m.d[id]; a != nil {
		delete(m.d, id)
		return a
	}
	return nil
}

func (m *_ResponseMap) Set(id string, ch chan *WsApiResponse) {
	m.lock.Lock()
	defer m.lock.Unlock()
	m.d[id] = ch
}

var apiResponses = _ResponseMap{d: make(map[string]chan *WsApiResponse)}

type WsApiResponse struct {
	Id     string `json:"id"`
	Status int    `json:"status"`
	Error  struct {
		Code int64  `json:"code"`
		Msg  string `json:"msg"`
	} `json:"error"`
	Result     ObjectType `json:"result"`
	RateLimits []struct {
		RateLimitType string `json:"rateLimitType"`
		Interval      string `json:"interval"`
		IntervalNum   int    `json:"intervalNum"`
		Limit         int    `json:"limit"`
		Count         int    `json:"count"`
	} `json:"rateLimits"`
}

// ObjectType 自定义类型 for unmarshall
type ObjectType string

// UnmarshalJSON 实现 UnmarshalJSON 方法
func (o *ObjectType) UnmarshalJSON(data []byte) error {
	// 将 JSON 对象解析为字符串
	*o = ObjectType(data) // 直接将原始数据赋值为字符串
	return nil
}

// getWsAPIEndpoint return the base endpoint of the WebSocket API according the UseTestnet flag
func getWsAPIEndpoint() string {
	if UseTestnet {
		return WsAPITestnetURL
	}
	return WsAPIMainURL
}

type WsConnection struct {
	*websocket.Conn
	Done chan struct{}
	Stop chan struct{}
}

type _subscription struct {
	SubscriptionId int        `json:"subscriptionId"`
	Event          ObjectType `json:"event"`
}

func makeConn(handler WsUserDataHandler, errHandler ErrHandler) *WsConnection {
	Dialer := websocket.Dialer{
		Proxy:             http.ProxyFromEnvironment,
		HandshakeTimeout:  45 * time.Second,
		EnableCompression: true, // important for huge size message
	}

	c, _, err0 := Dialer.Dial(getWsAPIEndpoint(), nil)
	if err0 != nil {
		return nil
	}
	c.SetReadLimit(wsReadLimit)
	doneC := make(chan struct{})
	stopC := make(chan struct{})

	if errHandler == nil {
		errHandler = func(err error) {
			fmt.Printf("error websocket %s, %v\n", getWsAPIEndpoint(), err)
		}
	}

	wsHandler := func(message []byte) {
		j, err := newJSON(message)
		if err != nil {
			errHandler(err)
			return
		}

		event := new(WsUserDataEvent)
		err = json.Unmarshal(message, event)
		if err != nil {
			errHandler(err)
			return
		}

		switch UserDataEventType(j.Get("e").MustString()) {
		case UserDataEventTypeOutboundAccountPosition:
			err = json.Unmarshal(message, &event.AccountUpdate)
			if err != nil {
				errHandler(err)
				return
			}
		case UserDataEventTypeBalanceUpdate:
			err = json.Unmarshal(message, &event.BalanceUpdate)
			if err != nil {
				errHandler(err)
				return
			}
		case UserDataEventTypeExecutionReport:
			err = json.Unmarshal(message, &event.OrderUpdate)
			if err != nil {
				errHandler(err)
				return
			}
		case UserDataEventTypeListStatus:
			err = json.Unmarshal(message, &event.OCOUpdate)
			if err != nil {
				errHandler(err)
				return
			}
		}
		handler(event)
	}

	go func() {
		// This function will exit either on error from
		// websocket.Conn.ReadMessage or when the stopC channel is
		// closed by the client.
		defer close(doneC)
		timeout := WebsocketTimeout
		keepalive := WebsocketKeepalive
		if timeout <= 0 {
			timeout = 60 * time.Second
		}
		var pingErrC <-chan error
		if keepalive {
			pingErrC = keepAlive(c, timeout, doneC)
		}
		// Wait for the stopC channel to be closed.  We do that in a
		// separate goroutine because ReadMessage is a blocking
		// operation.
		go func() {
			select {
			case <-stopC:
			case <-doneC:
			}
			_ = c.Close()

		}()
		for {
			if keepalive {
				_ = c.SetReadDeadline(time.Now().Add(timeout))
			}
			_, message, err := c.ReadMessage()
			if err != nil {
				if pingErrC != nil {
					select {
					case werr := <-pingErrC:
						err = werr
					default:
					}
				}
				select {
				case <-stopC:
					// stopped by the caller: not a transport failure
				default:
					errHandler(err)
				}
				return
			}

			res := new(WsApiResponse)
			err = json.Unmarshal(message, res)
			if err != nil {
				return
			}
			if a := apiResponses.LoadAndDelete(res.Id); a != nil {
				a <- res
				close(a)
			} else {
				// handle it as a subscription event then
				if handler != nil {
					var subs _subscription
					err = json.Unmarshal(message, &subs)
					if err != nil {
						return
					}
					wsHandler([]byte(subs.Event))
				}
			}
		}
	}()

	return &WsConnection{
		c, doneC, stopC,
	}
}

func (c *Client) handleDisconnected(ch chan struct{}) {
	go func() {
		select {
		case <-ch:
		}
		// if it is triggered by AdminClose, just ignore
		if atomic.LoadInt32((*int32)(&c.wsState)) == int32(WsAdminClosing) {
			return
		}
		atomic.StoreInt32((*int32)(&c.wsState), int32(WsConnecting))
		c.debug("disconnected, try reconnecting later...")

		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				conn := makeConn(nil, nil)
				if conn != nil {
					c.WsConn = conn
					atomic.StoreInt32((*int32)(&c.wsState), int32(WsConnected))
					// well done, break the loop
					c.handleDisconnected(conn.Done)

					c.debug("reconnected with %s", c.BaseURL)
					return
				}
				c.debug("failed to connect to %s, retrying later...", c.BaseURL)
			}
		}
	}()
}

func (c *Client) Close() {
	if atomic.CompareAndSwapInt32((*int32)(&c.wsState), int32(WsConnected), int32(WsAdminClosing)) {
		if c.WsConn != nil {
			close(c.WsConn.Stop)
		}
	}
}

// Encode encodes the values into “URL encoded” form
// ("bar=baz&foo=quux") sorted by key.
func (v params) Encode() string {
	if len(v) == 0 {
		return ""
	}
	var buf strings.Builder
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		vs := v[k]
		if buf.Len() > 0 {
			buf.WriteByte('&')
		}
		buf.WriteString(k)
		buf.WriteByte('=')
		buf.WriteString(fmt.Sprintf("%v", vs))
	}
	return buf.String()
}

func (c *Client) parseWsRequest(r *request, opts ...RequestOption) (err error) {
	// set request options from user
	for _, opt := range opts {
		opt(r)
	}
	if r.recvWindow > 0 {
		r.setParam(recvWindowKey, r.recvWindow)
	}
	if r.wsParams == nil {
		r.wsParams = params{}
	}
	// collect params from query & form, construct wsParams
	// join multi-valued parameters so repeated keys are preserved
	for k, v := range r.query {
		if len(v) == 1 {
			r.wsParams[k] = v[0]
		} else {
			r.wsParams[k] = strings.Join(v, ",")
		}
	}
	for k, v := range r.form {
		if len(v) == 1 {
			r.wsParams[k] = v[0]
		} else {
			r.wsParams[k] = strings.Join(v, ",")
		}
	}

	if r.secType == secTypeSigned {
		r.wsParams[timestampKey] = currentTimestamp() - c.TimeOffset
		r.wsParams[apiKey] = c.APIKey
		raw := r.wsParams.Encode()

		kt := c.KeyType
		if kt == "" {
			kt = common.KeyTypeHmac
		}
		sf, err := common.SignFunc(kt)
		if err != nil {
			return err
		}
		sign, err := sf(c.SecretKey, raw)
		if err != nil {
			return err
		}
		r.wsParams[signatureKey] = *sign
	}

	c.debug("ws-method: %s, params: %v", r.wsMethod, r.wsParams)

	return nil
}

func (c *Client) callWsAPI(ctx context.Context, r *request, opts ...RequestOption) ([]byte, *RateLimits, error) {
	err := c.parseWsRequest(r, opts...)
	if err != nil {
		return nil, nil, err
	}

	// allocate channel, size 1
	id, ch := uuid.NewString(), make(chan *WsApiResponse, 1)

	req := map[string]interface{}{
		"id":     id,
		"method": r.wsMethod,
	}
	if len(r.wsParams) > 0 {
		req["params"] = r.wsParams
	}

	c.debug("request: %#v", req)

	apiResponses.Set(id, ch)
	c.Lock()
	err = c.WsConn.WriteJSON(req)
	c.Unlock()

	//f := c.do
	//if f == nil {
	//	f = c.HTTPClient.Do
	//}
	//res, err := f(req)
	if err != nil {
		return nil, nil, err
	}

	// bound the response wait: cap it at 15s even when the caller's ctx has
	// no deadline (or a very long one), while still honoring a shorter one
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	select {
	case <-ctx.Done():
		// the request was already written; the outcome is unknown
		return nil, nil, fmt.Errorf("%w: %v", ErrWsAPIUnconfirmed, ctx.Err())

	case res := <-ch:
		c.debug("response status code: %d", res.Status)
		c.debug("response raw: %s", string(res.Result))
		c.debug("response: %#v", res.Error)

		if res.Status >= http.StatusBadRequest {
			apiErr := new(common.APIError)
			apiErr.Code = res.Error.Code
			apiErr.Message = res.Error.Msg
			return nil, nil, apiErr
		}
		return []byte(res.Result), RateLimitsFromWsResponse(res), nil
	}
}
