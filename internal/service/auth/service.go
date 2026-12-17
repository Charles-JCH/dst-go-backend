package auth

import (
	"context"
	"errors"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/model/request"
	"game-panel/internal/model/response"
	"game-panel/internal/platform/crypto"
	"game-panel/internal/platform/jwt"
	"game-panel/internal/repository"
	"game-panel/internal/repository/cache"
	userrepo "game-panel/internal/repository/user"
	"game-panel/internal/service/captcha"
	"game-panel/internal/service/sms"
	"github.com/google/uuid"
	"log/slog"
	"time"
)

type Service interface {
	Authenticate(ctx context.Context, accessToken string) (*response.UserResp, error)
	GenerateCaptcha(ctx context.Context) (*response.GetCaptchaResp, error)
	SendSMSCode(ctx context.Context, clientIP string, req *request.SendSMSCodeReq) error
	Register(ctx context.Context, req *request.RegisterReq) (*response.LoginResp, string, error)
	Login(ctx context.Context, req *request.LoginReq) (*response.LoginResp, string, error)
	LoginBySMS(ctx context.Context, req *request.LoginBySMSReq) (*response.LoginResp, string, error)
	RefreshToken(ctx context.Context, refreshToken string) (*response.RefreshTokenResp, string, error)
	Logout(ctx context.Context, accessToken string, refreshToken string) error
	VerifyResetCode(ctx context.Context, req *request.VerifyResetCodeReq) (*response.ResetTokenResp, error)
	ResetPassword(ctx context.Context, req *request.ResetPasswordReq) error
	IssueWSTicket(ctx context.Context, userID uint64) (*response.WSTicketResp, error)
	ConsumeWSTicket(ctx context.Context, ticket string) (uint64, error)
}

type service struct {
	captchaService captcha.Service
	smsService     sms.Service
	jwtManager     jwt.TokenManager
	authCache      cache.AuthCache
	userRepo       userrepo.Repository
	hasher         crypto.PasswordHasher
}

func NewService(
	captchaService captcha.Service,
	smsService sms.Service,
	jwtManager jwt.TokenManager,
	authCache cache.AuthCache,
	userRepo userrepo.Repository,
	hasher crypto.PasswordHasher,
) Service {
	return &service{
		captchaService: captchaService,
		smsService:     smsService,
		jwtManager:     jwtManager,
		authCache:      authCache,
		userRepo:       userRepo,
		hasher:         hasher,
	}
}

// Authenticate 校验访问令牌、黑名单、账号状态和令牌版本。
func (s *service) Authenticate(ctx context.Context, accessToken string) (*response.UserResp, error) {
	claims, err := s.jwtManager.ParseToken(accessToken, false)
	if err != nil {
		return nil, apperr.Unauthorized("登录凭证无效或已过期")
	}

	isBlacklisted, err := s.authCache.IsTokenInBlacklist(ctx, claims.ID)
	if err != nil {
		return nil, apperr.InternalWithLog(ctx, "登录凭证黑名单查询失败", "身份认证服务不可用", err)
	}
	if isBlacklisted {
		return nil, apperr.Unauthorized("登录凭证已注销")
	}

	user, err := s.userRepo.GetByID(ctx, claims.UserID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.Unauthorized("登录状态已失效")
	}
	if err != nil {
		return nil, apperr.InternalWithLog(ctx, "用户查询失败", "身份认证服务不可用", err, "userID", claims.UserID)
	}
	if user.Status != 1 || user.TokenVersion != claims.TokenVersion {
		return nil, apperr.Unauthorized("登录状态已失效")
	}

	return response.ToUserResp(user), nil
}

// GenerateCaptcha 生成图形验证码。
func (s *service) GenerateCaptcha(ctx context.Context) (*response.GetCaptchaResp, error) {
	return s.captchaService.GenerateCaptcha(ctx)
}

// SendSMSCode 按业务场景发送短信验证码。
func (s *service) SendSMSCode(ctx context.Context, clientIP string, req *request.SendSMSCodeReq) error {
	return s.smsService.SendCode(ctx, clientIP, req)
}

