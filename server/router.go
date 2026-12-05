package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/WilliamsStudentsOnline/wso-gpu/config"
	"github.com/WilliamsStudentsOnline/wso-gpu/lib/llm"
	"github.com/WilliamsStudentsOnline/wso-gpu/services"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	// Services
	diningService "github.com/WilliamsStudentsOnline/wso-gpu/services/dining"
)

func SetupRouter(cfg *config.Config, model *llm.Client, log *zap.SugaredLogger) (*gin.Engine, error) {
	if !cfg.IsDevelopment() {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	// No proxy in front: ClientIP must be the real peer, never a header
	if err := r.SetTrustedProxies(nil); err != nil {
		return nil, err
	}
	r.Use(requestLogger(log.Named("http")), gin.Recovery())

	prefixes, err := cfg.Prefixes()
	if err != nil {
		return nil, err
	}

	r.GET("/health", healthCheck(model))

	api := r.Group("/api/v1", allowIPs(prefixes), requireToken(cfg.Token), requestTimeout(cfg.RequestTimeout))
	diningService.SetupRouter(api.Group("/dining"), cfg, model, log.Named("dining"))

	r.NoRoute(func(c *gin.Context) {
		services.Base.RespondError(c, http.StatusNotFound, errors.New("not found"))
	})
	return r, nil
}

func healthCheck(model *llm.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()
		if _, err := model.Models(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"ok": false, "ollama": false})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "ollama": true})
	}
}
