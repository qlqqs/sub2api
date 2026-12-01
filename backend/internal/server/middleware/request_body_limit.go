package middleware

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/gin-gonic/gin"
)

const textBodyLimitKey = "gateway_text_body_limit"

// TextRequestBodyLimit applies the text limit to both the wire body and the
// decoded bytes read by gateway admission middleware.
func TextRequestBodyLimit(maxBytes int64) gin.HandlerFunc {
	limit := RequestBodyLimit(maxBytes)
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
func RequestBodyLimit(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		c.Next()
	}
}