// Register 验证手机号归属后检查注册状态，创建账号并签发登录凭证。
func (s *service) Register(ctx context.Context, req *request.RegisterReq) (*response.LoginResp, string, error) {
	_, err := s.userRepo.GetByUsername(ctx, req.Username)
	if err == nil {
		return nil, "", apperr.Conflict("用户名已注册")
	}
	if !errors.Is(err, repository.ErrNotFound) {
		return nil, "", apperr.InternalWithLog(ctx, "用户名查询失败", "注册失败", err)
	}

	isValid, err := s.smsService.VerifyCode(ctx, request.SMSSceneRegister, req.Phone, req.SMSCode)
	if err != nil {
		return nil, "", err
	}
	if !isValid {
		return nil, "", apperr.BadRequest("短信验证码错误或已过期")
	}

	_, err = s.userRepo.GetByPhone(ctx, req.Phone)
	if err == nil {
		return nil, "", apperr.Conflict("手机号已注册")
	}
	if !errors.Is(err, repository.ErrNotFound) {
		return nil, "", apperr.InternalWithLog(ctx, "手机号查询失败", "注册失败", err)
	}

	hashedPassword, err := s.hasher.HashPassword(req.Password)
	if err != nil {
		return nil, "", apperr.InternalWithLog(ctx, "密码哈希失败", "注册失败", err)
	}
	newUser := &entity.User{
		Username:     req.Username,
		Password:     hashedPassword,
		Phone:        req.Phone,
		Role:         "user",
		Status:       1,
		TokenVersion: 1,
	}

	if err := s.userRepo.Create(ctx, newUser); err != nil {
		if errors.Is(err, repository.ErrDuplicate) {
			return nil, "", apperr.Conflict("用户名或手机号已注册")
		}
		return nil, "", apperr.InternalWithLog(ctx, "用户创建失败", "注册失败", err)
	}

	return s.issueLogin(ctx, newUser)
}

// Login 校验图形验证码和登录密码，统一提示手机号或密码错误。
func (s *service) Login(ctx context.Context, req *request.LoginReq) (*response.LoginResp, string, error) {
	isValid, err := s.captchaService.Verify(ctx, req.CaptchaID, req.CaptchaCode, true)
	if err != nil {
		slog.ErrorContext(ctx, "图形验证码读取失败", "error", err)
		return nil, "", apperr.Unavailable("图形验证码服务不可用")
	}
	if !isValid {
		return nil, "", apperr.BadRequest("图形验证码错误或已过期")
	}

	user, err := s.userRepo.GetByPhone(ctx, req.Phone)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return nil, "", apperr.InternalWithLog(ctx, "用户查询失败", "登录失败", err, "phone", req.Phone)
	}

	if err != nil || !s.hasher.ComparePassword(user.Password, req.Password) {
		return nil, "", apperr.Unauthorized("手机号或密码错误")
	}

	if user.Status != 1 {
		return nil, "", apperr.Forbidden("账号已禁用")
	}

	return s.issueLogin(ctx, user)
}

// LoginBySMS 校验短信验证码和账号状态后签发登录凭证。
func (s *service) LoginBySMS(ctx context.Context, req *request.LoginBySMSReq) (*response.LoginResp, string, error) {
	isValid, err := s.smsService.VerifyCode(ctx, request.SMSSceneLogin, req.Phone, req.SMSCode)
	if err != nil {
		return nil, "", err
	}
	if !isValid {
		return nil, "", apperr.BadRequest("短信验证码错误或已过期")
	}

	user, err := s.userRepo.GetByPhone(ctx, req.Phone)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, "", apperr.NotFound("手机号未注册")
	}
	if err != nil {
		return nil, "", apperr.InternalWithLog(ctx, "用户查询失败", "登录失败", err, "phone", req.Phone)
	}

	if user.Status != 1 {
		return nil, "", apperr.Forbidden("账号已禁用")
	}

	return s.issueLogin(ctx, user)
}

