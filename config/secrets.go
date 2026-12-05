package config

import "github.com/kelseyhightower/envconfig"

type Secrets struct {
	// bearer token from wso-go
	Token string `yaml:"token" envconfig:"token"`
}

// WSO_GPU_SECRET_* env vars override the YAML file
func LoadSecrets(path string) (*Secrets, error) {
	s := &Secrets{}
	if err := decodeFile(path, s); err != nil {
		return nil, err
	}
	if err := envconfig.Process("wso_gpu_secret", s); err != nil {
		return nil, err
	}
	return s, nil
}
