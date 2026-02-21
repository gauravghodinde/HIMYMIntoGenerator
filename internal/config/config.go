package config

import "os"

type Config struct {
	Port        string
	RedisAddr   string
	DatabaseURL string
	DataDir     string
	MusicFile   string
	FrontendURL string
}

func Load() *Config {
	return &Config{
		Port:        getEnv("PORT", "8080"),
		RedisAddr:   getEnv("REDIS_ADDR", "localhost:6379"),
		DatabaseURL: getEnv("DATABASE_URL", "postgres://himym:himym_secret@localhost:5432/himym_intro?sslmode=disable"),
		DataDir:     getEnv("DATA_DIR", "./data"),
		MusicFile:   getEnv("MUSIC_FILE", "./himymintromusic.mp3"),
		FrontendURL: getEnv("FRONTEND_URL", "http://localhost:3000"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
