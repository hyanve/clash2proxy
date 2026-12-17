package config

import (
	"os"
	"path/filepath"
)

type Config struct {
	DataDir      string
	DBPath       string
	MasterKeyEnv string
	MasterKeyFile string
	AdminAddr    string
	JWTSecretFile string
}

func Load() *Config {
	dataDir := os.Getenv("CLASH2PROXY_DATA_DIR")
	if dataDir == "" {
		dataDir = "./data"
	}
	adminAddr := os.Getenv("CLASH2PROXY_ADMIN_ADDR")
	if adminAddr == "" {
		adminAddr = ":9090"
	}
	return &Config{
		DataDir:       dataDir,
		DBPath:        filepath.Join(dataDir, "clash2proxy.db"),
		MasterKeyEnv:  os.Getenv("CLASH2PROXY_MASTER_KEY"),
		MasterKeyFile: filepath.Join(dataDir, ".master.key"),
		AdminAddr:     adminAddr,
		JWTSecretFile: filepath.Join(dataDir, ".jwt.key"),
	}
}
