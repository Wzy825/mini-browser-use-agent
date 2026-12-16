package browser

import (
	"context"

	"minibrowser/backend/internal/browser/cdp"
)

// SetViewport 定死渲染视口。
// 1440×900 是契约里的唯一权威：截图、命中测试、输入坐标全按它算。
func SetViewport(ctx context.Context, c *cdp.Client, sessionID string, v Viewport) error {
	v = v.WithDefaults()
	return c.Call(ctx, sessionID, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             v.W,
		"height":            v.H,
		"deviceScaleFactor": v.DPR,
		"mobile":            false,
	}, nil)
}

// ReadViewport 读回真实内视口，用来验证"到底定住没有"。
//
// 读的是 window.innerWidth/innerHeight（渲染视口），不是 window.outerWidth（窗口外框）。
// 有头模式下两者会差几十像素（边框、标题栏），所以 L1-5 必须在 headless 下验。
func ReadViewport(ctx context.Context, c *cdp.Client, sessionID string) (Viewport, error) {
	var v Viewport

	get := func(expr string) (int, error) {
		var r struct {
			Result struct {
				Value int `json:"value"`
			} `json:"result"`
		}
		if err := c.Call(ctx, sessionID, "Runtime.evaluate",
			map[string]any{"expression": expr, "returnByValue": true}, &r); err != nil {
			return 0, err
		}
		return r.Result.Value, nil
	}

	var err error
	if v.W, err = get("window.innerWidth"); err != nil {
		return v, err
	}
	if v.H, err = get("window.innerHeight"); err != nil {
		return v, err
	}
	if v.DPR, err = get("window.devicePixelRatio"); err != nil {
		return v, err
	}
	return v, nil
}
