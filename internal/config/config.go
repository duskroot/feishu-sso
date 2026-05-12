package config

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Server ServerConfig
	Feishu FeishuConfig
	JWT    JWTConfig
}

type ServerConfig struct {
	Addr              string
	RedirectWhitelist []string
	CookieDomain      string
	CookieSecure      bool
	CookieSameSite    string
}

type FeishuConfig struct {
	AppID        string
	AppSecret    string
	RedirectURI  string
	AuthorizeURL string
	TokenURL     string
	UserInfoURL  string
}

type JWTConfig struct {
	Secret      string
	Expire      int64
	RenewWindow int64
	Issuer      string
	Audience    string
}

func Load() (Config, error) {
	envFile := flag.String("env-file", ".env", "path to env file")
	flag.Parse()
	if *envFile != "" {
		_ = godotenv.Load(*envFile)
	}

	cfg := defaults()
	applyEnv(&cfg)
	return cfg, validate(cfg)
}

func defaults() Config {
	return Config{
		Server: ServerConfig{
			Addr:              ":8080",
			RedirectWhitelist: []string{"http://localhost:5173"},
			CookieSameSite:    "Lax",
		},
		Feishu: FeishuConfig{
			AuthorizeURL: "https://accounts.feishu.cn/open-apis/authen/v1/authorize",
			TokenURL:     "https://open.feishu.cn/open-apis/authen/v2/oauth/token",
			UserInfoURL:  "https://open.feishu.cn/open-apis/authen/v1/user_info",
		},
		JWT: JWTConfig{
			Expire:      86400,
			RenewWindow: 600,
			Issuer:      "enterprise-sso",
			Audience:    "internal-services",
		},
	}
}

func applyEnv(cfg *Config) {
	cfg.Server.RedirectWhitelist = envStringSlice("SERVER_REDIRECT_URI_WHITELIST", cfg.Server.RedirectWhitelist)
	cfg.Server.CookieDomain = envString("COOKIE_DOMAIN", cfg.Server.CookieDomain)
	cfg.Server.CookieSecure = envBool("COOKIE_SECURE", cfg.Server.CookieSecure)
	cfg.Server.CookieSameSite = envString("COOKIE_SAME_SITE", cfg.Server.CookieSameSite)
	cfg.Feishu.AppID = envString("FEISHU_APP_ID", cfg.Feishu.AppID)
	cfg.Feishu.AppSecret = envString("FEISHU_APP_SECRET", cfg.Feishu.AppSecret)
	cfg.Feishu.RedirectURI = envString("FEISHU_REDIRECT_URI", cfg.Feishu.RedirectURI)
	cfg.Feishu.AuthorizeURL = envString("FEISHU_AUTHORIZE_URL", cfg.Feishu.AuthorizeURL)
	cfg.Feishu.TokenURL = envString("FEISHU_TOKEN_URL", cfg.Feishu.TokenURL)
	cfg.Feishu.UserInfoURL = envString("FEISHU_USER_INFO_URL", cfg.Feishu.UserInfoURL)
	cfg.JWT.Secret = envString("JWT_SECRET", cfg.JWT.Secret)
	cfg.JWT.Expire = envInt64("JWT_EXPIRE", cfg.JWT.Expire)
	cfg.JWT.RenewWindow = envInt64("JWT_RENEW_WINDOW", cfg.JWT.RenewWindow)
	cfg.JWT.Issuer = envString("JWT_ISSUER", cfg.JWT.Issuer)
	cfg.JWT.Audience = envString("JWT_AUDIENCE", cfg.JWT.Audience)
}

func validate(cfg Config) error {
	if cfg.Feishu.AppID == "" || cfg.Feishu.AppID == "你的飞书AppID" {
		return fmt.Errorf("feishu.app-id is required")
	}
	if cfg.Feishu.AppSecret == "" || cfg.Feishu.AppSecret == "你的AppSecret" {
		return fmt.Errorf("feishu.app-secret is required")
	}
	if cfg.Feishu.RedirectURI == "" {
		return fmt.Errorf("feishu.redirect-uri is required")
	}
	if cfg.JWT.Secret == "" || cfg.JWT.Secret == "你的JWT密钥(越长越安全)" {
		return fmt.Errorf("jwt.secret is required")
	}
	if cfg.JWT.Expire <= 0 {
		return fmt.Errorf("jwt.expire must be greater than 0")
	}
	if len(cfg.Server.RedirectWhitelist) == 0 {
		return fmt.Errorf("server.redirect-uri-whitelist is required")
	}
	return nil
}

func envString(name string, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func envBool(name string, fallback bool) bool {
	if value := os.Getenv(name); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err == nil {
			return parsed
		}
	}
	return fallback
}

func envInt64(name string, fallback int64) int64 {
	if value := os.Getenv(name); value != "" {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err == nil {
			return parsed
		}
	}
	return fallback
}

func envStringSlice(name string, fallback []string) []string {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parts := strings.Split(value, ",")
	items := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item != "" {
			items = append(items, item)
		}
	}
	return items
}
