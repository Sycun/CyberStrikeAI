package openai

// SSEAccumulatedKey is the field in SSE progress event data holding the server-authoritative snapshot of the accumulated streamed text.
// The frontend should prefer this field for updating the buffer to avoid re-normalizing deltas and duplicating text.
const SSEAccumulatedKey = "accumulated"

// WithSSEAccumulated attaches the current accumulated streamed text (authoritative snapshot) to progress data.
func WithSSEAccumulated(data map[string]interface{}, accumulated string) map[string]interface{} {
	if data == nil {
		data = make(map[string]interface{}, 1)
	}
	data[SSEAccumulatedKey] = accumulated
	return data
}
