package validator

import (
	"errors"
	"github.com/gin-gonic/gin/binding"
	playground "github.com/go-playground/validator/v10"
	"regexp"
	"strings"
)

var (
	modIDPattern      = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
	phonePattern      = regexp.MustCompile(`^1[3-9][0-9]{9}$`)
	linuxUserPattern  = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	singleLinePattern = regexp.MustCompile(`^[^\p{Cc}]*$`)
)

// Register 注册请求字段的自定义校验规则。
func Register() error {
	engine, ok := binding.Validator.Engine().(*playground.Validate)
	if !ok {
		return errors.New("参数校验引擎类型不匹配")
	}
	if err := engine.RegisterValidation("cnphone", func(fl playground.FieldLevel) bool {
		return phonePattern.MatchString(fl.Field().String())
	}); err != nil {
		return err
	}
	if err := engine.RegisterValidation("linuxuser", func(fl playground.FieldLevel) bool {
		return linuxUserPattern.MatchString(fl.Field().String())
	}); err != nil {
		return err
	}
	if err := engine.RegisterValidation("notblank", func(fl playground.FieldLevel) bool {
		return strings.TrimSpace(fl.Field().String()) != ""
	}); err != nil {
		return err
	}
	if err := engine.RegisterValidation("modid", func(fl playground.FieldLevel) bool {
		return modIDPattern.MatchString(fl.Field().String())
	}); err != nil {
		return err
	}
	return engine.RegisterValidation("singleline", func(fl playground.FieldLevel) bool {
		return singleLinePattern.MatchString(fl.Field().String())
	})
}
