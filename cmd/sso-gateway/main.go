package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net/url"
	"path"
	"strings"
	"time"

	"enterprise-sso-gateway/internal/auth"
	"enterprise-sso-gateway/internal/cache"
	"enterprise-sso-gateway/internal/config"
	"enterprise-sso-gateway/internal/feishu"
	"enterprise-sso-gateway/internal/model"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/utils"
	"github.com/cloudwego/hertz/pkg/protocol"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

//go:embed web/*
var embeddedWeb embed.FS

const (
	accessTokenCookie = "sso_token"
	stateTTL          = 10 * time.Minute
)

type signedStatePayload struct {
	Nonce       string `json:"nonce"`
	ExpiresAt   int64  `json:"exp"`
	RedirectURI string `json:"redirect_uri"`
}

type appState struct {
	cfg       config.Config
	feishu    *feishu.Client
	jwt       *auth.JWTService
	userCache *cache.UserCache
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	state := &appState{
		cfg:       cfg,
		feishu:    feishu.NewClient(cfg.Feishu),
		jwt:       auth.NewJWTService(cfg.JWT),
		userCache: cache.NewUserCache(30 * time.Minute),
	}

	h := server.Default(
		server.WithHostPorts(cfg.Server.Addr),
		server.WithHandleMethodNotAllowed(true),
	)
	h.Use(state.recoverErrors())
	h.GET("/healthz", state.healthz)
	h.GET("/sso/login", state.login)
	h.POST("/sso/login", state.login)
	h.GET("/sso/callback", state.callback)
	h.POST("/sso/v1/auth/Logout", state.requireAuth(state.logout))
	h.POST("/sso/v1/session/DescribeSession", state.requireAuth(state.session))
	h.POST("/sso/v1/session/VerifyToken", state.requireAuth(state.verify))
	h.POST("/sso/v1/session/DescribeHeaders", state.requireAuth(state.headers))
	h.GET("/sso/v1/session/DescribeHeaders", state.requireAuth(state.headers))
	h.GET("/", state.webFile)
	h.GET("/assets/*filepath", state.webFile)
	h.HEAD("/", state.webFile)
	h.HEAD("/assets/*filepath", state.webFile)
	h.NoRoute(state.notFound)
	h.NoMethod(state.methodNotAllowed)

	log.Printf("SSO gateway listening on %s", cfg.Server.Addr)
	h.Spin()
}

func (s *appState) healthz(_ context.Context, c *app.RequestContext) {
	c.JSON(consts.StatusOK, utils.H{"ok": true})
}

func (s *appState) recoverErrors() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		defer func() {
			if err := recover(); err != nil {
				log.Printf("panic: %v", err)
				s.renderError(c, consts.StatusInternalServerError, "服务暂时不可用", "请求处理时发生异常，请稍后再试。")
			}
		}()
		c.Next(ctx)
	}
}

func (s *appState) notFound(_ context.Context, c *app.RequestContext) {
	s.renderError(c, consts.StatusNotFound, "页面不存在", "你访问的地址不存在，或已经被移动。")
}

func (s *appState) methodNotAllowed(_ context.Context, c *app.RequestContext) {
	s.renderError(c, consts.StatusMethodNotAllowed, "请求方法不允许", "当前接口不支持这个请求方法。")
}

