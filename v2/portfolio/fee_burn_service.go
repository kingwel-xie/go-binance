package portfolio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// GetUMFeeBurnService gets BNB fee burn status for UM futures trade.
type GetUMFeeBurnService struct {
	c *Client
}

// Do send request
func (s *GetUMFeeBurnService) Do(ctx context.Context, opts ...RequestOption) (res *FeeBurn, err error) {
	r := &request{
		method:   http.MethodGet,
		endpoint: "/papi/v1/um/feeBurn",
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

// ToggleUMFeeBurnService toggles BNB fee burn for UM futures trade.
type ToggleUMFeeBurnService struct {
	c       *Client
	feeBurn string
}

// Enable turns on BNB fee burn.
func (s *ToggleUMFeeBurnService) Enable() *ToggleUMFeeBurnService {
	s.feeBurn = "true"
	return s
}

// Disable turns off BNB fee burn.
func (s *ToggleUMFeeBurnService) Disable() *ToggleUMFeeBurnService {
	s.feeBurn = "false"
	return s
}

// Do send request
func (s *ToggleUMFeeBurnService) Do(ctx context.Context, opts ...RequestOption) (err error) {
	if s.feeBurn == "" {
		return fmt.Errorf("feeBurn is required, call Enable() or Disable() before Do()")
	}
	r := &request{
		method:   http.MethodPost,
		endpoint: "/papi/v1/um/feeBurn",
		secType:  secTypeSigned,
	}
	r.setParam("feeBurn", s.feeBurn)
	data, _, err := s.c.callAPI(ctx, r, opts...)
	if err != nil {
		return err
	}
	j, err := newJSON(data)
	if err != nil {
		return err
	}
	if msg := j.Get("msg").MustString(); msg != "" && msg != "success" {
		return fmt.Errorf("toggle UM fee burn failed: code=%d, msg=%s", j.Get("code").MustInt64(), msg)
	}
	return nil
}

// FeeBurn represents the BNB fee burn status.
type FeeBurn struct {
	FeeBurn bool `json:"feeBurn"`
}
