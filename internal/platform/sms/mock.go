package sms

import "context"

type mockSMSClient struct{}

func NewMockSMSClient() Client {
	return &mockSMSClient{}
}

// SendSMS 模拟发送短信，仅返回上下文错误。
func (c *mockSMSClient) SendSMS(ctx context.Context, _, _ string) error {
	return ctx.Err()
}
