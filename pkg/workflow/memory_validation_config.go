package workflow

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
)

type MemoryValidationConfig = memory.ValidationConfig

type MemoryJSONSchemaConfig = memory.JSONSchemaConfig

func memoryValidationTimeoutSeconds(config *MemoryValidationConfig) int {
	return config.TimeoutMinutes * 60
}

func memoryExtensionsJSON(extensions []string) actions.Literal {
	encoded, _ := json.Marshal(extensions) //nolint:jsonmarshalignoredeerror // A string slice is always JSON-serializable.
	return actions.Literal(encoded)
}

func setMemoryValidationEnv(step *actions.ActionStep, config *MemoryValidationConfig) {
	if config == nil {
		return
	}
	if config.Script != "" {
		step.SetEnv("VALIDATION_SCRIPT_B64", actions.Literal(memoryValidationScriptBase64(config)))
		step.SetEnv("VALIDATION_SCRIPT_REQUIRED", actions.Literal("true"))
	}
	if len(config.JSONSchemas) > 0 {
		step.SetEnv("MEMORY_JSON_SCHEMAS_B64", actions.Literal(memoryValidationSchemasBase64(config)))
		step.SetEnv("MEMORY_JSON_SCHEMAS_REQUIRED", actions.Literal("true"))
	}
	step.SetEnv("VALIDATION_TIMEOUT_SECONDS", actions.Literal(strconv.Itoa(memoryValidationTimeoutSeconds(config))))
}

func appendMemoryValidationEnvironment(builder *strings.Builder, config *MemoryValidationConfig) {
	if config == nil {
		return
	}
	if config.Script != "" {
		fmt.Fprintf(builder, "          VALIDATION_SCRIPT_B64: %s\n", memoryValidationScriptBase64(config)) //nolint:fprintferrorunchecked
		builder.WriteString("          VALIDATION_SCRIPT_REQUIRED: 'true'\n")
	}
	if len(config.JSONSchemas) > 0 {
		fmt.Fprintf(builder, "          MEMORY_JSON_SCHEMAS_B64: %s\n", memoryValidationSchemasBase64(config)) //nolint:fprintferrorunchecked
		builder.WriteString("          MEMORY_JSON_SCHEMAS_REQUIRED: 'true'\n")
	}
	fmt.Fprintf(builder, "          VALIDATION_TIMEOUT_SECONDS: %d\n", memoryValidationTimeoutSeconds(config)) //nolint:fprintferrorunchecked
}

func memoryValidationScriptBase64(config *MemoryValidationConfig) string {
	if config == nil || config.Script == "" {
		return ""
	}
	return base64.StdEncoding.EncodeToString([]byte(config.Script))
}

func memoryValidationSchemasBase64(config *MemoryValidationConfig) string {
	if config == nil || len(config.JSONSchemas) == 0 {
		return ""
	}
	encoded, err := json.Marshal(config.JSONSchemas)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(encoded)
}

func memoryValidationStepID(prefix, memoryID string) string {
	return fmt.Sprintf("%s_%x", prefix, memoryID)
}
