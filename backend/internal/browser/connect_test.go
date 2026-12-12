package browser

import (
	"context"
	"errors"
	"net"
	"testing"
)

// L1-4：三类连接错误必须能分开，不能统一报一句"连接失败"。
// 用构造的 error 测，不联网、不依赖浏览器。
func TestTranslateDialErr(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"dns", &net.DNSError{Err: "no such host", Name: "no-such-host.invalid"}, ErrNavDNS},
		{"tls", errors.New("x509: certificate signed by unknown authority"), ErrNavTLS},
		{"timeout", context.DeadlineExceeded, ErrNavTimeout},
		{"refused", errors.New("dial tcp 127.0.0.1:1: connect: connection refused"), ErrCDPDisconnected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := translateDialErr(tc.err)
			ce, ok := got.(*CodeError)
			if !ok {
				t.Fatalf("应返回 *CodeError,实际 %T", got)
			}
			if ce.Code != tc.want {
				t.Fatalf("应回 %s,实际 %s", tc.want, ce.Code)
			}
			// 原始错误文本必须保留（Q2 的交付物）
			if ce.Message == "" {
				t.Fatal("message 不能为空，要保留原始错误")
			}
		})
	}
}
