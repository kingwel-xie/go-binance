package futures

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// FeeBurnService toggles BNB fee burn on futures trade for all symbols.
type FeeBurnService struct {
	c       *Client
	feeBurn string
}

// Enable turns on BNB fee burn.
func (s *FeeBurnService) Enable() *FeeBurnService {
	s.feeBurn = "true"
	return s
}

// Disable turns off BNB fee burn.
func (s *FeeBurnService) Disable() *FeeBurnService {
	s.feeBurn = "false"
	return s
}

// Do send request
func (s *FeeBurnService) Do(ctx context.Context, opts ...RequestOption) (err error) {
	if s.feeBurn == "" {
		return fmt.Errorf("feeBurn is required, call Enable() or Disable() before Do()")
	}
	r := &request{
		method:   http.MethodPost,
		endpoint: "/fapi/v1/feeBurn",
		secType:  secTypeSigned,
	}
	r.setFormParam("feeBurn", s.feeBurn)
	data, _, err := s.c.callAPI(ctx, r, opts...)
	if err != nil {
		return err
	}
	j, err := newJSON(data)
	if err != nil {
		return err
	}
	if msg := j.Get("msg").MustString(); msg != "" && msg != "success" {
		return fmt.Errorf("toggle fee burn failed: code=%d, msg=%s", j.Get("code").MustInt64(), msg)
	}
	return nil
}

// GetFeeBurnService gets BNB fee burn status on futures trade.
type GetFeeBurnService struct {
	c *Client
}

// Do send request
func (s *GetFeeBurnService) Do(ctx context.Context, opts ...RequestOption) (res *FeeBurn, err error) {
	r := &request{
		method:   http.MethodGet,
		endpoint: "/fapi/v1/feeBurn",
		secType:  secTypeSigned,
	}
	data, _, err := s.c.callAPI(ctx, r, opts...)
	if err != nil {
		return nil, err
	}
	res = new(FeeBurn)
	err = json.Unmarshal(data, res)
	if err != nil {
		return nil, err
	}

	return res, nil
}

// FeeBurn represents the BNB fee burn status.
type FeeBurn struct {
	FeeBurn bool `json:"feeBurn"`
}