// RefreshToken 轮换登录凭证，原子消费旧刷新令牌以防重用。
func (s *service) RefreshToken(ctx context.Context, refreshToken string) (*response.RefreshTokenResp, string, error) {
	claims, err := s.jwtManager.ParseToken(refreshToken, true)
	if err != nil {
		return nil, "", apperr.Unauthorized("刷新凭证无效或已过期")
	}
	if claims.ExpiresAt == nil {
		return nil, "", apperr.Unauthorized("刷新凭证无效")
	}

	user, err := s.userRepo.GetByID(ctx, claims.UserID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, "", apperr.Unauthorized("用户不存在")
	}
	if err != nil {
		return nil, "", apperr.InternalWithLog(ctx, "用户查询失败", "身份认证服务不可用", err, "userID", claims.UserID)
	}
	if claims.TokenVersion != user.TokenVersion {
		return nil, "", apperr.Unauthorized("登录状态已失效")
	}

	if user.Status != 1 {
		return nil, "", apperr.Forbidden("账号已禁用")
	}

	remainingTTL := time.Until(claims.ExpiresAt.Time)
	if remainingTTL <= 0 {
		return nil, "", apperr.Unauthorized("刷新凭证已过期")
	}

	newAccessToken, newRefreshToken, err := s.issueTokens(ctx, user)
	if err != nil {
		return nil, "", err
	}

	isConsumed, err := s.authCache.ConsumeRefreshToken(ctx, claims.ID, remainingTTL)
	if err != nil {
		return nil, "", apperr.InternalWithLog(ctx, "刷新凭证消费失败", "身份认证服务不可用", err, "userID", user.ID)
	}
	if !isConsumed {
		return nil, "", apperr.Conflict("刷新凭证已使用")
	}
	return &response.RefreshTokenResp{AccessToken: newAccessToken}, newRefreshToken, nil
}

// Logout 依次注销刷新令牌和访问令牌。
func (s *service) Logout(ctx context.Context, accessToken string, refreshToken string) error {
	if err := s.revokeToken(ctx, refreshToken, true); err != nil {
		slog.ErrorContext(ctx, "刷新凭证注销失败", "error", err)
		return apperr.Unavailable("退出登录失败")
	}
	if err := s.revokeToken(ctx, accessToken, false); err != nil {
		slog.ErrorContext(ctx, "访问凭证注销失败", "error", err)
		return apperr.Unavailable("退出登录失败")
	}
	return nil
}

// VerifyResetCode 校验重置短信验证码，签发绑定当前令牌版本的重置凭证。
func (s *service) VerifyResetCode(ctx context.Context, req *request.VerifyResetCodeReq) (*response.ResetTokenResp, error) {
	isValid, err := s.smsService.VerifyCode(ctx, request.SMSSceneReset, req.Phone, req.SMSCode)
	if err != nil {
		return nil, err
	}
	if !isValid {
		return nil, apperr.BadRequest("短信验证码错误或已过期")
	}

	user, err := s.userRepo.GetByPhone(ctx, req.Phone)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("手机号未注册")
	}
	if err != nil {
		return nil, apperr.InternalWithLog(ctx, "用户查询失败", "密码重置服务不可用", err, "phone", req.Phone)
	}

	resetToken := uuid.NewString()
	if err := s.authCache.SetResetToken(ctx, resetToken, user.ID, user.TokenVersion, 10*time.Minute); err != nil {
		return nil, apperr.InternalWithLog(ctx, "密码重置凭证保存失败", "密码重置服务不可用", err, "userID", user.ID)
	}

	return &response.ResetTokenResp{ResetToken: resetToken}, nil
}

