package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/WilliamsStudentsOnline/wso-gpu/services"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func requestLogger(log *zap.SugaredLogger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.Infow("request",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"ip", c.ClientIP(),
			"duration", time.Since(start),
		)
	}
}

func allowIPs(prefixes []netip.Prefix) gin.HandlerFunc {
	return func(c *gin.Context) {
		if len(prefixes) == 0 {
			return
		}
		if a, err := netip.ParseAddr(c.ClientIP()); err == nil {
			for _, p := range prefixes {
				if p.Contains(a.Unmap()) {
					return
				}
			}
		}
		services.Base.RespondError(c, http.StatusForbidden, errors.New("forbidden"))
	}
}

func requireToken(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if token == "" {
			return
		}
		got, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			services.Base.RespondError(c, http.StatusUnauthorized, errors.New("unauthorized"))
		}
	}
}

func requestTimeout(d time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), d)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