func (s *appState) webFile(_ context.Context, c *app.RequestContext) {
	requestPath := string(c.Path())
	filePath := "web/index.html"
	if strings.HasPrefix(requestPath, "/assets/") {
		filePath = "web" + path.Clean(requestPath)
	}

	body, err := fs.ReadFile(embeddedWeb, filePath)
	if err != nil {
		s.renderError(c, consts.StatusNotFound, "资源不存在", "请求的静态资源不存在。")
		return
	}

	contentType := mime.TypeByExtension(path.Ext(filePath))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	c.Response.Header.Set("Content-Type", contentType)
	if strings.HasPrefix(filePath, "web/assets/") {
		c.Response.Header.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	c.Data(consts.StatusOK, contentType, body)
}

func (s *appState) login(_ context.Context, c *app.RequestContext) {
	rawRedirectURI := c.Query("redirect_uri")
	if rawRedirectURI == "" {
		s.renderError(c, consts.StatusForbidden, "请从服务访问！", "请先打开企业内部服务，由服务自动跳转到 SSO 登录。")
		return
	}
	redirectURI, ok := s.sanitizeRedirectURI(rawRedirectURI)
	if !ok {
		s.renderError(c, consts.StatusBadRequest, "回跳地址无效", "登录请求缺少有效的服务回跳地址。")
		return
	}
	state, err := s.signState(redirectURI)
	if err != nil {
		s.renderError(c, consts.StatusInternalServerError, "登录状态生成失败", "服务暂时无法发起登录，请稍后重试。")
		return
	}
	redirect(c, s.feishu.AuthorizeURL(state))
}

func (s *appState) callback(ctx context.Context, c *app.RequestContext) {
	code := c.Query("code")
	redirectURI, err := s.verifyState(c.Query("state"))
	if code == "" || err != nil {
		s.renderError(c, consts.StatusBadRequest, "授权状态无效", "登录状态已过期或请求来源异常，请重新发起登录。")
		return
	}

	user, err := s.feishu.ExchangeCodeForUser(ctx, code)
	if err != nil {
		s.renderError(c, consts.StatusBadGateway, "飞书授权失败", "暂时无法从飞书获取用户信息，请稍后重试。")
		return
	}

	token, err := s.jwt.Sign(user)
	if err != nil {
		s.renderError(c, consts.StatusInternalServerError, "令牌签发失败", "服务暂时无法完成登录，请稍后重试。")
		return
	}

	s.userCache.Set(user)
	s.setCookie(c, accessTokenCookie, token, int(s.cfg.JWT.Expire))
	redirect(c, redirectURI)
}

func (s *appState) logout(_ context.Context, c *app.RequestContext, claims *auth.Claims) {
	if claims != nil {
		s.userCache.Delete(claims.UserID)
	}
	s.clearCookie(c, accessTokenCookie)
	c.JSON(consts.StatusOK, utils.H{"ok": true})
}

func (s *appState) session(_ context.Context, c *app.RequestContext, claims *auth.Claims) {
	if user, ok := s.userCache.Get(claims.UserID); ok {
		c.JSON(consts.StatusOK, utils.H{"user": user})
		return
	}
	c.JSON(consts.StatusOK, utils.H{"user": claims.UserClaims})
}

func (s *appState) verify(_ context.Context, c *app.RequestContext, claims *auth.Claims) {
	c.JSON(consts.StatusOK, utils.H{"user": claims.UserClaims})
}

func (s *appState) headers(_ context.Context, c *app.RequestContext, claims *auth.Claims) {
	setUserHeaders(c, claims.UserClaims)
	c.JSON(consts.StatusOK, utils.H{
		"user": claims.UserClaims,
		"headers": utils.H{
			"X-User-Id":   claims.UserID,
			"X-User-Name": claims.Name,
		},
	})
}

func (s *appState) requireAuth(next func(context.Context, *app.RequestContext, *auth.Claims)) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		tokenText := bearerToken(c)
		if tokenText == "" {
			tokenText = string(c.Cookie(accessTokenCookie))
		}
		if tokenText == "" {
			s.renderError(c, consts.StatusForbidden, "仅限企业内部使用", "请通过企业账号完成认证后继续访问。")
			return
		}

		claims, err := s.jwt.Verify(tokenText)
		if err != nil {
			s.renderError(c, consts.StatusForbidden, "仅限企业内部使用", "当前登录状态无效或已过期，请重新登录。")
			return
		}
		if s.jwt.ShouldRenew(claims) {
			renewed, err := s.jwt.SignClaims(claims.UserClaims)
			if err == nil {
				s.setCookie(c, accessTokenCookie, renewed, int(s.cfg.JWT.Expire))
				c.Response.Header.Set("X-SSO-Token-Renewed", "true")
			}
		}
		next(ctx, c, claims)
	}
}

func (s *appState) renderError(c *app.RequestContext, status int, title string, message string) {
	if wantsJSON(c) {
		c.JSON(status, utils.H{
			"error": utils.H{
				"code":    status,
				"message": message,
				"title":   title,
			},
		})
		return
	}

	c.Data(status, "text/html; charset=utf-8", []byte(errorHTML(status, title, message)))
}

func wantsJSON(c *app.RequestContext) bool {
	accept := string(c.GetHeader("Accept"))
	return strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html")
}

func errorHTML(status int, title string, message string) string {
	return fmt.Sprintf(`<!doctype html>
<html lang="zh-CN">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <title>%d - %s</title>
    <style>
      * { box-sizing: border-box; }
      html, body { height: 100%%; margin: 0; }
      body {
        display: grid;
        place-items: center;
        background: #f7f8fa;
        color: #202124;
        font-family: Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
      }
      main {
        width: min(420px, calc(100vw - 48px));
        text-align: center;
      }
      .code {
        font-size: 64px;
        line-height: 1;
        font-weight: 700;
        color: #3370ff;
      }
      h1 {
        margin: 18px 0 10px;
        font-size: 22px;
        line-height: 1.3;
      }
      p {
        margin: 0;
        color: #5f6368;
        font-size: 15px;
        line-height: 1.7;
      }
    </style>
  </head>
  <body>
    <main>
      <div class="code">%d</div>
      <h1>%s</h1>
      <p>%s</p>
    </main>
  </body>
</html>`, status, htmlEscape(title), status, htmlEscape(title), htmlEscape(message))
}

func htmlEscape(value string) string {
	value = strings.ReplaceAll(value, "&", "&amp;")
	value = strings.ReplaceAll(value, "<", "&lt;")
	value = strings.ReplaceAll(value, ">", "&gt;")
	value = strings.ReplaceAll(value, `"`, "&quot;")
	value = strings.ReplaceAll(value, "'", "&#39;")
	return value
}

