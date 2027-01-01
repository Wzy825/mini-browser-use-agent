package server

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	ctxUserKey = "authUserID"
	ctxProjKey = "authProjectID"
)

// authRequired 统一鉴权：只有配置了 MBA_API_KEY 才启用（本地/测试默认关闭）。
func authRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodOptions || c.Request.URL.Path == "/health" {
			c.Next()
			return
		}
		key := strings.TrimSpace(os.Getenv("MBA_API_KEY"))
		if key == "" {
			c.Next()
			return
		}
		token := bearerToken(c.GetHeader("Authorization"))
		if token == "" {
			token = strings.TrimSpace(c.Query("token"))
		}
		if token == "" {
			if cookie, err := c.Cookie("mba_token"); err == nil {
				token = cookie
			}
		}
		if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(key)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": gin.H{"code": "UNAUTHORIZED", "message": "缺少或无效的访问令牌", "retryable": false},
			})
			return
		}
		// 用 header/query 鉴权成功后种 cookie，后续 <img>/<video>/文件链接自动带上
		if _, err := c.Cookie("mba_token"); err != nil {
			c.SetCookie("mba_token", key, 0, "/", "", false, true)
		}
		c.Set(ctxUserKey, envOr("MBA_AUTH_USER", "u1"))
		c.Set(ctxProjKey, envOr("MBA_AUTH_PROJECT", "local"))
		c.Next()
	}
}

func bearerToken(h string) string {
	const p = "Bearer "
	if len(h) > len(p) && strings.EqualFold(h[:len(p)], p) {
		return strings.TrimSpace(h[len(p):])
	}
	return ""
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func authedUserID(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if v, ok := c.Get(ctxUserKey); ok {
		if s, _ := v.(string); s != "" {
			return s
		}
	}
	return ""
}
