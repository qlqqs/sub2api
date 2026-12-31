package admin

import (
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *OpenAIOAuthHandler) SetPoolMath(s *service.PoolMathService) { h.poolMath = s }
func (h *OpenAIOAuthHandler) GetPoolSettings(c *gin.Context) {
	if _, ok := importOwner(c); !ok {
		return
	}
	s, err := h.poolMath.Store.Settings(c.Request.Context())
	if err != nil {
		response.Error(c, 503, "无法读取号池设置")
		return
	}
	response.Success(c, s)
}
func (h *OpenAIOAuthHandler) SavePoolSettings(c *gin.Context) {
	if _, ok := importOwner(c); !ok {
		return
	}
	var req struct {
		service.PoolMathQuestion
		MathModel           *string                    `json:"math_model"`
		MathReasoningEffort *string                    `json:"math_reasoning_effort"`
		Questions           []service.PoolMathQuestion `json:"questions"`
		MathEnabled         *bool                      `json:"math_enabled"`
		PollMinutes         int                        `json:"poll_minutes"`
		AutoReloginEnabled  *bool                      `json:"auto_relogin_enabled"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
	if err := c.ShouldBindJSON(&req); err != nil || req.MathEnabled == nil || req.AutoReloginEnabled == nil {
		response.BadRequest(c, "号池配置无效")
		return
	}
	s := service.PoolSettings{MathEnabled: *req.MathEnabled, Questions: req.Questions, PoolMathQuestion: req.PoolMathQuestion, PollMinutes: req.PollMinutes, AutoReloginEnabled: *req.AutoReloginEnabled}
	// Older clients can still save unrelated fields without resetting model settings.
	if req.MathModel == nil || req.MathReasoningEffort == nil {
		current, err := h.poolMath.Store.Settings(c.Request.Context())
		if err != nil {
			response.Error(c, 503, "无法读取号池设置")
			return
		}
		s.MathModel, s.MathReasoningEffort = current.MathModel, current.MathReasoningEffort
	}
	if req.MathModel != nil {
		if strings.TrimSpace(*req.MathModel) == "" {
			response.BadRequest(c, "请输入检测模型名称")
			return
		}
		s.MathModel = *req.MathModel
	}
	if req.MathReasoningEffort != nil {
		if strings.TrimSpace(*req.MathReasoningEffort) == "" {
			response.BadRequest(c, "请选择推理强度")
			return
		}
		s.MathReasoningEffort = *req.MathReasoningEffort
	}
	if err := s.Validate(); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	if err := h.poolMath.Store.UpdateSettings(c.Request.Context(), s); err != nil {
		response.Error(c, 503, "无法保存号池设置")
		return
	}
	response.Success(c, s)
}

func (h *OpenAIOAuthHandler) PoolMathHistory(c *gin.Context) {
	if _, ok := importOwner(c); !ok {
		return
	}
	var req struct {
		SummaryOnly   bool    `json:"summary_only"`
		IncludeWindow bool    `json:"include_window"`
		IDs           []int64 `json:"account_ids" binding:"required,min=1,max=200,dive,gt=0"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "每次最多查询 200 个账号")
		return
	}
	result, err := h.poolMath.Store.History(c.Request.Context(), req.IDs, req.SummaryOnly)
	if err != nil {
		response.Error(c, 503, "无法读取检测记录")
		return
	}
	if req.SummaryOnly {
		summaries := make(map[int64][]service.PoolMathSample, len(result))
		for id, records := range result {
			samples := make([]service.PoolMathSample, len(records))
			for i := range records {
				samples[i] = records[i].PoolMathSample
			}
			summaries[id] = samples
		}
		if req.IncludeWindow {
			settings, err := h.poolMath.Store.Settings(c.Request.Context())
			if err != nil {
				response.Error(c, 503, "无法读取检测周期")
				return
			}
			response.Success(c, gin.H{"history": summaries, "poll_minutes": settings.PollMinutes, "server_time": time.Now().UTC()})
			return
		}
		response.Success(c, summaries)
		return
	}
	response.Success(c, result)
}
