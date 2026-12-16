package workflows

import (
	"fmt"
	"strings"

	"gitee.com/oschina/mcp-gitee-ent/utils"
)

func getStringArg(args map[string]any, key string) (string, bool, error) {
	value, ok := args[key]
	if !ok || value == nil {
		return "", false, nil
	}
	text, err := utils.SafelyConvertToString(value)
	if err != nil {
		return "", true, fmt.Errorf("Parameter %s must be a string", key)
	}
	return text, true, nil
}

func getIntArg(args map[string]any, key string) (int, bool, error) {
	value, ok := args[key]
	if !ok || value == nil {
		return 0, false, nil
	}
	number, err := utils.SafelyConvertToInt(value)
	if err != nil {
		return 0, true, fmt.Errorf("Parameter %s must be an integer", key)
	}
	return number, true, nil
}

func getBoolArg(args map[string]any, key string) (bool, bool, error) {
	value, ok := args[key]
	if !ok || value == nil {
		return false, false, nil
	}
	switch typed := value.(type) {
	case bool:
		return typed, true, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true", "1", "yes":
			return true, true, nil
		case "false", "0", "no":
			return false, true, nil
		}
	case float64:
		if typed == 1 {
			return true, true, nil
		}
		if typed == 0 {
			return false, true, nil
		}
	case int:
		if typed == 1 {
			return true, true, nil
		}
		if typed == 0 {
			return false, true, nil
		}
	}
	return false, true, fmt.Errorf("Parameter %s must be a boolean", key)
}

// getIntListArg accepts an array of numbers/strings, a single number, or a
// comma-separated string. The bool result reports whether the key was present.
func getIntListArg(args map[string]any, key string) ([]int, bool, error) {
	value, ok := args[key]
	if !ok || value == nil {
		return nil, false, nil
	}
	parse := func(item any) (int, error) {
		return utils.SafelyConvertToInt(item)
	}
	switch typed := value.(type) {
	case []int:
		return append([]int(nil), typed...), true, nil
	case []any:
		out := make([]int, 0, len(typed))
		for _, item := range typed {
			number, err := parse(item)
			if err != nil {
				return nil, true, fmt.Errorf("Parameter %s must contain integers", key)
			}
			out = append(out, number)
		}
		return out, true, nil
	case string:
		out := make([]int, 0)
		for _, part := range strings.Split(typed, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			number, err := utils.SafelyConvertToInt(part)
			if err != nil {
				return nil, true, fmt.Errorf("Parameter %s must be a comma-separated list of integers", key)
			}
			out = append(out, number)
		}
		return out, true, nil
	default:
		number, err := parse(value)
		if err != nil {
			return nil, true, fmt.Errorf("Parameter %s must be an integer or array of integers", key)
		}
		return []int{number}, true, nil
	}
}

// getStringListArg accepts a string array, a single string, or a
// comma-separated string.
func getStringListArg(args map[string]any, key string) ([]string, bool, error) {
	value, ok := args[key]
	if !ok || value == nil {
		return nil, false, nil
	}
	clean := func(item any) (string, error) {
		text, err := utils.SafelyConvertToString(item)
		if err != nil {
			return "", fmt.Errorf("Parameter %s must contain strings", key)
		}
		return strings.TrimSpace(text), nil
	}
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...), true, nil
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			text, err := clean(item)
			if err != nil {
				return nil, true, err
			}
			if text != "" {
				out = append(out, text)
			}
		}
		return out, true, nil
	case string:
		out := make([]string, 0)
		for _, part := range strings.Split(typed, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
		return out, true, nil
	default:
		text, err := clean(value)
		if err != nil {
			return nil, true, err
		}
		if text == "" {
			return nil, true, nil
		}
		return []string{text}, true, nil
	}
}

func requireIntArg(args map[string]any, key string) (int, error) {
	value, present, err := getIntArg(args, key)
	if err != nil {
		return 0, err
	}
	if !present {
		return 0, fmt.Errorf("Missing required parameter: %s", key)
	}
	return value, nil
}

func requirePositiveIntArg(args map[string]any, key string) (int, error) {
	value, err := requireIntArg(args, key)
	if err != nil {
		return 0, err
	}
	if value <= 0 {
		return 0, fmt.Errorf("Parameter %s must be a positive integer", key)
	}
	return value, nil
}

func requireStringArg(args map[string]any, key string) (string, error) {
	value, present, err := getStringArg(args, key)
	if err != nil {
		return "", err
	}
	if !present || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("Missing required parameter: %s", key)
	}
	return strings.TrimSpace(value), nil
}
