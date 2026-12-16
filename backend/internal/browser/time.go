package browser

import (
	"fmt"
	"time"
)

func RFC3339(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func ParseRFC3339(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0, fmt.Errorf("%s: 时间必须是 UTC RFC 3339: %w", ErrInvalidInput, err)
	}
	return t.UnixMilli(), nil
}
