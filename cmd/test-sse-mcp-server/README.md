# SSE MCP Test Server

This is a test server for verifying external MCP functionality in SSE mode.

## Usage

### 1. Start the test server

```bash
cd cmd/test-sse-mcp-server
go run main.go
```

The server starts on `http://127.0.0.1:8082` and exposes the following endpoints:
- `GET /sse` - SSE event stream endpoint
- `POST /message` - message receiving endpoint

### 2. Add the configuration in CyberStrikeAI

Add an external MCP configuration in the Web UI using the following JSON:

```json
{
  "test-sse-mcp": {
    "transport": "sse",
    "url": "http://127.0.0.1:8082/sse",
    "description": "SSE MCP test server",
    "timeout": 30
  }
}
```

### 3. Test the functionality

The test server provides two test tools:

1. **test_echo** - Echoes the input text
   - Parameter: `text` (string) - The text to echo

2. **test_add** - Adds two numbers
   - Parameter: `a` (number) - The first number
   - Parameter: `b` (number) - The second number

## How it works

1. The client establishes an SSE connection via `GET /sse` to receive events pushed by the server.
2. The client sends MCP protocol messages via `POST /message`.
3. The server processes the messages and pushes responses over the SSE connection.

## Logs

The server outputs the following logs:
- SSE client connect/disconnect
- Received requests (method name and ID)
- Tool call details
