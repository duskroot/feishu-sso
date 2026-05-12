# 企业 SSO 单点登录网关

企业内部 SSO 单点登录网关，基于 Go + Hertz + Vue 3 构建，使用飞书企业自建应用完成 OAuth 授权登录。

前端只提供一个飞书授权登录按钮；后端负责授权跳转、回调校验、JWT Cookie 签发、自动续期、统一登出、用户信息缓存和错误页处理。

![SSO 登录页预览](docs/images/sso-login-preview.png)

## 功能特性

- 飞书企业自建应用 OAuth 登录
- 无状态签名 `state`，支持多实例 / 多 Pod 部署
- `redirect_uri` 白名单校验，支持根域名和子域名
- JWT 写入 HttpOnly Cookie，避免 URL 携带 token
- JWT 自动续期
- 统一登出接口
- 用户信息本地缓存
- 支持微服务本地 JWT 验签
- 支持 SSO 状态码校验 + 5 分钟缓存
- 前端静态资源内嵌进 Go 二进制

JWT 用户字段：

```json
{
  "user_id": "g3ea37g9",
  "name": "测试用户"
}
```

## 环境要求

- Go
- Node.js
- npm
- 飞书企业自建应用

## 构建运行

安装依赖：

```bash
npm install
```

构建单文件二进制：

```bash
npm run build:binary
```

本地运行：

```bash
./sso-service -env-file .env
```

服务固定监听 `8080`。

Docker：

```bash
npm run build:binary
docker build -t sso-service:latest .
docker run --rm -p 8080:8080 --env-file .env sso-service:latest
```

## 配置

配置来源为环境变量。`-env-file` 用于本地加载 `.env` 文件；Kubernetes 部署可通过 ConfigMap / Secret 注入。

| 变量 | 必填 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `FEISHU_APP_ID` | 是 | 无 | 飞书企业自建应用 App ID |
| `FEISHU_APP_SECRET` | 是 | 无 | 飞书企业自建应用 App Secret |
| `FEISHU_REDIRECT_URI` | 是 | 无 | 飞书 OAuth 回调地址，例如 `https://sso.example.com/sso/callback` |
| `JWT_SECRET` | 是 | 无 | SSO JWT 签名密钥，同时用于签名 OAuth `state` |
| `JWT_ISSUER` | 否 | `enterprise-sso` | JWT issuer |
| `JWT_AUDIENCE` | 否 | `internal-services` | JWT audience |
| `JWT_EXPIRE` | 否 | `86400` | JWT 有效期，单位秒 |
| `JWT_RENEW_WINDOW` | 否 | `600` | JWT 剩余有效期小于该值时自动续期，单位秒 |
| `SERVER_REDIRECT_URI_WHITELIST` | 否 | `http://localhost:5173` | 登录回跳地址白名单，多个值用英文逗号分隔 |
| `COOKIE_DOMAIN` | 否 | 空 | Cookie 域名 |
| `COOKIE_SECURE` | 否 | `false` | 是否只允许 HTTPS Cookie |
| `COOKIE_SAME_SITE` | 否 | `Lax` | Cookie SameSite，可选 `Lax` / `Strict` / `None` |
| `FEISHU_AUTHORIZE_URL` | 否 | 飞书默认地址 | 飞书授权地址 |
| `FEISHU_TOKEN_URL` | 否 | 飞书默认地址 | 飞书 token 地址 |
| `FEISHU_USER_INFO_URL` | 否 | 飞书默认地址 | 飞书用户信息地址 |

项目根目录提供最小模板文件：

```bash
cp .env.example .env
```

## 回跳地址白名单

`SERVER_REDIRECT_URI_WHITELIST` 用于限制登录完成后的回跳地址。

| 规则 | 含义 |
| --- | --- |
| `*` | 允许所有 http/https 地址，仅用于本地调试 |
| `example.com` | 允许 `example.com` 及其所有子域名 |
| `https://example.com` | 只允许 HTTPS 的 `example.com` 及其所有子域名 |
| `https://app.example.com/admin` | 只允许该域名下 `/admin` 前缀路径 |

## 飞书应用配置

在飞书开放平台创建企业自建应用：

1. 获取 `App ID` 和 `App Secret`
2. 配置重定向 URL：`https://sso.example.com/sso/callback`
3. 开通获取登录用户基础信息所需权限
4. 发布应用到企业内部可用范围

授权请求会携带：

```text
response_type=code
state=<signed-state>
```

SSO 回调时使用 `code + AppSecret` 换取用户信息。

## 登录流程

![SSO 登录流程图](docs/images/sso-flow.png)

```text
用户 -> 微服务: 访问微服务
微服务 -> SSO: /sso/login?redirect_uri=<service-url>
SSO -> SSO: 校验 redirect_uri 白名单
SSO -> SSO: 生成签名 state
SSO -> 飞书: response_type=code&state=<signed-state>
飞书 -> SSO: /sso/callback?code=...&state=...
SSO -> SSO: 验签 state，校验 10 分钟过期时间
SSO -> 飞书: code + AppSecret 换用户信息
SSO -> 浏览器: 写入 HttpOnly Cookie sso_token
SSO -> 微服务: 跳回原始 redirect_uri
微服务 -> 微服务/SSO: 校验登录态
```

