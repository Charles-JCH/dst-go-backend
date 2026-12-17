package captcha

import (
	"context"
	"game-panel/internal/apperr"
	"game-panel/internal/model/response"
	"game-panel/internal/platform/captcha"
)

type Service interface {
	GenerateCaptcha(ctx context.Context) (*response.GetCaptchaResp, error)
	Verify(ctx context.Context, id string, answer string, isClear bool) (bool, error)
}

type service struct {
	captcha captcha.Captcha
}

func NewService(cp captcha.Captcha) Service {
	return &service{captcha: cp}
}

// GenerateCaptcha 生成图形验证码并组装图片响应。
func (s *service) GenerateCaptcha(ctx context.Context) (*response.GetCaptchaResp, error) {
	id, b64s, err := s.captcha.Generate()
	if err != nil {
		return nil, apperr.Internal(ctx, "图形验证码生成失败", err)
	}
	return &response.GetCaptchaResp{
		CaptchaID:  id,
		CaptchaImg: b64s,
	}, nil
}

// Verify 校验图形验证码并按需销毁。
func (s *service) Verify(ctx context.Context, id string, answer string, isClear bool) (bool, error) {
	return s.captcha.Verify(ctx, id, answer, isClear)
}
