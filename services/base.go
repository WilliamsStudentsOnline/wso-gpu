package services

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type BaseResponse struct {
	Status int        `json:"status"`
	Data   any        `json:"data,omitempty"`
	Error  *RespError `json:"error,omitempty"`
}

type RespError struct {
	Message string `json:"message"`
}

type BaseController struct{}

var Base = BaseController{}

func (BaseController) RespondOK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, BaseResponse{Status: http.StatusOK, Data: data})
}

func (BaseController) RespondError(c *gin.Context, status int, err error) {
	c.AbortWithStatusJSON(status, BaseResponse{Status: status, Error: &RespError{Message: err.Error()}})
}