func (s *appState) setCookie(c *app.RequestContext, name string, value string, maxAge int) {
	cookie := protocol.AcquireCookie()
	defer protocol.ReleaseCookie(cookie)
	cookie.SetKey(name)
	cookie.SetValue(value)
	cookie.SetHTTPOnly(true)
	cookie.SetPath("/")
	cookie.SetMaxAge(maxAge)
	if s.cfg.Server.CookieDomain != "" {
		cookie.SetDomain(s.cfg.Server.CookieDomain)
	}
	if s.cfg.Server.CookieSecure {
		cookie.SetSecure(true)
	}
	switch strings.ToLower(s.cfg.Server.CookieSameSite) {
	case "strict":
		cookie.SetSameSite(protocol.CookieSameSiteStrictMode)
	case "none":
		cookie.SetSameSite(protocol.CookieSameSiteNoneMode)
	default:
		cookie.SetSameSite(protocol.CookieSameSiteLaxMode)
	}
	c.Response.Header.SetCookie(cookie)
}

func (s *appState) clearCookie(c *app.RequestContext, name string) {
	s.setCookie(c, name, "", -1)
}

func (s *appState) sanitizeRedirectURI(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", false
	}
	if !s.redirectAllowed(parsed) {
		return "", false
	}
	return parsed.String(), true
}

func (s *appState) redirectAllowed(target *url.URL) bool {
	targetScheme := strings.ToLower(target.Scheme)
	targetHost := strings.ToLower(target.Host)
	targetHostname := strings.ToLower(target.Hostname())

	for _, rule := range s.cfg.Server.RedirectWhitelist {
		rule = strings.TrimSpace(strings.ToLower(rule))
		if rule == "" {
			continue
		}
		if rule == "*" {
			return true
		}

		if strings.Contains(rule, "://") {
			allowed, err := url.Parse(rule)
			if err != nil || allowed.Scheme == "" || allowed.Host == "" {
				continue
			}
			if strings.ToLower(allowed.Scheme) != targetScheme {
				continue
			}
			if !hostAllowed(targetHost, targetHostname, strings.ToLower(allowed.Host), strings.ToLower(allowed.Hostname())) {
				continue
			}
			if allowed.Path != "" && allowed.Path != "/" && !strings.HasPrefix(target.Path, allowed.Path) {
				continue
			}
			return true
		}

		if hostAllowed(targetHost, targetHostname, rule, strings.TrimPrefix(strings.TrimPrefix(rule, "*."), ".")) {
			return true
		}
	}
	return false
}

func hostAllowed(targetHost string, targetHostname string, ruleHost string, ruleHostname string) bool {
	if ruleHost == "" || ruleHostname == "" {
		return false
	}
	if strings.Contains(ruleHost, ":") {
		return targetHost == ruleHost
	}
	if targetHostname == ruleHostname {
		return true
	}
	return strings.HasSuffix(targetHostname, "."+ruleHostname)
}

func (s *appState) signState(redirectURI string) (string, error) {
	payload := signedStatePayload{
		Nonce:       randomString(32),
		ExpiresAt:   time.Now().Add(stateTTL).Unix(),
		RedirectURI: redirectURI,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	payloadText := base64.RawURLEncoding.EncodeToString(payloadBytes)
	signature := hmacSHA256(payloadText, s.cfg.JWT.Secret)
	return payloadText + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func (s *appState) verifyState(state string) (string, error) {
	parts := strings.Split(state, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("invalid state format")
	}
	expected := hmacSHA256(parts[0], s.cfg.JWT.Secret)
	actual, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	if !hmac.Equal(actual, expected) {
		return "", fmt.Errorf("invalid state signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", err
	}
	var payload signedStatePayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return "", err
	}
	if payload.Nonce == "" || payload.RedirectURI == "" || time.Now().Unix() > payload.ExpiresAt {
		return "", fmt.Errorf("expired state")
	}
	redirectURI, ok := s.sanitizeRedirectURI(payload.RedirectURI)
	if !ok {
		return "", fmt.Errorf("invalid redirect uri")
	}
	return redirectURI, nil
}

func hmacSHA256(value string, secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}

func redirect(c *app.RequestContext, target string) {
	c.Response.Header.Set("Location", target)
	c.SetStatusCode(consts.StatusFound)
}

func bearerToken(c *app.RequestContext) string {
	header := string(c.GetHeader("Authorization"))
	if !strings.HasPrefix(header, "Bearer ") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
}

func setUserHeaders(c *app.RequestContext, claims model.UserClaims) {
	c.Response.Header.Set("X-User-Id", claims.UserID)
	c.Response.Header.Set("X-User-Name", claims.Name)
}

func randomString(size int) string {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return time.Now().Format("20060102150405.000000000")
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}
