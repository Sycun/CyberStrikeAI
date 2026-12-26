import assert from "node:assert/strict";
import { test } from "node:test";
import { streamSimple } from "@earendil-works/pi-ai/api/openai-completions";
import { normalizeContext } from "@earendil-works/pi-ai/utils/transcript";
import { withOpenAITextStreamCompatibility } from "../dist/openai-stream.js";

const encoder = new TextEncoder();
const model = {
  id: "fixture", name: "fixture", api: "openai-completions", provider: "fixture",
  baseUrl: "http://fixture.invalid/v1", reasoning: false, input: ["text"],
  contextWindow: 32000, maxTokens: 1024,
  cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
};
const context = normalizeContext({ messages: [{ role: "user", content: "Say hello", timestamp: 0 }] });
const frame = (delta, finish_reason = null) => "data: " + JSON.stringify({
  id: "fixture", choices: [{ index: 0, delta, finish_reason }],
}) + "\n\n";
const text = frame({ role: "assistant", content: "你好🌍" });
const done = "data: [DONE]\n\n";

function response(body, chunkSize = 0) {
  const bytes = encoder.encode(body);
  let offset = 0;
  return new Response(new ReadableStream({
    pull(controller) {
      if (offset === bytes.length) { controller.close(); return; }
      const end = Math.min(offset + (chunkSize || bytes.length), bytes.length);
      controller.enqueue(bytes.slice(offset, end));
      offset = end;
    },
  }), { headers: { "content-type": "text/event-stream; charset=utf-8", "x-request-id": "fixture" } });
}

async function answer(body, chunkSize = 0) {
  return streamSimple(model, context, {
    apiKey: "fixture-key", maxRetries: 0,
    fetch: withOpenAITextStreamCompatibility(async () => response(body, chunkSize)),
  }).result();
}

test("DONE-only text completion survives fragmented UTF-8, SSE fields and all line endings", async () => {
  const body = ": heartbeat\n\nevent: message\nid: ignored\n" + text +
    'data: {"id":"fixture","choices":[{"index":0,"delta":{"content":"！","tool_calls":[]},"finish_reason":null,"native_finish_reason":""}]}\n\n' +
    'data: {"choices":[],\ndata: "usage":{"prompt_tokens":5,"completion_tokens":3}}\n\n' + done;
  for (const ending of ["\n", "\r\n", "\r"]) {
    for (const size of [0, 1, 7]) {
      const result = await answer(body.replaceAll("\n", ending), size);
      assert.equal(result.stopReason, "stop", result.errorMessage);
      assert.equal(result.content[0].text, "你好🌍！");
      assert.equal(result.usage.totalTokens, 8);
    }
  }
});

test("explicit stop, length and provider failure reasons are preserved", async () => {
  for (const reason of ["stop", "length", "content_filter", "network_error"]) {
    const body = text + frame({}, reason) + done;
    const fetch = withOpenAITextStreamCompatibility(async () => response(body));
    assert.equal(await (await fetch("http://fixture.invalid")).text(), body);
    const result = await answer(body);
    assert.equal(result.stopReason, ["stop", "length"].includes(reason) ? reason : "error");
    if (result.stopReason === "error") assert.match(result.errorMessage, new RegExp(reason));
  }
});

