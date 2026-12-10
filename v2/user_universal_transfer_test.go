package binance

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type userUniversalTransferTestSuite struct {
	baseTestSuite
}

func TestUserUniversalTransferService(t *testing.T) {
	suite.Run(t, new(userUniversalTransferTestSuite))
}

func (s *userUniversalTransferTestSuite) TestUserUniversalTransfer() {
	data := []byte(`
	{
		"tranId":13526853623
	}
	`)
	s.mockDo(data, nil)
	defer s.assertDo()

	types := "MAIN_C2C"
	asset := "USDT"
	amount := 0.1
	fromSymbol := "USDT"
	toSymbol := "USDT"

	s.assertReq(func(r *request) {
		e := newSignedRequest().setParams(params{
			"type":       types,
			"asset":      asset,
			"amount":     amount,
			"fromSymbol": fromSymbol,
			"toSymbol":   toSymbol,
		})
		s.assertRequestEqual(e, r)
	})

	res, err := s.client.NewUserUniversalTransferService().
		Type(types).
		Asset(asset).
		Amount(amount).
		FromSymbol(fromSymbol).
		ToSymbol(toSymbol).
		Do(newContext())

	r := s.r()
	r.NoError(err)
	r.Equal(int64(13526853623), res.ID)
}

func (s *userUniversalTransferTestSuite) TestListUserUniversalTransfer() {
	data := []byte(`
	{
		"total": 2,
		"rows": [
			{
				"asset": "USDT",
				"amount": "100.00000000",
				"type": "MAIN_UMFUTURE",
				"status": "CONFIRMED",
				"tranId": 13526853623,
				"timestamp": 1599627722000
			},
			{
				"asset": "USDT",
				"amount": "50.00000000",
				"type": "UMFUTURE_MAIN",
				"status": "CONFIRMED",
				"tranId": 13526853624,
				"timestamp": 1599627822000
			}
		]
	}
	`)
	s.mockDo(data, nil)
	defer s.assertDo()

	s.assertReq(func(r *request) {
		e := newSignedRequest().setParams(params{
			"type":       "MAIN_UMFUTURE",
			"startTime":  int64(1599627722000),
			"endTime":    int64(1599627822000),
			"current":    1,
			"size":       100,
			"fromSymbol": "USDT",
			"toSymbol":   "USDT",
		})
		s.assertRequestEqual(e, r)
	})

	res, err := s.client.NewListUserUniversalTransferService().
		Type("MAIN_UMFUTURE").
		StartTime(1599627722000).
		EndTime(1599627822000).
		Current(1).
		Size(100).
		FromSymbol("USDT").
		ToSymbol("USDT").
		Do(newContext())

	r := s.r()
	r.NoError(err)
	r.Equal(2, res.Total)
	r.Len(res.Rows, 2)
	r.Equal("USDT", res.Rows[0].Asset)
	r.Equal("100.00000000", res.Rows[0].Amount)
	r.Equal("MAIN_UMFUTURE", res.Rows[0].Type)
	r.Equal("CONFIRMED", res.Rows[0].Status)
	r.Equal(int64(13526853623), res.Rows[0].TranID)
	r.Equal(int64(1599627722000), res.Rows[0].Timestamp)
}
