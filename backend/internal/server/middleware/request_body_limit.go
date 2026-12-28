package middleware

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/gin-gonic/gin"
)

const textBodyLimitKey = "gateway_text_body_limit"

// TextRequestBodyLimit applies the text limit to both the wire body and the
// decoded bytes read by gateway admission middleware.
func TextRequestBodyLimit(maxBytes int64, budgets ...*httputil.BodyMemoryBudget) gin.HandlerFunc {
	limit := RequestBodyLimit(maxBytes, budgets...)
	return func(c *gin.Context) {
		c.Set(textBodyLimitKey, maxBytes)
		limit(c)
	}
}

func readGatewayAdmissionBody(c *gin.Context) ([]byte, error) {
	body, err := httputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil {
		return nil, err
	}
	if limit := c.GetInt64(textBodyLimitKey); limit > 0 && int64(len(body)) > limit {
		return nil, &http.MaxBytesError{Limit: limit}
	}
	return body, nil
}

// RequestBodyLimit 使用 MaxBytesReader 限制请求体大小。
func RequestBodyLimit(maxBytes int64, budgets ...*httputil.BodyMemoryBudget) gin.HandlerFunc {
	return func(c *gin.Context) {
		if len(budgets) > 0 {
			ctx, release := httputil.WithRequestBodyMemoryBudget(c.Request.Context(), budgets[0])
			defer release()
			c.Request = c.Request.WithContext(ctx)
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		c.Next()
	}
}
