package main

import (
	"encoding/json"
	"os"
)

type Config struct {
	ListenAddr    string `json:"listen_addr"`
	DataDir       string `json:"data_dir"`
	DBDriver      string `json:"db_driver"`
	DBHost        string `json:"db_host"`
	DBPort        string `json:"db_port"`
	DBName        string `json:"db_name"`
	DBUser        string `json:"db_user"`
	DBPass        string `json:"db_pass"`
	DBSSLMode     string `json:"db_sslmode"`
	DBPath        string `json:"db_path"`
	Domain        string `json:"domain"`
	SiteTitle     string `json:"site_title"`
	SessionSecret string `json:"session_secret"`
}

func loadConfig(path string) (*Config, error) {
	cfg := &Config{
		ListenAddr: "127.0.0.1:8094",
		DataDir:    "/home/html/kutsocial",
		DBDriver:   "pgsql",
		DBHost:     "127.0.0.1",
		DBPort:     "5432",
		DBName:     "kutsocial",
		DBUser:     "kutsocial",
		DBSSLMode:  "disable",
		DBPath:     "/home/html/kutsocial/data/kutsocial.db",
		Domain:     "kutsocial.ernestoacosta.org",
		SiteTitle:  "KutSocial",
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, cfg); err != nil {
		return cfg, err
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:8094"
	}
	if cfg.DBDriver == "" {
		cfg.DBDriver = "sqlite"
	}
	if cfg.DBDriver == "postgres" || cfg.DBDriver == "postgresql" {
		cfg.DBDriver = "pgsql"
	}
	if cfg.DBDriver == "mariadb" {
		cfg.DBDriver = "mysql"
	}
	if cfg.DBPort == "" && cfg.DBDriver == "pgsql" {
		cfg.DBPort = "5432"
	}
	if cfg.DBPort == "" && cfg.DBDriver == "mysql" {
		cfg.DBPort = "3306"
	}
	if cfg.DBSSLMode == "" {
		cfg.DBSSLMode = "disable"
	}
	if cfg.DBPath == "" {
		cfg.DBPath = cfg.DataDir + "/data/kutsocial.db"
	}
	return cfg, nil
}
