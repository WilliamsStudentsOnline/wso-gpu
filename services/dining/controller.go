package dining

import (
	"context"
	"errors"
	"net/http"

	"github.com/WilliamsStudentsOnline/wso-gpu/services"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const maxMenuBytes = 4 << 20

type Controller struct {
	services.BaseController
	sum Summarizer
	log *zap.SugaredLogger
}

type SummariesResponse struct {
	Model string `json:"model"`
	// hall -> meal -> summary; meals that failed are left out
	Summaries map[string]map[string]string `json:"summaries"`
}

// Summaries takes a dining.json menu and returns a short summary per hall and meal
func (ctl *Controller) Summaries(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxMenuBytes)
	var menu Menu
	if err := c.ShouldBindJSON(&menu); err != nil {
		ctl.RespondError(c, http.StatusBadRequest, err)
		return
	}
	resp := SummariesResponse{Model: ctl.sum.Model, Summaries: map[string]map[string]string{}}
	for _, s := range Select(menu) {
		summary, err := ctl.sum.Summarize(c.Request.Context(), s)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			ctl.RespondError(c, http.StatusGatewayTimeout, err)
			return
		}
		if err != nil {
			ctl.log.Warnw("summarize", "hall", s.Hall, "meal", s.Meal, "error", err)
			continue
		}
		if resp.Summaries[s.Hall] == nil {
			resp.Summaries[s.Hall] = map[string]string{}
		}
		resp.Summaries[s.Hall][s.Meal] = summary
	}
	ctl.RespondOK(c, resp)
}
