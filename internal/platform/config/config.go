package config

import (
	"errors"
	"fmt"
	"net/netip"
	"time"
)

type Lookup func(string) (string, bool)

type Config struct {
	Store             string
	MySQLDSN          string
	Addr              string
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	DrainDelay        time.Duration
	ShutdownTimeout   time.Duration
}

func duration(
	lookup Lookup,
	name string,
	fallback time.Duration,
) (time.Duration, error) {

	// 1. 读取环境变量
	raw, ok := lookup(name)

	// 2. 不存在则使用默认值
	if !ok {
		return fallback, nil
	}

	// 3. 将字符串转换为时间
	d, err := time.ParseDuration(raw)

	// 4. 检查格式及负数
	if err != nil || d < 0 {

		return 0, fmt.Errorf(
			"%s must be a non-negative duration such as 500ms or 5s",
			name,
		)
	}

	// 5. 只有缓冲期允许为零
	if d == 0 && name != "KNOWFLOW_DRAIN_DELAY" {

		return 0, fmt.Errorf(
			"%s must be greater than zero",
			name,
		)
	}

	return d, nil
}

func Load(
	lookup Lookup,
) (Config, error) {

	var cfg Config

	// 1. 读取监听地址
	addr, ok := lookup(
		"KNOWFLOW_HTTP_ADDR",
	)

	if !ok {
		addr = "127.0.0.1:8080"
	}

	// 2. 校验监听地址
	ap, err := netip.ParseAddrPort(addr)

	if err != nil || ap.Port() == 0 {

		return Config{}, errors.New(
			"KNOWFLOW_HTTP_ADDR must be an IP address and port 1-65535",
		)
	}

	cfg.Addr = ap.String()

	// 3. 读取请求头超时
	cfg.ReadHeaderTimeout, err = duration(
		lookup,
		"KNOWFLOW_READ_HEADER_TIMEOUT",
		3*time.Second,
	)

	if err != nil {
		return Config{}, err
	}

	// 4. 读取完整请求超时
	cfg.ReadTimeout, err = duration(
		lookup,
		"KNOWFLOW_READ_TIMEOUT",
		5*time.Second,
	)

	if err != nil {
		return Config{}, err
	}

	// 5. 写入超时
	cfg.WriteTimeout, err = duration(
		lookup,
		"KNOWFLOW_WRITE_TIMEOUT",
		5*time.Second,
	)

	if err != nil {
		return Config{}, err
	}

	// 6. 空闲连接超时
	cfg.IdleTimeout, err = duration(
		lookup,
		"KNOWFLOW_IDLE_TIMEOUT",
		60*time.Second,
	)

	if err != nil {
		return Config{}, err
	}

	// 7. 停机缓冲时间
	cfg.DrainDelay, err = duration(
		lookup,
		"KNOWFLOW_DRAIN_DELAY",
		0,
	)

	if err != nil {
		return Config{}, err
	}

	// 8. 优雅关闭超时
	cfg.ShutdownTimeout, err = duration(
		lookup,
		"KNOWFLOW_SHUTDOWN_TIMEOUT",
		10*time.Second,
	)

	if err != nil {
		return Config{}, err
	}

	// 9. 配置之间的关联校验
	if cfg.ReadHeaderTimeout > cfg.ReadTimeout {

		return Config{}, errors.New(
			"KNOWFLOW_READ_HEADER_TIMEOUT must not exceed KNOWFLOW_READ_TIMEOUT",
		)
	}

	cfg.Store, ok = lookup("KNOWFLOW_STORE")
	if !ok {
		cfg.Store = "mysql"
	}
	switch cfg.Store {
	case "mysql":
		cfg.MySQLDSN, _ = lookup("KNOWFLOW_MYSQL_DSN")
	case "memory":
	default:
		return Config{}, errors.New("KNOWFLOW_STORE must be mysql or memory")
	}
	return cfg, nil
}
