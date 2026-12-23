package handler

import (
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/net/http/httpguts"
)

// Header names are case-insensitive. Never put an untrusted name or value in
// the error sent back to the settings page.
func validateChannelHeaders(headers map[string]string) error {
	seen := make(map[string]bool, len(headers))
	for name, value := range headers {
		if !httpguts.ValidHeaderFieldName(name) {
			return fmt.Errorf("无效的请求头名称")
		}
		key := strings.ToLower(name)
		if seen[key] {
			return fmt.Errorf("重复的请求头名称")
		}
		seen[key] = true
		if strings.TrimSpace(value) == "" || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return fmt.Errorf("请求头值不能为空或包含控制字符")
		}
		if strings.Contains(value, maskedSecret) && value != maskedSecret {
			return fmt.Errorf("无效的请求头凭据占位符")
		}
	}
	return nil
}

// The config tree uses map[string]any, while channel edits use map[string]string.
// A mask can only refer to one unambiguous value on the same channel.
func storedHeaderValue[T any](stored map[string]T, name string) (string, error) {
	var found string
	count := 0
	for oldName, oldValue := range stored {
		if strings.EqualFold(strings.TrimSpace(oldName), strings.TrimSpace(name)) {
			found, _ = any(oldValue).(string)
			count++
		}
	}
	if count != 1 || strings.TrimSpace(found) == "" || strings.Contains(found, maskedSecret) || strings.IndexFunc(found, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("没有唯一的已保存请求头凭据，请填写新的值")
	}
	return found, nil
}

// Any private header name may carry a credential. A fixed list such as
// Authorization/X-Api-Key cannot safely classify a user-defined header map.
func transformHeaderSecrets(headers, stored map[string]interface{}, restoring bool) error {
	seen := map[string]bool{}
	for name, value := range headers {
		key := strings.ToLower(strings.TrimSpace(name))
		if restoring && seen[key] {
			return fmt.Errorf("重复的请求头名称")
		}
		seen[key] = true
		text, ok := value.(string)
		if !ok {
			continue
		}
		if !restoring {
			if text != "" {
				headers[name] = maskedSecret
			}
			continue
		}
		if text != maskedSecret {
			continue
		}
		found, err := storedHeaderValue(stored, name)
		if err != nil {
			return err
		}
		headers[name] = found
	}
	return nil
}