test("EOF, empty, reasoning-only, refusal and tool-call streams cannot acquire a synthetic finish", async () => {
  const call = { tool_calls: [{ index: 0, id: "echo-1", type: "function", function: { name: "echo", arguments: '{"text":"hi"}' } }] };
  for (const body of [
    text,
    text + "data: [DONE]",
    text + "data: [DONE]\n",
    done,
    frame({ role: "assistant" }) + done,
    frame({ reasoning_content: "thinking" }) + done,
    text + frame({ refusal: "refused" }) + done,
    text + frame(call) + done,
    text + frame({ function_call: { name: "echo", arguments: "{}" } }) + done,
    text + 'data: {"choices":[{"index":1,"delta":{}}]}\n\n' + done,
    text + 'data: {"choices":[{"index":0,"delta":{},"native_finish_reason":"max_tokens"}]}\n\n' + done,
    text + 'data: {"choices":[{"index":0,"delta":{},"error":{"message":"gateway failure"}}]}\n\n' + done,
    text + 'data: {"error":{"message":"gateway failure"}}\n\n' + done,
    text + 'event: error\ndata: {"message":"gateway failure"}\n\n' + done,
    text + 'data: {invalid json}\n\n' + done,
  ]) {
    const fetch = withOpenAITextStreamCompatibility(async () => response(body, 7));
    assert.equal(await (await fetch("http://fixture.invalid")).text(), body);
    const result = await answer(body, 7);
    assert.equal(result.stopReason, "error", JSON.stringify(result));
  }
});

test("valid tool-call streams remain unchanged", async () => {
  const body = frame({ tool_calls: [{ index: 0, id: "echo-1", type: "function", function: { name: "echo", arguments: "{}" } }] }) + frame({}, "tool_calls") + done;
  const fetch = withOpenAITextStreamCompatibility(async () => response(body));
  assert.equal(await (await fetch("http://fixture.invalid")).text(), body);
  const result = await answer(body);
  assert.equal(result.stopReason, "toolUse");
  assert.equal(result.content[0].name, "echo");
});

test("non-SSE and HTTP error responses retain their original objects and request options", async () => {
  for (const [status, contentType] of [[200, "application/json"], [502, "text/event-stream"]]) {
    const original = new Response('{"error":"fixture"}', { status, headers: { "content-type": contentType } });
    const options = { method: "POST", body: "fixture", signal: new AbortController().signal };
    const fetch = withOpenAITextStreamCompatibility(async (input, init) => {
      assert.equal(input, "http://fixture.invalid");
      assert.equal(init, options);
      return original;
    });
    assert.equal(await fetch("http://fixture.invalid", options), original);
  }
});

test("text is delivered before stream closure and consumer cancellation reaches the source", async () => {
  let cancelReason;
  const original = new Response(new ReadableStream({
    start(controller) { controller.enqueue(encoder.encode(text)); },
    cancel(reason) { cancelReason = reason; },
  }), { headers: { "content-type": "text/event-stream", "x-request-id": "fixture" } });
  const fetch = withOpenAITextStreamCompatibility(async () => original);
  const wrapped = await fetch("http://fixture.invalid");
  assert.equal(wrapped.headers.get("x-request-id"), "fixture");
  const reader = wrapped.body.getReader();
  assert.equal(new TextDecoder().decode((await reader.read()).value), text);
  await reader.cancel("user canceled");
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(cancelReason, "user canceled");
});

test("body read failures remain errors even after some text has arrived", async () => {
  let pulls = 0;
  const fetch = withOpenAITextStreamCompatibility(async () => new Response(new ReadableStream({
    pull(controller) {
      if (pulls++ === 0) controller.enqueue(encoder.encode(text));
      else controller.error(new Error("fixture socket closed"));
    },
  }), { headers: { "content-type": "text/event-stream" } }));
  const result = await streamSimple(model, context, { apiKey: "fixture", maxRetries: 0, fetch }).result();
  assert.equal(result.stopReason, "error");
  assert.match(result.errorMessage, /fixture socket closed/);
});

test("oversized events fall back to the original strict stream without corrupting UTF-8", async () => {
  const body = frame({ content: "a".repeat(1024 * 1024) + "🌍你好" }) + done;
  const bytes = encoder.encode(body);
  const split = bytes.indexOf(0xf0) + 1;
  const original = new Response(new ReadableStream({
    start(controller) {
      controller.enqueue(bytes.slice(0, split));
      controller.enqueue(bytes.slice(split));
      controller.close();
    },
  }), { headers: { "content-type": "text/event-stream" } });
  const fetch = withOpenAITextStreamCompatibility(async () => original);
  assert.equal(await (await fetch("http://fixture.invalid")).text(), body);
});
