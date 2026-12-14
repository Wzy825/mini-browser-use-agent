package browser

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"

	"minibrowser/backend/internal/browser/cdp"
)

func ConnectCDP(ctx context.Context, wsURL string) (*cdp.Client, error) {
	c, err := cdp.Dial(ctx, wsURL)
	if err != nil {
		return nil, translateDialErr(err)
	}
	return c, nil
}
func translateDialErr(err error) error {
	var dnsErr *net.DNSError
	switch {
	case errors.As(err, &dnsErr):
		return NewCodeError(ErrNavDNS, "域名解析失败: "+err.Error())
	case strings.Contains(err.Error(), "x509"),
		strings.Contains(err.Error(), "certificate"):
		return NewCodeError(ErrNavTLS, "证书校验失败: "+err.Error())
	case os.IsTimeout(err), errors.Is(err, context.DeadlineExceeded):
		return NewCodeError(ErrNavTimeout, "连接超时: "+err.Error())
	default:
		return NewCodeError(ErrCDPDisconnected, "连接失败: "+err.Error())
	}
}
