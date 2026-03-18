package platform

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

type Config struct {
	ServerAddr    string
	AdminAddr     string
	MySQLHost     string
	MySQLPort     string
	MySQLUser     string
	MySQLPassword string
	MySQLDatabase string
	RedisAddr     string
	RedisPassword string
	RedisDB       int
	JWTSecret     string
	JWTExpireHour int
	AIChatAPIKey  string
	AIChatBaseURL string
	AIChatModel   string
	AIChatTTLMin  int
	AIChatTimeout int
}

var (
	localEnvOnce sync.Once
	localEnvVars map[string]string
)

func LoadConfig() Config {
	cfg := Config{
		ServerAddr:    getEnv("APP_ADDR", ":8080"),
		AdminAddr:     getEnv("ADMIN_ADDR", ":9000"),
		MySQLHost:     getEnv("MYSQL_HOST", "127.0.0.1"),
		MySQLPort:     getEnv("MYSQL_PORT", "3306"),
		MySQLUser:     getEnv("MYSQL_USER", "root"),
		MySQLPassword: getEnv("MYSQL_PASSWORD", "123456"),
		MySQLDatabase: getEnv("MYSQL_DATABASE", "elderly-care"),
		RedisAddr:     getEnv("REDIS_ADDR", ""),
		RedisPassword: getEnv("REDIS_PASSWORD", ""),
		RedisDB:       0,
		JWTSecret:     getEnv("JWT_SECRET", "elderly-care-platform-dev-secret"),
		JWTExpireHour: getEnvInt("JWT_EXPIRE_HOURS", 72),
		AIChatAPIKey:  getEnv("AI_CHAT_DEEPSEEK_API_KEY", ""),
		AIChatBaseURL: getEnv("AI_CHAT_DEEPSEEK_BASE_URL", ""),
		AIChatModel:   getEnv("AI_CHAT_DEEPSEEK_MODEL", ""),
		AIChatTTLMin:  getEnvInt("AI_CHAT_SESSION_EXPIRE_MINUTES", 1440),
		AIChatTimeout: getEnvInt("AI_CHAT_REQUEST_TIMEOUT_SECONDS", 30),
	}
	return cfg
}

func (c Config) BaseMySQLDSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/?charset=utf8mb4&parseTime=True&loc=Local&multiStatements=true",
		c.MySQLUser,
		c.MySQLPassword,
		c.MySQLHost,
		c.MySQLPort,
	)
}

func (c Config) MySQLDSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		c.MySQLUser,
		c.MySQLPassword,
		c.MySQLHost,
		c.MySQLPort,
		c.MySQLDatabase,
	)
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	if value := loadLocalEnv()[key]; value != "" {
		return value
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func loadLocalEnv() map[string]string {
	localEnvOnce.Do(func() {
		localEnvVars = map[string]string{}

		file, err := os.Open(".env.local")
		if err != nil {
			return
		}
		defer file.Close()

		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}

			key, value, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			value = strings.TrimSpace(value)
			value = strings.Trim(value, "\"")
			value = strings.Trim(value, "'")
			if key != "" {
				localEnvVars[key] = value
			}
		}
	})
	return localEnvVars
}
