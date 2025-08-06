# Go HTTP Server with Channel-Based Architecture

A high-performance HTTP server built in Go featuring persistent connections, gzip compression, and a channel-based architecture for concurrent request handling with proper connection lifecycle management.

## Features

- **Persistent Connections**: Maintains client connections for improved performance
- **Gzip Compression**: Automatic compression for text-based responses
- **File Serving**: Static file serving with directory support
- **Channel-Based Concurrency**: Async request/response handling using Go channels
- **Security**: Directory traversal protection and request size limits
- **HTTP/1.1 Compliant**: Proper HTTP response formatting with Connection: close support
- **Graceful Shutdown**: Proper connection cleanup and resource management
- **Error Recovery**: Client-side protocol error handling with immediate feedback

## Architecture Overview

```
                    ┌─────────────────────────────────────────────────────────┐
                    │                      Server                             │
                    │  ┌─────────────────────────────────────────────────┐    │
                    │  │           Client Manager                        │    │
                    │  │      sync.Map[string]*Client                    │    │
                    │  │    (Thread-safe client tracking)               │    │
                    │  └─────────────────────────────────────────────────┘    │
                    │                        │                                │
                    │                        │ handleConnection()             │
                    │                        ▼                                │
                    └────────────────────────┼────────────────────────────────┘
                                             │
                    ┌────────────────────────┼────────────────────────────────┐
                    │                   Client Instance                       │
                    │                  (Persistent Connection)                │
                    │                                                         │
                    │  ┌─────────────┐              ┌─────────────┐          │
                    │  │  readLoop   │              │ writeLoop   │          │
                    │  │ (goroutine) │              │(goroutine)  │          │
                    │  │             │              │             │          │
                    │  │ ┌─────────┐ │              │ ┌─────────┐ │          │
                    │  │ │ doneChan│ │              │ │ doneChan│ │          │
                    │  │ │ listen  │ │              │ │ listen  │ │          │
                    │  │ └─────────┘ │              │ └─────────┘ │          │
                    │  └─────────────┘              └─────────────┘          │
                    │           │                            ▲               │
                    │           │ parseHTTPRequest()         │               │
                    │           ▼                            │               │
                    │  ┌─────────────────────────────────────┼─────────────┐ │
                    │  │            Channel System           │             │ │
                    │  │                                     │             │ │
                    │  │  readChan  ──► ClientMessage ──► writeChan        │ │
                    │  │     ▲              │                 │             │ │
                    │  │     │              ▼                 ▼             │ │
                    │  │  request      processRequest()    response         │ │
                    │  │   parsing         (server)        writing          │ │
                    │  │                                                    │ │
                    │  │  doneChan ──────► cleanup() ◄──── Connection       │ │
                    │  │     │               │               Close           │ │
                    │  │     └─── graceful shutdown ─────────┘               │ │
                    │  └─────────────────────────────────────────────────────┘ │
                    │                                                         │
                    │  net.Conn (persistent TCP connection)                   │
                    └─────────────────────────────────────────────────────────┘
```

## Enhanced Data Flow

```
┌─────────────┐    ┌─────────────┐    ┌──────────────┐    ┌─────────────┐
│   Browser   │───▶│ TCP Socket  │───▶│  readLoop    │───▶│ HTTP Parser │
│   Client    │    │(persistent) │    │ (goroutine)  │    │   + Error   │
└─────────────┘    └─────────────┘    └──────────────┘    │  Handling   │
     ▲   │                                   │            └─────────────┘
     │   │                                   ▼                   │
     │   │              ┌─────────────────────────────────────────┼──────┐
     │   │              │        Channel Communication            │      │
     │   │              │                                         ▼      │
     │   │              │  ┌─────────────┐   ┌─────────────┐  ┌──────┐   │
     │   │              │  │ClientMessage│──▶│   Server    │  │Error │   │
     │   │              │  │   Queue     │   │ Processing  │  │ Resp │   │
     │   │              │  └─────────────┘   └─────────────┘  └──────┘   │
     │   │              │         │                 │           │       │
     │   │              │         ▼                 ▼           ▼       │
     │   │              │  ┌─────────────┐   ┌─────────────┐  ┌──────┐   │
     │   │              │  │ responseChan│   │ Compression │  │ 400  │   │
     │   │              │  │  (per req)  │   │   + Gzip    │  │ 413  │   │
     │   │              │  └─────────────┘   └─────────────┘  └──────┘   │
     │   │              └─────────────────────┼─────────────────────────┘
     │   │                                    ▼
     │   │              ┌──────────────┐    ┌─────────────┐
     │   └──────────────│  writeLoop   │◀───│ writeChan   │
     │                  │ (goroutine)  │    │   Queue     │
     │                  └──────────────┘    └─────────────┘
     │                         │
     │                         ▼
     │              ┌──────────────────────────────────────┐
     │              │      Response Writing                │
     │              │                                      │
     │              │  1. HTTP Status Line                 │
     │              │  2. Headers (+ Connection: close)    │
     │              │  3. Body                             │
     │              │  4. Connection Management            │
     │              └──────────────────────────────────────┘
     │                         │
     │                         ▼
     │              ┌──────────────────────────────────────┐
     │              │   Connection Lifecycle Check         │
     │              │                                      │
     │              │  if "Connection: close":             │
     │              │    go cleanup()                      │
     │              │    -> close(doneChan)                │
     │              │    -> conn.Close()                   │
     │              │    -> server.removeClient()          │
     │              └──────────────────────────────────────┘
     │                         │
     └─────────────────────────┘
```