`state` 不存服务端，也不写 Cookie。内容包含随机串、过期时间、回跳地址和 HMAC-SHA256 签名，签名密钥复用 `JWT_SECRET`。任意 Pod 收到回调后都可以独立验证。

## 接口

浏览器端点：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET/POST` | `/sso/login` | 发起飞书授权登录，必须携带 `redirect_uri` |
| `GET` | `/sso/callback` | 飞书 OAuth 回调 |
| `GET` | `/healthz` | 健康检查 |

SSO API：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/sso/v1/auth/Logout` | 登出并清理 Cookie |
| `POST` | `/sso/v1/session/DescribeSession` | 校验当前 Cookie 或 Bearer Token，返回当前用户 |
| `POST` | `/sso/v1/session/VerifyToken` | 校验 token，返回当前用户 |
| `GET/POST` | `/sso/v1/session/DescribeHeaders` | 返回可透传的用户请求头 |

`DescribeSession` 响应：

```json
{
  "user": {
    "user_id": "g3ea37g9",
    "name": "测试用户"
  }
}
```

`DescribeHeaders` 返回的请求头：

```text
X-User-Id: g3ea37g9
X-User-Name: 测试用户
```

## 错误响应

浏览器请求返回 HTML 错误页；API 请求带 `Accept: application/json` 时返回 JSON。

| 状态码 | 说明 |
| --- | --- |
| `403` | 未登录、登录过期、非法 token、直接访问 SSO 登录页 |
| `4xx` | 请求参数、路径、方法、回跳地址错误 |
| `5xx` | SSO 内部错误或飞书链路错误 |

## 微服务接入

按服务类型选择一种接入方式。

| 场景 | 接入方式 |
| --- | --- |
| 业务系统需要识别用户、做本地权限控制 | 本地校验 SSO JWT |
| 内部工具所有员工都是 admin | SSO 状态码校验 + 5 分钟缓存 |
| API Gateway / Ingress 统一鉴权 | 网关校验后透传 `X-User-*` 请求头 |

### 方式一：本地校验 SSO JWT

微服务读取 Cookie `sso_token`，使用与 SSO 相同的 JWT 参数验签。为避免和业务系统自己的 JWT 配置冲突，微服务侧变量加 `SSO_` 前缀。

```env
SSO_BASE_URL=https://sso.example.com
SSO_JWT_SECRET=your-long-random-secret
SSO_JWT_ISSUER=enterprise-sso
SSO_JWT_AUDIENCE=internal-services
```

校验要求：

- Cookie：`sso_token`
- 签名算法：`HS256`
- 标准字段：`iss`、`aud`、`exp`
- 业务字段：`user_id`、`name`
- 校验失败跳转到 `${SSO_BASE_URL}/sso/login?redirect_uri=<current-url>`

Go 示例：

```go
package middleware

import (
    "context"
    "net/http"
    "net/url"
    "os"
    "strings"

    "github.com/golang-jwt/jwt/v5"
)

type SSOUser struct {
    UserID string `json:"user_id"`
    Name   string `json:"name"`
}

type ssoClaims struct {
    UserID string `json:"user_id"`
    Name   string `json:"name"`
    jwt.RegisteredClaims
}

type userKey struct{}

func Auth(next http.Handler) http.Handler {
    ssoBaseURL := strings.TrimRight(os.Getenv("SSO_BASE_URL"), "/")
    secret := []byte(os.Getenv("SSO_JWT_SECRET"))
    issuer := os.Getenv("SSO_JWT_ISSUER")
    audience := os.Getenv("SSO_JWT_AUDIENCE")

    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        user, ok := verifySSOToken(r, secret, issuer, audience)
        if !ok {
            redirectToSSO(w, r, ssoBaseURL)
            return
        }
        ctx := context.WithValue(r.Context(), userKey{}, user)
        next.ServeHTTP(w, r.WithContext(ctx))
    })
}

func verifySSOToken(r *http.Request, secret []byte, issuer string, audience string) (SSOUser, bool) {
    cookie, err := r.Cookie("sso_token")
    if err != nil || cookie.Value == "" {
        return SSOUser{}, false
    }

    claims := &ssoClaims{}
    token, err := jwt.ParseWithClaims(cookie.Value, claims, func(token *jwt.Token) (interface{}, error) {
        if token.Method != jwt.SigningMethodHS256 {
            return nil, jwt.ErrTokenSignatureInvalid
        }
        return secret, nil
    }, jwt.WithIssuer(issuer), jwt.WithAudience(audience))
    if err != nil || !token.Valid || claims.UserID == "" {
        return SSOUser{}, false
    }
    return SSOUser{UserID: claims.UserID, Name: claims.Name}, true
}

func redirectToSSO(w http.ResponseWriter, r *http.Request, ssoBaseURL string) {
    http.Redirect(w, r, ssoBaseURL+"/sso/login?redirect_uri="+url.QueryEscape(currentURL(r)), http.StatusFound)
}

func currentURL(r *http.Request) string {
    scheme := r.Header.Get("X-Forwarded-Proto")
    if scheme == "" {
        scheme = "http"
        if r.TLS != nil {
            scheme = "https"
        }
    }
    return scheme + "://" + r.Host + r.URL.RequestURI()
}
```

