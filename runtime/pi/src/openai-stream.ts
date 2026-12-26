// Some Chat Completions gateways send [DONE] without a finish_reason. Pi
// deliberately rejects bare EOF; retain that check and only repair an explicit
// terminal marker after text. Tool calls, refusals and provider errors must keep
// their original completion/error semantics.
const MAX_EVENT_CHARS = 1024 * 1024;

export function withOpenAITextStreamCompatibility(upstream: typeof fetch): typeof fetch {
  return async (input, init) => {
    const response = await upstream(input, init);
    if (!response.ok || !response.body ||
        response.headers.get("content-type")?.split(";", 1)[0].trim().toLowerCase() !== "text/event-stream") {
      return response;
    }

    const decoder = new TextDecoder();
    const encoder = new TextEncoder();
    let buffer = "";
    let scan = 0;
    let frame = "";
    let data: string[] = [];
    let event = "";
    let passthrough = false;
    let hasText = false;
    let hasFinish = false;
    let unsafe = false;
    let done = false;
    let responseId: string | undefined;

    const terminal = (): string => {
      const value = data.join("\n");
      if (!value) return "";
      if (event && event !== "message") unsafe = true;
      if (value === "[DONE]") {
        const repair = !done && !unsafe && !hasFinish && hasText;
        done = true;
        if (!repair) return "";
        hasFinish = true;
        return "data: " + JSON.stringify({
          id: responseId,
          object: "chat.completion.chunk",
          choices: [{ index: 0, delta: {}, finish_reason: "stop" }],
          _cyberstrike_compat: "done_without_finish_reason",
        }) + "\n\n";
      }
      try {
        const chunk = JSON.parse(value);
        if (!chunk || typeof chunk !== "object" || chunk.error || !Array.isArray(chunk.choices)) {
          unsafe = true;
          return "";
        }
        if (typeof chunk.id === "string") responseId ??= chunk.id;
        // Pi consumes the first choice; never infer success for multiple choices.
        if (chunk.choices.length > 1) unsafe = true;
        const choice = chunk.choices[0];
        if (!choice) return ""; // Trailing usage-only event.
        if (choice.index !== 0) unsafe = true;
        // Vendor-native reasons may carry truncation/filtering information even
        // when the OpenAI finish_reason is absent. Ignore empty-string placeholders.
        const hasNativeFinishReason = choice.native_finish_reason != null &&
          (typeof choice.native_finish_reason !== "string" || choice.native_finish_reason.trim() !== "");
        if (choice.error || hasNativeFinishReason) unsafe = true;
        if (choice.finish_reason) hasFinish = true;
        const delta = choice.delta;
        if (!delta || typeof delta !== "object" || choice.message) unsafe = true;
        const hasToolCalls = Array.isArray(delta?.tool_calls) ? delta.tool_calls.length > 0 : delta?.tool_calls != null;
        if (hasToolCalls || delta?.function_call != null || delta?.refusal) unsafe = true;
        if (delta?.content != null && typeof delta.content !== "string") unsafe = true;
        if (typeof delta?.content === "string" && delta.content.trim()) hasText = true;
      } catch {
        unsafe = true; // Leave malformed events to the SDK's own error handling.
      }
      return "";
    };

    const transform = new TransformStream<Uint8Array, Uint8Array>({
      transform(bytes, controller) {
        if (passthrough) { controller.enqueue(encoder.encode(decoder.decode(bytes, { stream: true }))); return; }
        buffer += decoder.decode(bytes, { stream: true });
        while (scan < buffer.length) {
          const char = buffer[scan];
          if (char !== "\r" && char !== "\n") { scan++; continue; }
          // A CRLF may be split between network chunks.
          if (char === "\r" && scan + 1 === buffer.length) break;
          const end = scan + (char === "\r" && buffer[scan + 1] === "\n" ? 2 : 1);
          const line = buffer.slice(0, scan);
          frame += buffer.slice(0, end);
          buffer = buffer.slice(end);
          scan = 0;
          if (frame.length > MAX_EVENT_CHARS) break;
          if (!line) {
            controller.enqueue(encoder.encode(terminal() + frame));
            frame = "";
            data = [];
            event = "";
          } else {
            const colon = line.indexOf(":");
            const field = colon < 0 ? line : line.slice(0, colon);
            let value = colon < 0 ? "" : line.slice(colon + 1);
            if (value.startsWith(" ")) value = value.slice(1);
            if (field === "data") data.push(value);
            if (field === "event") event = value;
          }
        }
        if (frame.length + buffer.length > MAX_EVENT_CHARS) {
          // Bound compatibility buffering without rejecting otherwise valid SDK
          // responses. After an oversized event the original strict check wins.
          controller.enqueue(encoder.encode(frame + buffer));
          passthrough = true;
          frame = buffer = "";
          data = [];
        }
      },
      flush(controller) {
        buffer += decoder.decode();
        // A trailing CR is itself a line ending; only a second, empty line
        // dispatches the event (a single data-line terminator remains incomplete).
        if (!passthrough && buffer === "\r") {
          controller.enqueue(encoder.encode(terminal() + frame + buffer));
          return;
        }
        // EOF is never an inferred finish, including an unterminated SSE event.
        const tail = frame + buffer;
        if (tail) controller.enqueue(encoder.encode(tail));
      },
    });
    const headers = new Headers(response.headers);
    headers.delete("content-length");
    headers.delete("content-encoding");
    return new Response(response.body.pipeThrough(transform), {
      status: response.status, statusText: response.statusText, headers,
    });
  };
}
