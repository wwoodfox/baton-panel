package auth

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"baton-panel/internal/config"
)

// Service 提供登录校验与 JWT 签发。
type Service struct {
	cfg *config.Config
}

func New(cfg *config.Config) *Service {
	return &Service{cfg: cfg}
}

// Login 校验用户名密码，成功返回签发的 JWT。
func (s *Service) Login(username, password string) (string, error) {
	if username != s.cfg.Auth.Username {
		return "", errors.New("invalid credentials")
	}
	hash := s.cfg.Auth.Password
	if hash == "" {
		// 未设置密码时，默认口令为 admin
		if password != "admin" {
			return "", errors.New("invalid credentials")
		}
	} else if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return "", errors.New("invalid credentials")
	}
	return s.issueToken(username)
}

func (s *Service) issueToken(username string) (string, error) {
	claims := jwt.MapClaims{
		"sub": username,
		"exp": time.Now().Add(72 * time.Hour).Unix(),
		"iat": time.Now().Unix(),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString([]byte(s.cfg.Auth.JWTSecret))
}

// Verify 校验 token 并返回用户名。
func (s *Service) Verify(tokenStr string) (string, error) {
	tok, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(s.cfg.Auth.JWTSecret), nil
	})
	if err != nil || !tok.Valid {
		return "", errors.New("invalid token")
	}
	claims, ok := tok.Claims.(jwt.MapClaims)
	if !ok {
		return "", errors.New("invalid claims")
	}
	sub, _ := claims["sub"].(string)
	return sub, nil
}

// ChangePassword 校验旧密码后写入新 bcrypt 哈希。
func (s *Service) ChangePassword(oldPw, newPw string) error {
	// 复用 Login 校验旧密码
	if _, err := s.Login(s.cfg.Auth.Username, oldPw); err != nil {
		return errors.New("old password incorrect")
	}
	if len(newPw) < 6 {
		return errors.New("new password too short")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPw), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	s.cfg.Auth.Password = string(hash)
	s.cfg.Auth.MustChange = false
	return nil
}

// MustChange 返回是否首次登录强制改密。
func (s *Service) MustChange() bool { return s.cfg.Auth.MustChange }
