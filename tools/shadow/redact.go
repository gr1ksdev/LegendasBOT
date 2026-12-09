package main

import (
	"encoding/json"
	"regexp"
)

// sensitiveKey matches JSON keys whose values must never be persisted in
// recorded updates (credentials, phone numbers, payment identifiers).
var sensitiveKey = regexp.MustCompile(`(?i)(phone_number|password|secret|token|charge_id|provider_payment|authorization)`)

// RedactJSON removes sensitive values from a Telegram update while keeping
// the structure needed to replay it.
func RedactJSON(data []byte) ([]byte, error) {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	value = redactValue(value)
	return json.Marshal(value)
}

func redactValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		for key, child := range typed {
			if sensitiveKey.MatchString(key) {
				typed[key] = "<redacted>"
				continue
			}
			typed[key] = redactValue(child)
		}
		return typed
	case []any:
		for i := range typed {
			typed[i] = redactValue(typed[i])
		}
		return typed
	default:
		return v
	}
}