// ResetPassword 按令牌版本重置密码，使旧登录凭证和重置凭证失效。
func (s *service) ResetPassword(ctx context.Context, req *request.ResetPasswordReq) error {
	data, err := s.authCache.GetResetToken(ctx, req.ResetToken)
	if errors.Is(err, repository.ErrNotFound) {
		return apperr.BadRequest("密码重置凭证无效或已过期")
	}
	if err != nil {
		return apperr.InternalWithLog(ctx, "密码重置凭证读取失败", "密码重置服务不可用", err)
	}

	hashedPassword, err := s.hasher.HashPassword(req.NewPassword)
	if err != nil {
		return apperr.InternalWithLog(ctx, "密码哈希失败", "密码重置失败", err, "userID", data.UserID)
	}

	if err := s.userRepo.UpdatePassword(ctx, data.UserID, hashedPassword, data.TokenVersion); err != nil {
		if errors.Is(err, userrepo.ErrTokenVersionConflict) {
			return apperr.BadRequest("密码重置凭证已失效，请重新验证短信")
		}
		if errors.Is(err, repository.ErrNotFound) {
			return apperr.NotFound("用户不存在")
		}
		return apperr.InternalWithLog(ctx, "用户密码更新失败", "密码重置失败", err, "userID", data.UserID)
	}

	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()

	if err := s.authCache.DelResetToken(cleanupCtx, req.ResetToken); err != nil {
		slog.ErrorContext(ctx, "密码重置凭证清理失败", "userID", data.UserID, "error", err)
	}
	return nil
}

// IssueWSTicket 为浏览器签发短期有效的一次性 WebSocket 票据。
func (s *service) IssueWSTicket(ctx context.Context, userID uint64) (*response.WSTicketResp, error) {
	ticket := uuid.NewString()
	if err := s.authCache.SetWSTicket(ctx, ticket, userID, 30*time.Second); err != nil {
		return nil, apperr.InternalWithLog(ctx, "实时连接凭证保存失败", "实时连接服务不可用", err, "userID", userID)
	}
	return &response.WSTicketResp{Ticket: ticket}, nil
}

// ConsumeWSTicket 消费一次性连接票据并返回用户 ID。
func (s *service) ConsumeWSTicket(ctx context.Context, ticket string) (uint64, error) {
	userID, err := s.authCache.ConsumeWSTicket(ctx, ticket)
	if errors.Is(err, repository.ErrNotFound) {
		return 0, apperr.Unauthorized("实时连接凭证无效或已过期")
	}
	if err != nil {
		return 0, apperr.InternalWithLog(ctx, "实时连接凭证读取失败", "实时连接服务不可用", err)
	}
	return userID, nil
}

// issueLogin 组装登录响应并单独返回刷新令牌。
func (s *service) issueLogin(ctx context.Context, user *entity.User) (*response.LoginResp, string, error) {
	accessToken, refreshToken, err := s.issueTokens(ctx, user)
	if err != nil {
		return nil, "", err
	}
	return &response.LoginResp{AccessToken: accessToken, UserID: user.ID, Username: user.Username, Role: user.Role}, refreshToken, nil
}

// issueTokens 为当前用户签发访问令牌和刷新令牌。
func (s *service) issueTokens(ctx context.Context, user *entity.User) (accessToken, refreshToken string, err error) {
	accessToken, err = s.jwtManager.GenerateAccessToken(user.ID, user.Username, user.Role, user.TokenVersion)
	if err != nil {
		return "", "", apperr.InternalWithLog(ctx, "accessToken 签发失败", "身份认证服务不可用", err)
	}
	refreshToken, err = s.jwtManager.GenerateRefreshToken(user.ID, user.Username, user.Role, user.TokenVersion)
	if err != nil {
		return "", "", apperr.InternalWithLog(ctx, "refreshToken 签发失败", "身份认证服务不可用", err)
	}
	return accessToken, refreshToken, nil
}

// revokeToken 将仍有效的令牌加入黑名单，已过期的令牌直接跳过。
func (s *service) revokeToken(ctx context.Context, token string, isRefresh bool) error {
	if token == "" {
		return nil
	}
	claims, err := s.jwtManager.ParseToken(token, isRefresh)
	if err != nil {
		return nil
	}
	if claims.ExpiresAt == nil {
		return nil
	}
	remainingTTL := time.Until(claims.ExpiresAt.Time)
	if remainingTTL <= 0 {
		return nil
	}
	return s.authCache.AddTokenToBlacklist(ctx, claims.ID, remainingTTL)
}