## Detailed Request/Response Flow

```
1. Connection Establishment
   ┌─────────────────────────────────────────────────────────────────────┐
   │ TCP Accept → NewClient() → Start readLoop & writeLoop goroutines    │
   └─────────────────────────────────────────────────────────────────────┘
                                    │
                                    ▼
2. Request Processing Pipeline
   ┌─────────────────────────────────────────────────────────────────────┐
   │ readLoop:                                                           │
   │   1. parseHTTPRequest() ──► validate protocol                      │
   │   2. Handle parsing errors ──► immediate error response             │
   │   3. Check request limits ──► 413 if too large                     │
   │   4. Create responseChan ──► unique channel per request             │
   │   5. Send ClientMessage ──► to server processing                    │
   │   6. Wait for response ──► async via channels                       │
   │   7. Queue to writeChan ──► for response writing                    │
   └─────────────────────────────────────────────────────────────────────┘
                                    │
                                    ▼
3. Server Business Logic
   ┌─────────────────────────────────────────────────────────────────────┐
   │ processRequest():                                                   │
   │   1. Route request ──► /echo, /files, /user-agent, etc.            │
   │   2. Generate response ──► business logic                           │
   │   3. Check Connection header ──► add "Connection: close" if needed  │
   │   4. Apply compression ──► gzip if supported                        │
   │   5. Send response ──► back via responseChan                        │
   └─────────────────────────────────────────────────────────────────────┘
                                    │
                                    ▼
4. Response Writing & Cleanup
   ┌─────────────────────────────────────────────────────────────────────┐
   │ writeLoop:                                                          │
   │   1. Read from writeChan ──► get response to write                  │
   │   2. Format HTTP response ──► status, headers, body                 │
   │   3. Write to TCP connection ──► send to client                     │
   │   4. Check Connection header ──► if "close", trigger cleanup        │
   │   5. cleanup() if needed ──► close doneChan, conn, remove client    │
   └─────────────────────────────────────────────────────────────────────┘
                                    │
                                    ▼
5. Graceful Shutdown (if Connection: close)
   ┌─────────────────────────────────────────────────────────────────────┐
   │ cleanup():                                                          │
   │   1. Set c.closed = true ──► prevent new operations                 │
   │   2. close(doneChan) ──► signal all goroutines                      │
   │   3. conn.Close() ──► close TCP connection                          │
   │   4. server.removeClient() ──► remove from server tracking          │
   │   → readLoop and writeLoop exit gracefully                          │
   └─────────────────────────────────────────────────────────────────────┘
```

## Connection Lifecycle Management

