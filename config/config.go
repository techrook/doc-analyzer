package config

import "os"

type Config struct {
	MongoURI   string
	DBName     string
	RedisURL   string
	GroqAPIKey string
}

var AppConfig *Config

func Load() {
	AppConfig = &Config{
		MongoURI:   getEnv("MONGO_URI", "mongodb://localhost:27017"),
		DBName:     getEnv("DB_NAME", "doc_analyzer"),
		RedisURL:   getEnv("REDIS_URL", "redis://localhost:6379"),
		GroqAPIKey: getEnv("GROQ_API_KEY", ""),
	}
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}