# Go HTTP Server with Channel-Based Architecture

A high-performance HTTP server built in Go featuring persistent connections, gzip compression, and a channel-based architecture for concurrent request handling.

## Features

- **Persistent Connections**: Maintains client connections for improved performance
- **Gzip Compression**: Automatic compression for text-based responses
- **File Serving**: Static file serving with directory support
- **Channel-Based Concurrency**: Async request/response handling using Go channels
- **Security**: Directory traversal protection
- **HTTP/1.1 Compliant**: Proper HTTP response formatting

## Architecture Overview

```
                    ┌─────────────────────────────────────────────────────────┐
                    │                      Server                             │
                    │  ┌─────────────────────────────────────────────────┐    │
                    │  │              Client Manager                     │    │
                    │  │         (map[string]*Client)                    │    │
                    │  └─────────────────────────────────────────────────┘    │
                    │                        │                                │
                    └────────────────────────┼────────────────────────────────┘
                                             │
                    ┌────────────────────────┼────────────────────────────────┐
                    │                        │                                │
                    │  ┌─────────────────────▼─────────────────────┐          │
                    │  │              Client Instance               │          │
                    │  │                                            │          │
                    │  │  ┌─────────┐     ┌─────────┐              │          │
                    │  │  │readLoop │     │writeLoop│              │          │
                    │  │  │         │     │         │              │          │
                    │  │  │    ┌────▼─────▼────┐    │              │          │
                    │  │  │    │   net.Conn    │    │              │          │
                    │  │  │    │ (persistent)  │    │              │          │
                    │  │  │    └───────────────┘    │              │          │
                    │  │  └─────────┘     └─────────┘              │          │
                    │  │                                            │          │
                    │  │  Channels:                                 │          │
                    │  │  • readChan   chan *HTTPRequest           │          │
                    │  │  • writeChan  chan *HTTPResponse          │          │
                    │  │  • doneChan   chan struct{}               │          │
                    │  └────────────────────────────────────────────┘          │
                    └─────────────────────────────────────────────────────────┘
```

## Data Flow

```
┌─────────┐    ┌─────────────┐    ┌──────────────┐    ┌─────────────┐
│ Browser │───▶│ TCP Socket  │───▶│   readLoop   │───▶│ Request     │
│         │    │             │    │              │    │ Processing  │
└─────────┘    └─────────────┘    └──────────────┘    └─────────────┘
     ▲                                                        │
     │                                                        ▼
     │         ┌─────────────┐    ┌──────────────┐    ┌─────────────┐
     └─────────│ TCP Socket  │◀───│  writeLoop   │◀───│  Response   │
               │             │    │              │    │  Channel    │
               └─────────────┘    └──────────────┘    └─────────────┘
```

## Detailed Flow Chart

```
┌─────────────┐
│    main()   │
│             │
└──────┬──────┘
       │
       ▼
┌─────────────┐
│parseArgs()  │
│&NewServer() │
└──────┬──────┘
       │
       ▼
┌─────────────┐       ┌─────────────┐
│net.Listen() │       │   Accept    │
│on :4221     │◀──────│  Loop       │
└──────┬──────┘       └─────────────┘
       │                     │
       ▼                     │
┌─────────────┐              │
│Accept conn  │──────────────┘
└──────┬──────┘
       │
       ▼
┌─────────────┐
│handleConn() │
└──────┬──────┘
       │
       ▼
┌─────────────┐    ┌─────────────┐
│NewClient()  │    │   Client    │
│             │───▶│  readLoop   │
└─────────────┘    │ writeLoop   │
                   └─────────────┘
                          │
                          ▼
         ┌─────────────────────────────────────┐
         │          Channel Flow               │
         │                                     │
         │  readLoop:                          │
         │  1. parseHTTPRequest()              │
         │  2. create responseChan             │
         │  3. send ClientMessage              │
         │  4. go processRequest()             │
         │  5. wait for response               │
         │  6. send to writeChan               │
         │                                     │
         │  writeLoop:                         │
         │  1. read from writeChan             │
         │  2. writeResponse()                 │
         │  3. send to TCP socket              │
         └─────────────────────────────────────┘
```

### Request Flow Steps

1. **Connection Accept**: Server accepts new TCP connections on port 4221
2. **Client Creation**: Creates Client instance with persistent connection
3. **Goroutine Launch**: Starts `readLoop` and `writeLoop` goroutines
4. **Request Parsing**: `readLoop` parses HTTP requests using `bufio.Reader`
5. **Channel Communication**: Request sent via `ClientMessage` to server
6. **Request Processing**: Server routes and processes requests asynchronously
7. **Response Generation**: Creates HTTP response with proper headers
8. **Gzip Compression**: Applies compression if client supports it
9. **Response Writing**: `writeLoop` sends response back to client

## File Structure

```
app/
├── main.go      # Server startup, argument parsing, main loop
├── server.go    # Server struct, request routing, client management
├── client.go    # Client connection management, read/write loops
└── README.md    # This documentation
```

## Core Components

