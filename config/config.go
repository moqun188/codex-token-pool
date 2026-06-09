package config

import (
	"encoding/json"
	"os"
)

type Config struct {
	TokenDir       string `json:"token_dir"`
	Port           int    `json:"port"`
	Proxy          string `json:"proxy"`
	HealthInterval int    `json:"health_interval"`
	UpstreamURL    string `json:"upstream_url"`
	MaxRetries     int    `json:"max_retries"`
}

func LoadFromFile(path string, cfg *Config) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, cfg)
}
