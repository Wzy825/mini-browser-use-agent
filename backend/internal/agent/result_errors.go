package agent

import "errors"

var (
	ErrPermanentResult = errors.New("permanent result error")
	ErrTemporaryResult = errors.New("temporary result error")
)
