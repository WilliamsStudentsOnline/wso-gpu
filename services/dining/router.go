package dining

import (
	"github.com/WilliamsStudentsOnline/wso-gpu/config"
	"github.com/WilliamsStudentsOnline/wso-gpu/lib/llm"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func SetupRouter(r *gin.RouterGroup, cfg *config.Config, model *llm.Client, log *zap.SugaredLogger) {
	ctl := &Controller{sum: Summarizer{LLM: model, Model: cfg.DiningModel}, log: log}
	r.POST("/summaries", ctl.Summaries)
}
