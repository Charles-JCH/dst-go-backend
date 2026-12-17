package agentclient

import (
	"fmt"
	"github.com/spf13/viper"
	"strings"
	"time"
)

type Config struct {
	Server   ServerConfig   `mapstructure:"server"`
	Executor ExecutorConfig `mapstructure:"executor"`
	Identity IdentityConfig `mapstructure:"identity"`
	Service  ServiceConfig  `mapstructure:"service"`
	SysInfo  SysInfoConfig  `mapstructure:"sysinfo"`
}

type ServerConfig struct {
	WSURL             string        `mapstructure:"ws_url"`
	HeartbeatInterval time.Duration `mapstructure:"heartbeat_interval"`
	ConnectTimeout    time.Duration `mapstructure:"connect_timeout"`
	ReconnectInterval time.Duration `mapstructure:"reconnect_interval"`
}

type ExecutorConfig struct {
	ScriptPath  string        `mapstructure:"script_path"`
	ExecTimeout time.Duration `mapstructure:"exec_timeout"`
	GameUser    string        `mapstructure:"game_user"`
	ClusterRoot string        `mapstructure:"cluster_root"`
	ModsDir     string        `mapstructure:"mods_dir"`
}

type IdentityConfig struct {
	Path string `mapstructure:"path"`
}

type ServiceConfig struct {
	Name       string `mapstructure:"name"`
	UnitPath   string `mapstructure:"unit_path"`
	InstallDir string `mapstructure:"install_dir"`
}

type SysInfoConfig struct {
	DiskPath string `mapstructure:"disk_path"`
}

// Load 加载 Agent 配置，允许环境变量覆盖默认值。
func Load(configPath string) (*Config, error) {
	v := viper.New()
	v.SetConfigFile(configPath)
	v.SetConfigType("yaml")

	v.SetEnvPrefix("APP")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	v.SetDefault("executor.game_user", "charles")
	v.SetDefault("executor.cluster_root", "/home/charles/.klei/DoNotStarveTogether")
	v.SetDefault("executor.mods_dir", "/home/charles/dst/mods")

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("配置文件读取失败: %w", err)
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("配置文件解析失败: %w", err)
	}

	return &cfg, nil
}
