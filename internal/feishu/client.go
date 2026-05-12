package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"enterprise-sso-gateway/internal/config"
	"enterprise-sso-gateway/internal/model"
)

type Client struct {
	cfg        config.FeishuConfig
	httpClient *http.Client
}

type tokenResponse struct {
	Code            int        `json:"code"`
	Msg             string     `json:"msg"`
	Data            *tokenData `json:"data"`
	AccessToken     string     `json:"access_token"`
	UserAccessToken string     `json:"user_access_token"`
}

type tokenData struct {
	AccessToken     string `json:"access_token"`
	UserAccessToken string `json:"user_access_token"`
}

type userInfoResponse struct {
	Code int               `json:"code"`
	Msg  string            `json:"msg"`
	Data map[string]string `json:"data"`
}

func NewClient(cfg config.FeishuConfig) *Client {
	return &Client{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: 8 * time.Second,
		},
	}
}

func (c *Client) AuthorizeURL(state string) string {
	u, _ := url.Parse(c.cfg.AuthorizeURL)
	q := u.Query()
	q.Set("app_id", c.cfg.AppID)
	q.Set("redirect_uri", c.cfg.RedirectURI)
	q.Set("response_type", "code")
	q.Set("state", state)
	u.RawQuery = q.Encode()
	return u.String()
}

func (c *Client) ExchangeCodeForUser(ctx context.Context, code string) (model.FeishuUser, error) {
	token, err := c.exchangeCodeForToken(ctx, code)
	if err != nil {
		return model.FeishuUser{}, err
	}
	return c.fetchUserInfo(ctx, token)
}

func (c *Client) exchangeCodeForToken(ctx context.Context, code string) (string, error) {
	payload := map[string]string{
		"grant_type":    "authorization_code",
		"client_id":     c.cfg.AppID,
		"client_secret": c.cfg.AppSecret,
		"code":          code,
		"redirect_uri":  c.cfg.RedirectURI,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.TokenURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("feishu token exchange http %d: %s", resp.StatusCode, string(respBody))
	}

	var data tokenResponse
	if err := json.Unmarshal(respBody, &data); err != nil {
		return "", err
	}

	token := data.AccessToken
	if token == "" {
		token = data.UserAccessToken
	}
	if token == "" && data.Data != nil {
		token = data.Data.AccessToken
		if token == "" {
			token = data.Data.UserAccessToken
		}
	}
	if token == "" {
		return "", fmt.Errorf("feishu token exchange failed: %s", data.Msg)
	}
	return token, nil
}

func (c *Client) fetchUserInfo(ctx context.Context, accessToken string) (model.FeishuUser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.UserInfoURL, nil)
	if err != nil {
		return model.FeishuUser{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return model.FeishuUser{}, err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.FeishuUser{}, fmt.Errorf("feishu user info http %d: %s", resp.StatusCode, string(respBody))
	}

	var data userInfoResponse
	if err := json.Unmarshal(respBody, &data); err != nil {
		return model.FeishuUser{}, err
	}
	if data.Code != 0 {
		return model.FeishuUser{}, fmt.Errorf("feishu user info failed: %s", data.Msg)
	}

	userID := data.Data["user_id"]
	if userID == "" {
		return model.FeishuUser{}, fmt.Errorf("feishu user info missing user_id")
	}

	return model.FeishuUser{
		UserID: userID,
		Name:   first(data.Data["name"], data.Data["en_name"]),
	}, nil
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