```
┌─────────────────────────────────────────────────────────────────────────┐
│                      Connection States                                  │
├─────────────────────────────────────────────────────────────────────────┤
│                                                                         │
│  NEW ──► ACTIVE ──► PROCESSING ──► RESPONDING ──► [CLOSING] ──► CLOSED  │
│   │        │           │             │              │           │      │
│   │        │           │             │              │           │      │
│   ▼        ▼           ▼             ▼              ▼           ▼      │
│                                                                         │
│  Accept   Start       Parse        Generate        Write      Cleanup   │
│  TCP      goroutines  requests     responses       responses  resources │
│  conn     readLoop    validate     compress        format     close     │
│           writeLoop   headers      apply logic     send       channels  │
│                       check size   route paths     check      remove    │
│                       error handle business        errors     client    │
│                                                                         │
│                    ┌─────────────────────────────────────────┐          │
│                    │          Error Handling                 │          │
│                    │                                         │          │
│                    │  Protocol Errors (400) ──► immediate    │          │
│                    │  Size Limits (413) ──► immediate        │          │
│                    │  Parse Errors ──► error response        │          │
│                    │  Connection Errors ──► cleanup          │          │
│                    │  EOF ──► graceful disconnect            │          │
│                    └─────────────────────────────────────────┘          │
│                                                                         │
└─────────────────────────────────────────────────────────────────────────┘
```

## File Structure

```
app/
├── main.go      # Server startup, argument parsing, shared utilities
├── server.go    # Server struct, request routing, business logic
├── client.go    # Client connection management, protocol handling
└── README.md    # This comprehensive documentation
```

## Core Components Deep Dive

### 1. main.go - Server Foundation
```go
// Key responsibilities:
• Server initialization and configuration
• Command-line argument parsing (--directory)
• TCP listener setup and connection acceptance
• Shared utility functions (getStatusText, shouldCompress)
• Process lifecycle management
```

### 2. server.go - Business Logic Layer
```go
// Key responsibilities:
• Client lifecycle management (handleConnection, removeClient)
• Request routing and dispatching (routeRequest)
• HTTP method handlers (GET/POST /files, /echo, /user-agent)
• Request processing coordination (processRequest)
• Security validation (directory traversal protection)
• Response generation and compression decisions
```

### 3. client.go - Protocol & I/O Layer
```go
// Key responsibilities:
• Persistent connection management (updateConnection, cleanup)
• HTTP protocol parsing (parseHTTPRequest)
• Request validation and error handling
• Response formatting and writing (writeResponse)
• Connection lifecycle (doneChan coordination)
• Gzip compression implementation
• Error response generation (writeErrorResponse)
```

## Data Structures

### Core HTTP Types
```go
type HTTPRequest struct {
    Method  string                // GET, POST, etc.
    Path    string                // /echo/hello, /files/test.txt
    Headers map[string]string     // Accept-Encoding, Content-Length, etc.
    Body    []byte                // Request body for POST requests
}

type HTTPResponse struct {
    StatusCode int                // 200, 404, 500, etc.
    Headers    map[string]string  // Content-Type, Content-Encoding, etc.
    Body       []byte             // Response body (compressed if applicable)
}
```

### Server Architecture
```go
type Server struct {
    directory string                    // File serving directory
    clients   map[string]*Client        // Active client connections
    mutex     sync.RWMutex             // Thread-safe client management
}

type Client struct {
    conn              net.Conn          // Persistent TCP connection
    addr              string            // Client address for logging
    acceptedEncodings []string          // Supported compressions (gzip)
    readChan          chan *HTTPRequest // Request queue (buffered: 10)
    writeChan         chan *HTTPResponse// Response queue (buffered: 10)
    doneChan          chan struct{}     // Shutdown coordination
    closed            bool              // Connection state flag
    mutex             sync.RWMutex      // Thread-safe state access
}
```

### Message Passing
```go
type ClientMessage struct {
    Client   *Client                    // Source client reference
    Request  *HTTPRequest               // Parsed HTTP request
    Response chan *HTTPResponse         // Per-request response channel
}
```

## Channel Architecture Benefits

### 1. **Non-blocking Concurrent Processing**
```go
// Multiple requests processed simultaneously per client
readLoop:  Parse Req1 → Parse Req2 → Parse Req3 (concurrent)
server:    Process Req1 → Process Req2 → Process Req3 (concurrent)
writeLoop: Write Resp1 → Write Resp2 → Write Resp3 (sequential)
```

### 2. **Resource Management & Graceful Shutdown**
```go
// doneChan coordinates all goroutines
cleanup() → close(doneChan) → {readLoop, writeLoop} exit gracefully
```

### 3. **Error Isolation & Recovery**
```go
// Protocol errors handled at client level
parseError → writeErrorResponse(400) → continue processing
// Business errors handled at server level  
fileNotFound → return 404 response → continue processing
```

