package config

type Secrets struct {
	// bearer token from wso-go
	Token string `yaml:"token"`
}

func LoadSecrets(path string) (*Secrets, error) {
	s := &Secrets{}
	if err := decodeFile(path, s); err != nil {
		return nil, err
	}
	return s, nil
}
