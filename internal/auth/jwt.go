package auth

import (
	"fmt"
	"time"

	"enterprise-sso-gateway/internal/config"
	"enterprise-sso-gateway/internal/model"

	"github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	model.UserClaims
	jwt.RegisteredClaims
}

type JWTService struct {
	cfg config.JWTConfig
}

func NewJWTService(cfg config.JWTConfig) *JWTService {
	return &JWTService{cfg: cfg}
}

func (s *JWTService) Sign(user model.FeishuUser) (string, error) {
	now := time.Now()
	claims := Claims{
		UserClaims: model.UserClaims{
			UserID: user.UserID,
			Name:   user.Name,
		},
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    s.cfg.Issuer,
			Audience:  jwt.ClaimStrings{s.cfg.Audience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Duration(s.cfg.Expire) * time.Second)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(s.cfg.Secret))
}

func (s *JWTService) SignClaims(user model.UserClaims) (string, error) {
	return s.Sign(model.FeishuUser{
		UserID: user.UserID,
		Name:   user.Name,
	})
}

func (s *JWTService) Verify(tokenText string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenText, claims, func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected jwt signing method: %s", token.Method.Alg())
		}
		return []byte(s.cfg.Secret), nil
	}, jwt.WithIssuer(s.cfg.Issuer), jwt.WithAudience(s.cfg.Audience))
	if err != nil {
		return nil, err
	}
	if !token.Valid || claims.UserID == "" {
		return nil, fmt.Errorf("invalid jwt")
	}
	return claims, nil
}

func (s *JWTService) ShouldRenew(claims *Claims) bool {
	if claims.ExpiresAt == nil {
		return false
	}
	left := time.Until(claims.ExpiresAt.Time)
	return left > 0 && left <= time.Duration(s.cfg.RenewWindow)*time.Second
}