### 4. **Scalability & Performance**
```go
// Each client is independent
Client1: readLoop + writeLoop + channels
Client2: readLoop + writeLoop + channels  
ClientN: readLoop + writeLoop + channels
// No blocking between clients
```

## Protocol Features

### Connection Management
- **Persistent Connections**: HTTP/1.1 keep-alive by default
- **Graceful Close**: `Connection: close` header support
- **Resource Cleanup**: Automatic cleanup on disconnect
- **Reconnection Handling**: Client address-based connection reuse

### Compression Support
```go
// Automatic gzip compression
Accept-Encoding: gzip → Content-Encoding: gzip (if text/* or application/json)
```

### Error Handling Hierarchy
```go
// Client Level (Protocol)
400 Bad Request     → malformed HTTP
413 Entity Too Large → request body > 10MB
400 Bad Request     → invalid Content-Length

// Server Level (Business Logic)  
404 Not Found       → file doesn't exist
400 Bad Request     → invalid file path
500 Internal Error  → file write failure
```

## API Endpoints

| Endpoint | Method | Description | Features |
|----------|--------|-------------|----------|
| `/` | GET | Health check | Basic connectivity test |
| `/echo/{message}` | GET | Echo service | Message reflection, compression |
| `/user-agent` | GET | User-Agent header | Client identification |
| `/files/{filename}` | GET | File serving | Static content, security validation |
| `/files/{filename}` | POST | File upload | Content persistence, size limits |

## Configuration

### Command Line Arguments
```bash
--directory <path>    # File serving directory (default: current directory)
```

### Built-in Limits
```go
const maxBodySize = 10 * 1024 * 1024  // 10MB request body limit
const channelBuffer = 10              // Request/response queue size
```

## Testing Examples

### Basic Functionality
```bash
# Health check
curl -v http://localhost:4221/

# Echo with compression
curl -H "Accept-Encoding: gzip" http://localhost:4221/echo/hello

# User agent detection
curl -A "MyCustomAgent/1.0" http://localhost:4221/user-agent
```

### File Operations
```bash
# Start server with custom directory
./http-server --directory /tmp

# Download file
curl http://localhost:4221/files/test.txt

# Upload file
curl -X POST -d "Hello World" http://localhost:4221/files/upload.txt

# Test file not found
curl -v http://localhost:4221/files/nonexistent.txt
```

### Connection Management
```bash
# Test persistent connection
curl -v http://localhost:4221/echo/test1
curl -v http://localhost:4221/echo/test2  # Same connection

# Test connection close
curl -H "Connection: close" -v http://localhost:4221/echo/close
```

### Error Conditions
```bash
# Test malformed request (manual telnet)
telnet localhost 4221
> INVALID REQUEST LINE
< HTTP/1.1 400 Bad Request

# Test oversized request
curl -X POST -d "$(head -c 11000000 /dev/zero)" http://localhost:4221/files/large
< HTTP/1.1 413 Request Entity Too Large
```

## Performance Characteristics

- **Concurrent Clients**: Unlimited (memory permitting)
- **Requests per Client**: Concurrent processing via channels
- **Memory Efficiency**: Buffered channels with size limits
- **CPU Optimized**: Minimal goroutine overhead per connection
- **Network Optimized**: `bufio.Reader` reduces system calls
- **Resource Management**: Automatic cleanup prevents leaks

## Security Features

- **Directory Traversal Protection**: Blocks `../` path attacks
- **Request Size Limits**: 10MB body size limit
- **Input Validation**: HTTP protocol compliance checking
- **Resource Limits**: Buffered channels prevent memory exhaustion
- **Connection Management**: Proper cleanup prevents resource leaks
- **Error Boundaries**: Client errors don't affect other clients

## Development & Extension

### Adding New Endpoints
1. Add route pattern in `server.go` `routeRequest()`
2. Create handler function following existing patterns
3. Return properly formatted `HTTPResponse`

### Error Handling Guidelines
- **Protocol errors**: Handle in `client.go` with immediate response
- **Business errors**: Handle in `server.go` with proper HTTP status
- **Always use proper HTTP status codes**

### Performance Tuning
- Adjust channel buffer sizes for different workloads
- Modify request size limits based on requirements
- Add connection pooling for high-concurrency scenarios

This architecture provides a robust foundation for a production-ready HTTP server with excellent concurrency characteristics, proper resource management, and comprehensive error handling.
