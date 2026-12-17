package sms

import (
	"context"
	"encoding/json"
	"fmt"
	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/utils"
	dysmsapi "github.com/alibabacloud-go/dysmsapi-20170525/v5/client"
	"github.com/alibabacloud-go/tea/dara"
)

type Config struct {
	AccessKeyID     string
	AccessKeySecret string
	SignName        string
	TemplateCode    string
}

type aliyunClient struct {
	client       *dysmsapi.Client
	signName     string
	templateCode string
}

func NewAliyunSMSClient(cfg Config) (Client, error) {
	client, err := dysmsapi.NewClient(&openapi.Config{
		AccessKeyId:     dara.String(cfg.AccessKeyID),
		AccessKeySecret: dara.String(cfg.AccessKeySecret),
		Endpoint:        dara.String("dysmsapi.aliyuncs.com"),
		RegionId:        dara.String("cn-hangzhou"),
	})
	if err != nil {
		return nil, fmt.Errorf("阿里云短信客户端创建失败: %w", err)
	}

	return &aliyunClient{
		client:       client,
		signName:     cfg.SignName,
		templateCode: cfg.TemplateCode,
	}, nil
}

// SendSMS 通过阿里云发送验证码，禁用自动重试以免重复发送。
func (c *aliyunClient) SendSMS(ctx context.Context, phone string, code string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	templateParam, err := json.Marshal(map[string]string{"code": code})
	if err != nil {
		return fmt.Errorf("短信模板参数序列化失败: %w", err)
	}

	request := &dysmsapi.SendSmsRequest{
		PhoneNumbers:  dara.String(phone),
		SignName:      dara.String(c.signName),
		TemplateCode:  dara.String(c.templateCode),
		TemplateParam: dara.String(string(templateParam)),
	}

	runtime := &dara.RuntimeOptions{
		ConnectTimeout: dara.Int(3000),
		ReadTimeout:    dara.Int(5000),

		Autoretry: dara.Bool(false),
	}

	response, err := c.client.SendSmsWithOptions(request, runtime)
	if err != nil {
		return fmt.Errorf("阿里云短信接口调用失败: %w", err)
	}

	if response == nil || response.Body == nil {
		return fmt.Errorf("阿里云短信响应为空")
	}

	body := response.Body
	if dara.StringValue(body.Code) != "OK" {
		return fmt.Errorf(
			"阿里云短信提交失败 code=%s message=%q requestID=%s",
			dara.StringValue(body.Code),
			dara.StringValue(body.Message),
			dara.StringValue(body.RequestId),
		)
	}
	return nil
}