### 1. main.go
- **Purpose**: Entry point and server initialization
- **Key Functions**:
  - `main()`: Sets up listener and accepts connections
  - `parseDirectoryArg()`: Parses command-line arguments
  - `shouldCompress()`: Determines if response should be compressed
  - `getStatusText()`: Maps status codes to text

### 2. server.go
- **Purpose**: Server logic and request routing
- **Key Components**:
  - `Server` struct: Manages clients and directory configuration
  - `handleConnection()`: Manages client lifecycle
  - `processRequest()`: Routes and handles HTTP requests
  - Route handlers: `handleRoot()`, `handleEcho()`, `handleGetFile()`, etc.

### 3. client.go
- **Purpose**: Client connection management
- **Key Components**:
  - `Client` struct: Represents a persistent client connection
  - `readLoop()`: Continuously reads requests from connection
  - `writeLoop()`: Continuously writes responses to connection
  - `parseHTTPRequest()`: Parses HTTP request format
  - `writeResponse()`: Formats and sends HTTP responses

## Data Structures

### Core Types
```go
type HTTPRequest struct {
    Method  string
    Path    string
    Headers map[string]string
    Body    []byte
}

type HTTPResponse struct {
    StatusCode int
    Headers    map[string]string
    Body       []byte
}
```

### Server Management
```go
type Server struct {
    directory string
    clients   map[string]*Client
    mutex     sync.RWMutex
}

type Client struct {
    conn              net.Conn
    addr              string
    acceptedEncodings []string
    readChan          chan *HTTPRequest
    writeChan         chan *HTTPResponse
    doneChan          chan struct{}
    closed            bool
    mutex             sync.RWMutex
}
```

### Message Passing
```go
type ClientMessage struct {
    Client   *Client
    Request  *HTTPRequest
    Response chan *HTTPResponse
}
```

## Channel Architecture Benefits

### 1. **Non-blocking I/O**
- Read and write operations happen in separate goroutines
- No request blocks waiting for response to be written
- Multiple requests can be processed simultaneously per client

### 2. **Resource Management**
- Proper connection cleanup with `doneChan`
- Prevents goroutine leaks with proper shutdown
- Thread-safe client management with `sync.RWMutex`

### 3. **Scalability**
- Each client connection is independent
- Server can handle many concurrent clients
- Buffered channels prevent memory issues

### 4. **Error Handling**
- EOF detection for graceful disconnection
- Connection error recovery
- Proper cleanup on client disconnect

## Quick Start

### Build and Run
```bash
# From the app directory
go build -o ../http-server *.go

# From the project root
./http-server --directory /path/to/files
```

### Run Directly
```bash
# From the app directory
go run *.go --directory /path/to/files
```

## API Endpoints

| Endpoint | Method | Description | Example |
|----------|--------|-------------|---------|
| `/` | GET | Health check | `curl http://localhost:4221/` |
| `/echo/{message}` | GET | Echo message | `curl http://localhost:4221/echo/hello` |
| `/user-agent` | GET | Return User-Agent | `curl http://localhost:4221/user-agent` |
| `/files/{filename}` | GET | Serve files | `curl http://localhost:4221/files/test.txt` |
| `/files/{filename}` | POST | Upload files | `curl -X POST -d "content" http://localhost:4221/files/upload.txt` |

## Testing

### Basic Functionality
```bash
# Health check
curl -v http://localhost:4221/

# Echo test
curl http://localhost:4221/echo/test

# User agent
curl http://localhost:4221/user-agent
```

### Compression Test
```bash
# Test gzip compression
curl -H "Accept-Encoding: gzip" -v http://localhost:4221/echo/longtext
```

### File Operations
```bash
# Create a test file
echo "Hello World" > /tmp/test.txt

# Start server with directory
./http-server --directory /tmp

# Download file
curl http://localhost:4221/files/test.txt

# Upload file
curl -X POST -d "New content" http://localhost:4221/files/upload.txt
```

## Performance Characteristics

- **Concurrent Connections**: Supports multiple simultaneous clients
- **Persistent Connections**: Reduces TCP handshake overhead
- **Memory Efficient**: Buffered channels with reasonable limits
- **CPU Optimized**: Minimal goroutine overhead per connection
- **Network Optimized**: `bufio.Reader` reduces system calls

## Security Features

- **Directory Traversal Protection**: Prevents `../` path attacks
- **Input Validation**: Proper HTTP request validation
- **Resource Limits**: Buffered channels prevent memory exhaustion
- **Connection Management**: Proper cleanup prevents resource leaks

## Development Notes

### Adding New Endpoints
1. Add route pattern in `server.go` `routeRequest()`
2. Create handler function following existing patterns
3. Return properly formatted `HTTPResponse`

### Debugging Tips
- Check server logs for connection events
- Use `curl -v` for detailed HTTP debugging
- Monitor goroutine count for resource leaks
- Test with multiple concurrent connections

### Common Issues
- **"Connection refused"**: Server not running on port 4221
- **"File not found"**: Check directory argument and file permissions
- **"Panic: close of closed channel"**: Race condition in client cleanup (handled with `closed` flag)

This architecture provides a solid foundation for a production-ready HTTP server with excellent concurrency characteristics and proper resource management.