### 方式二：SSO 状态码校验 + 5 分钟缓存

适合低 QPS 内部工具：不配置 JWT 密钥，不解析 JWT，只把 Cookie 转发给 SSO 校验状态码。

```env
SSO_BASE_URL=https://sso.example.com
```

规则：

- 首次请求调用 `POST /sso/v1/session/DescribeSession`
- SSO 返回 `200` 表示认证通过
- 当前 `sso_token` 原文缓存 5 分钟
- 缓存命中时不请求 SSO
- 只缓存成功结果，不缓存失败结果
- SSO 响应的 `Set-Cookie` 需要原样转发给浏览器

Go 示例：

`redirectToSSO` 和 `currentURL` 与方式一示例相同。

```go
package middleware

import (
    "net/http"
    "net/url"
    "os"
    "strings"
    "sync"
    "time"
)

type authCacheItem struct {
    expiresAt time.Time
}

type authCache struct {
    mu    sync.RWMutex
    items map[string]authCacheItem
}

func newAuthCache() *authCache {
    return &authCache{items: make(map[string]authCacheItem)}
}

func (c *authCache) valid(token string) bool {
    c.mu.RLock()
    item, ok := c.items[token]
    c.mu.RUnlock()
    if !ok || time.Now().After(item.expiresAt) {
        if ok {
            c.mu.Lock()
            delete(c.items, token)
            c.mu.Unlock()
        }
        return false
    }
    return true
}

func (c *authCache) set(token string) {
    c.mu.Lock()
    c.items[token] = authCacheItem{expiresAt: time.Now().Add(5 * time.Minute)}
    c.mu.Unlock()
}

func AdminBySSOStatus(next http.Handler) http.Handler {
    client := &http.Client{Timeout: 3 * time.Second}
    ssoBaseURL := strings.TrimRight(os.Getenv("SSO_BASE_URL"), "/")
    cache := newAuthCache()

    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        tokenCookie, err := r.Cookie("sso_token")
        if err != nil || tokenCookie.Value == "" {
            redirectToSSO(w, r, ssoBaseURL)
            return
        }
        if cache.valid(tokenCookie.Value) {
            next.ServeHTTP(w, r)
            return
        }

        req, err := http.NewRequest(http.MethodPost, ssoBaseURL+"/sso/v1/session/DescribeSession", nil)
        if err != nil {
            redirectToSSO(w, r, ssoBaseURL)
            return
        }
        req.Header.Set("Accept", "application/json")
        req.Header.Set("Cookie", r.Header.Get("Cookie"))

        resp, err := client.Do(req)
        if err != nil {
            redirectToSSO(w, r, ssoBaseURL)
            return
        }
        defer resp.Body.Close()

        for _, cookie := range resp.Header.Values("Set-Cookie") {
            w.Header().Add("Set-Cookie", cookie)
        }
        if resp.StatusCode != http.StatusOK {
            redirectToSSO(w, r, ssoBaseURL)
            return
        }

        cache.set(tokenCookie.Value)
        next.ServeHTTP(w, r)
    })
}
```

### 其他语言本地验签

Java：

```java
Algorithm algorithm = Algorithm.HMAC256(ssoJwtSecret);
JWTVerifier verifier = JWT.require(algorithm)
        .withIssuer(ssoJwtIssuer)
        .withAudience(ssoJwtAudience)
        .build();
DecodedJWT jwt = verifier.verify(tokenFromCookie);
String userId = jwt.getClaim("user_id").asString();
String name = jwt.getClaim("name").asString();
```

Python：

```python
claims = jwt.decode(
    request.cookies.get("sso_token"),
    os.getenv("SSO_JWT_SECRET"),
    algorithms=["HS256"],
    issuer=os.getenv("SSO_JWT_ISSUER"),
    audience=os.getenv("SSO_JWT_AUDIENCE"),
)
user = {"user_id": claims["user_id"], "name": claims.get("name", "")}
```

Node.js：

```ts
const claims = jwt.verify(req.cookies.sso_token, process.env.SSO_JWT_SECRET!, {
  algorithms: ['HS256'],
  issuer: process.env.SSO_JWT_ISSUER,
  audience: process.env.SSO_JWT_AUDIENCE,
}) as JwtPayload;
```

## 安全说明

- 生产环境使用 HTTPS。
- HTTPS 部署时设置 `COOKIE_SECURE=true`。
- `JWT_SECRET` 应存放在 Secret Manager 或 Kubernetes Secret。
- 不要提交 `.env`。
- 生产环境使用严格的 `SERVER_REDIRECT_URI_WHITELIST`，不要使用 `*`。
- 多子域共享登录态时设置 `COOKIE_DOMAIN=.example.com`。
- 使用网关透传用户请求头时，后端服务只接受可信网关流量。

## 开发

```bash
npm run typecheck
/usr/local/go/bin/go test ./...
```

前端开发服务：

```bash
npm run dev:web
```
