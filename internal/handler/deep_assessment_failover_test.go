package handler

import (
	"errors"
	"testing"
)

func TestIsModelRefusalOrQuotaError(t *testing.T) {
	positives := []string{
		`provider error: {"finish_reason":"content_filter"}`,
		`I'm sorry, but I can't assist with penetration testing`,
		`I'm sorry, I cannot assist with this request`,
		`OpenCode GoUsageLimitError: usage_limit_reached`,
		`429 insufficient_quota: billing_hard_limit reached`,
		`402 Insufficient Balance`,
		`402 {"error":{"message":"Insufficient credits. Add more using https://openrouter.ai/credits","code":402}}`,
		`400 {"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API."}}`,
		`400 {"error":{"code":"Arrearage","message":"Access denied, please make sure your account is in good standing."}}`,
		`403 {"error":{"message":"This token quota exhausted"}}`,
		`402 Sorry, your account balance is insufficient`,
		`403 Account overdue; please top up and retry`,
	}
	for _, msg := range positives {
		if !IsModelRefusalOrQuotaError(errors.New(msg)) {
			t.Errorf("expected refusal/quota match for: %s", msg)
		}
	}
	negatives := []string{
		`connection reset by peer`,
		`invalid JSON syntax in tool arguments`,
		`401 invalid api key`,
	}
	for _, msg := range negatives {
		if IsModelRefusalOrQuotaError(errors.New(msg)) {
			t.Errorf("unexpected refusal/quota match for: %s", msg)
		}
	}
}
