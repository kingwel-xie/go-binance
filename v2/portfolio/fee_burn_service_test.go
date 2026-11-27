package portfolio

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type feeBurnServiceTestSuite struct {
	baseTestSuite
}

func TestFeeBurnService(t *testing.T) {
	suite.Run(t, new(feeBurnServiceTestSuite))
}

func (s *feeBurnServiceTestSuite) TestGetUMFeeBurn() {
	data := []byte(`{"feeBurn": true}`)
	s.mockDo(data, nil)
	defer s.assertDo()
	s.assertReq(func(r *request) {
		e := newSignedRequest()
		s.assertRequestEqual(e, r)
	})

	res, err := s.client.NewGetUMFeeBurnService().Do(newContext())
	s.r().NoError(err)
	s.r().NotNil(res)
	s.r().True(res.FeeBurn)
}

func (s *feeBurnServiceTestSuite) TestToggleUMFeeBurnEnable() {
	data := []byte(`{"code": 200, "msg": "success"}`)
	s.mockDo(data, nil)
	defer s.assertDo()
	s.assertReq(func(r *request) {
		e := newSignedRequest().setParam("feeBurn", "true")
		s.assertRequestEqual(e, r)
	})

	err := s.client.NewToggleUMFeeBurnService().Enable().Do(newContext())
	s.r().NoError(err)
}

func (s *feeBurnServiceTestSuite) TestToggleUMFeeBurnDisable() {
	data := []byte(`{"code": 200, "msg": "success"}`)
	s.mockDo(data, nil)
	defer s.assertDo()
	s.assertReq(func(r *request) {
		e := newSignedRequest().setParam("feeBurn", "false")
		s.assertRequestEqual(e, r)
	})

	err := s.client.NewToggleUMFeeBurnService().Disable().Do(newContext())
	s.r().NoError(err)
}

func (s *feeBurnServiceTestSuite) TestToggleUMFeeBurnNotSet() {
	err := s.client.NewToggleUMFeeBurnService().Do(newContext())
	s.r().Error(err)
}
