package platform

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var allowedRegisterRoles = map[Role]bool{
	RoleWorker:    true,
	RoleVolunteer: true,
	RoleFamily:    true,
}

type AuthClaims struct {
	UserID string `json:"user_id"`
	Role   Role   `json:"role"`
	Name   string `json:"name"`
	jwt.RegisteredClaims
}

type RegisterInput struct {
	Phone    string
	Name     string
	Password string
	Role     Role
}

func HashPassword(password string) (string, error) {
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hashed), nil
}

func mustHashPassword(password string) string {
	hashed, err := HashPassword(password)
	if err != nil {
		panic(err)
	}
	return hashed
}

func CheckPassword(hash string, password string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
}

func ValidateRegisterInput(input RegisterInput) error {
	if len(input.Phone) != 11 {
		return errors.New("手机号必须为 11 位")
	}
	for _, ch := range input.Phone {
		if ch < '0' || ch > '9' {
			return errors.New("手机号必须为 11 位数字")
		}
	}
	if strings.TrimSpace(input.Name) == "" {
		return errors.New("用户名不能为空")
	}
	if utf8.RuneCountInString(strings.TrimSpace(input.Name)) > 8 {
		return errors.New("用户名最长不能超过 8 个字")
	}
	if utf8.RuneCountInString(input.Password) < 6 {
		return errors.New("密码不能少于 6 位")
	}
	if !allowedRegisterRoles[input.Role] {
		return errors.New("请选择正确的角色")
	}
	return nil
}

func (s *Server) issueToken(user User) (string, error) {
	now := time.Now()
	claims := AuthClaims{
		UserID: user.ID,
		Role:   user.Role,
		Name:   user.Name,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   user.ID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.tokenTTL)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(s.jwtSecret))
}

func (s *Server) parseToken(rawToken string) (*AuthClaims, error) {
	token, err := jwt.ParseWithClaims(rawToken, &AuthClaims{}, func(token *jwt.Token) (any, error) {
		return []byte(s.jwtSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Name}))
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*AuthClaims)
	if !ok || !token.Valid {
		return nil, errors.New("无效 token")
	}
	return claims, nil
}

func (s *Server) requireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := s.authenticateRequest(c)
		if err != nil {
			s.clearAuthCookie(c)
			c.Redirect(http.StatusSeeOther, "/login?flash=请先登录")
			c.Abort()
			return
		}
		c.Set("currentUser", user)
		c.Next()
	}
}

func (s *Server) authenticateRequest(c *gin.Context) (User, error) {
	rawToken := s.extractToken(c)
	if rawToken == "" {
		return User{}, errors.New("缺少 token")
	}

	claims, err := s.parseToken(rawToken)
	if err != nil {
		return User{}, err
	}

	user, err := s.store.GetUserByID(claims.UserID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return User{}, errors.New("用户不存在")
		}
		return User{}, err
	}
	return user, nil
}

func (s *Server) extractToken(c *gin.Context) string {
	authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
	if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}

	token, err := c.Cookie(s.authCookieName)
	if err == nil {
		return token
	}
	return ""
}

func (s *Server) setAuthCookie(c *gin.Context, token string) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(s.authCookieName, token, int(s.tokenTTL.Seconds()), "/", "", false, true)
}

func (s *Server) clearAuthCookie(c *gin.Context) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(s.authCookieName, "", -1, "/", "", false, true)
}

func currentUserFromContext(c *gin.Context) User {
	if value, ok := c.Get("currentUser"); ok {
		if user, ok := value.(User); ok {
			return user
		}
	}
	return User{}
}
