package auth

import (
	"game-panel/internal/handler"
	"game-panel/internal/model/request"
	"game-panel/internal/result"
	"game-panel/internal/service/auth"
	"github.com/gin-gonic/gin"
	"net/http"
	"time"
)

const (
	RefreshTokenCookieName = "refresh_token"
	RefreshTokenCookiePath = "/api/v1/auth"
)

type Handler struct {
	authService    auth.Service
	refreshExpire  time.Duration
	isCookieSecure bool
}

func NewHandler(authService auth.Service, refreshExpire time.Duration, isCookieSecure bool) *Handler {
	return &Handler{
		authService:    authService,
		refreshExpire:  refreshExpire,
		isCookieSecure: isCookieSecure,
	}
}

// GetCaptcha 获取图形验证码及其标识。
func (h *Handler) GetCaptcha(c *gin.Context) {
	resp, err := h.authService.GenerateCaptcha(c.Request.Context())
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// SendSMSCode 提交短信验证码发送请求。
func (h *Handler) SendSMSCode(c *gin.Context) {
	var req request.SendSMSCodeReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}
	if err := h.authService.SendSMSCode(c.Request.Context(), c.ClientIP(), &req); err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, nil)
}

// Register 注册用户并写入刷新凭证。
func (h *Handler) Register(c *gin.Context) {
	var req request.RegisterReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}
	resp, refreshToken, err := h.authService.Register(c.Request.Context(), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	h.setRefreshTokenCookie(c, refreshToken)
	result.Success(c, resp)
}

// Login 使用手机号和密码登录。
func (h *Handler) Login(c *gin.Context) {
	var req request.LoginReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}
	resp, refreshToken, err := h.authService.Login(c.Request.Context(), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	h.setRefreshTokenCookie(c, refreshToken)
	result.Success(c, resp)
}

// LoginBySMS 使用短信验证码登录。
func (h *Handler) LoginBySMS(c *gin.Context) {
	var req request.LoginBySMSReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}
	resp, refreshToken, err := h.authService.LoginBySMS(c.Request.Context(), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	h.setRefreshTokenCookie(c, refreshToken)
	result.Success(c, resp)
}

// RefreshToken 刷新访问令牌并更新刷新凭证 Cookie。
func (h *Handler) RefreshToken(c *gin.Context) {
	refreshToken, err := c.Cookie(RefreshTokenCookieName)
	if err != nil || refreshToken == "" {
		result.FailWithMsg(c, 401, "刷新凭证缺失")
		return
	}
	resp, newRefreshToken, err := h.authService.RefreshToken(c.Request.Context(), refreshToken)
	if err != nil {
		result.Fail(c, err)
		return
	}
	h.setRefreshTokenCookie(c, newRefreshToken)
	result.Success(c, resp)
}

// Logout 注销登录凭证并清除刷新 Cookie。
func (h *Handler) Logout(c *gin.Context) {
	accessToken, ok := handler.BearerToken(c)
	if !ok {
		result.FailWithMsg(c, 400, "登录凭证缺失或格式错误")
		return
	}
	refreshToken, err := c.Cookie(RefreshTokenCookieName)
	if err != nil {
		refreshToken = ""
	}
	if err = h.authService.Logout(c.Request.Context(), accessToken, refreshToken); err != nil {
		result.Fail(c, err)
		return
	}
	h.clearRefreshTokenCookie(c)
	result.Success(c, nil)
}

// VerifyResetCode 校验短信验证码并返回密码重置凭证。
func (h *Handler) VerifyResetCode(c *gin.Context) {
	var req request.VerifyResetCodeReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}
	resp, err := h.authService.VerifyResetCode(c.Request.Context(), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// ResetPassword 使用重置凭证设置新密码。
func (h *Handler) ResetPassword(c *gin.Context) {
	var req request.ResetPasswordReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}
	if err := h.authService.ResetPassword(c.Request.Context(), &req); err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, nil)
}

// GetProfile 返回当前登录用户的资料。
func (h *Handler) GetProfile(c *gin.Context) {
	result.Success(c, c.MustGet(handler.UserKey))
}

// IssueWSTicket 签发浏览器 WebSocket 的一次性连接票据。
func (h *Handler) IssueWSTicket(c *gin.Context) {
	resp, err := h.authService.IssueWSTicket(c.Request.Context(), handler.UserID(c))
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// setRefreshTokenCookie 将刷新凭证写入 HttpOnly Cookie。
func (h *Handler) setRefreshTokenCookie(c *gin.Context, refreshToken string) {
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(
		RefreshTokenCookieName,
		refreshToken,
		int(h.refreshExpire/time.Second),
		RefreshTokenCookiePath,
		"",
		h.isCookieSecure,
		true,
	)
}

// clearRefreshTokenCookie 使刷新凭证 Cookie 立即过期。
func (h *Handler) clearRefreshTokenCookie(c *gin.Context) {
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(
		RefreshTokenCookieName,
		"",
		-1,
		RefreshTokenCookiePath,
		"",
		h.isCookieSecure,
		true,
	)
}
