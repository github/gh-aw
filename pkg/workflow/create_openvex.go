package workflow

// CreateOpenVEXConfig enables maintainer-reviewed OpenVEX draft pull requests.
type CreateOpenVEXConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
}

func (c *Compiler) parseCreateOpenVEXConfig(outputMap map[string]any) *CreateOpenVEXConfig {
	value, exists := outputMap["create-openvex"]
	if !exists {
		return nil
	}
	config := &CreateOpenVEXConfig{}
	config.Max = defaultIntStr(1)
	if configMap, ok := value.(map[string]any); ok {
		c.parseBaseSafeOutputConfig(configMap, &config.BaseSafeOutputConfig, 1)
	}
	return config
}
