package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
)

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

func NewClient(conn net.Conn) *Client {
	return &Client{
		conn:      conn,
		addr:      conn.RemoteAddr().String(),
		readChan:  make(chan *HTTPRequest, 10),
		writeChan: make(chan *HTTPResponse, 10),
		doneChan:  make(chan struct{}),
	}
}

func (c *Client) updateConnection(conn net.Conn) {
	if c.isClosed() {
		conn.Close() // Close the new connection if client is already closed
		return
	}

	c.mutex.Lock()
	defer c.mutex.Unlock()

	// Double-check after acquiring lock
	if c.closed {
		conn.Close()
		return
	}

	if c.conn != nil {
		c.conn.Close()
	}
	c.conn = conn
}

// Read loop: continuously read requests from connection
func (c *Client) readLoop(server *Server) {
	defer func() {
		c.cleanup()
		server.removeClient(c.addr)
	}()

	for {
		select {
		case <-c.doneChan:
			return
		default:
			// Quick check before heavy operations
			if c.isClosed() {
				return
			}

			request, err := c.parseHTTPRequest()
			if err != nil {
				if err == io.EOF {
					fmt.Printf("Client %s disconnected\n", c.addr)
				} else {
					fmt.Printf("Error parsing request from %s: %v\n", c.addr, err)
					// Send 400 Bad Request for parsing errors
					c.writeErrorResponse(400, "Bad Request: Invalid HTTP format")
				}
				return
			}

			// Create response channel for this request
			responseChan := make(chan *HTTPResponse, 1)

			// Send to server for processing
			clientMsg := &ClientMessage{
				Client:   c,
				Request:  request,
				Response: responseChan,
			}

			// Process request (could be sent to a worker pool)
			go server.processRequest(clientMsg)

			// Wait for response and send to write channel
			go func() {
				select {
				case response := <-responseChan:
					select {
					case c.writeChan <- response:
						// Successfully queued for writing
					case <-c.doneChan:
						return // Client shutdown during queuing
					}
				case <-c.doneChan:
					return // Client is shutting down
				}
			}()
		}
	}
}

// Write loop: continuously write responses to connection
func (c *Client) writeLoop() {
	defer c.cleanup()

	for {
		select {
		case response := <-c.writeChan:
			if err := c.writeResponse(response); err != nil {
				fmt.Printf("Error writing response to %s: %v\n", c.addr, err)
				return
			}

		case <-c.doneChan:
			return
		}
	}
}

func (c *Client) cleanup() {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	if c.closed {
		return // Already cleaned up
	}
	c.closed = true

	close(c.doneChan)

	if c.conn != nil {
		c.conn.Close()
		c.conn = nil
	}
}

func (c *Client) parseHTTPRequest() (*HTTPRequest, error) {
	c.mutex.RLock()
	conn := c.conn
	c.mutex.RUnlock()

	if conn == nil {
		return nil, fmt.Errorf("connection is nil")
	}

	reader := bufio.NewReader(conn)

	// Read request line
	requestLine, _, err := reader.ReadLine()
	if err != nil {
		return nil, err
	}

	parts := strings.Split(string(requestLine), " ")
	if len(parts) < 3 {
		// Send 400 Bad Request for malformed request line
		c.writeErrorResponse(400, "Bad Request: Invalid request line format")
		return nil, fmt.Errorf("invalid request line format")
	}

	request := &HTTPRequest{
		Method:  parts[0],
		Path:    parts[1],
		Headers: make(map[string]string),
	}

	// Read headers
	for {
		line, _, err := reader.ReadLine()
		if err != nil {
			return nil, fmt.Errorf("failed to read headers: %w", err)
		}

		if len(line) == 0 {
			break // Empty line indicates end of headers
		}

		headerParts := strings.SplitN(string(line), ": ", 2)
		if len(headerParts) == 2 {
			request.Headers[strings.TrimSpace(headerParts[0])] = strings.TrimSpace(headerParts[1])
		}
	}

	// Parse Accept-Encoding header
	if acceptEncoding, exists := request.Headers["Accept-Encoding"]; exists {
		encodings := strings.Split(acceptEncoding, ",")
		for i, encoding := range encodings {
			encodings[i] = strings.TrimSpace(encoding)
		}
		c.acceptedEncodings = encodings
	}

	// Read body if Content-Length is present
	if contentLengthStr, exists := request.Headers["Content-Length"]; exists {
		contentLength, err := strconv.Atoi(contentLengthStr)
		if err != nil {
			c.writeErrorResponse(400, "Bad Request: Invalid Content-Length")
			return nil, fmt.Errorf("invalid Content-Length: %w", err)
		}

		// Limit request body size (e.g., 10MB)
		const maxBodySize = 10 * 1024 * 1024
		if contentLength > maxBodySize {
			c.writeErrorResponse(413, "Request Entity Too Large")
			return nil, fmt.Errorf("request body too large: %d bytes", contentLength)
		}

		if contentLength > 0 {
			request.Body = make([]byte, contentLength)
			_, err := io.ReadFull(reader, request.Body)
			if err != nil {
				c.writeErrorResponse(400, "Bad Request: Failed to read request body")
				return nil, fmt.Errorf("failed to read body: %w", err)
			}
		}
	}

	return request, nil
}

func (c *Client) supportsGzip() bool {
	for _, encoding := range c.acceptedEncodings {
		if encoding == "gzip" {
			return true
		}
	}
	return false
}

func (c *Client) compressResponse(resp *HTTPResponse) error {
	var buf bytes.Buffer
	gzipWriter := gzip.NewWriter(&buf)

	if _, err := gzipWriter.Write(resp.Body); err != nil {
		return fmt.Errorf("failed to compress response: %w", err)
	}

	if err := gzipWriter.Close(); err != nil {
		return fmt.Errorf("failed to close gzip writer: %w", err)
	}

	resp.Body = buf.Bytes()
	resp.Headers["Content-Encoding"] = "gzip"

	return nil
}

func (c *Client) writeResponse(resp *HTTPResponse) error {
	if c.isClosed() {
		return fmt.Errorf("client is closed")
	}

	c.mutex.RLock()
	conn := c.conn
	c.mutex.RUnlock()

	if conn == nil {
		return fmt.Errorf("connection is nil")
	}

	statusText := getStatusText(resp.StatusCode)

	// Write status line
	if _, err := fmt.Fprintf(conn, "HTTP/1.1 %d %s\r\n", resp.StatusCode, statusText); err != nil {
		return err
	}

	// Set Content-Length header
	resp.Headers["Content-Length"] = strconv.Itoa(len(resp.Body))

	// Write headers
	for key, value := range resp.Headers {
		if _, err := fmt.Fprintf(conn, "%s: %s\r\n", key, value); err != nil {
			return err
		}
	}

	// Write empty line to separate headers from body
	if _, err := conn.Write([]byte("\r\n")); err != nil {
		return err
	}

	// Write body
	if len(resp.Body) > 0 {
		if _, err := conn.Write(resp.Body); err != nil {
			return err
		}
	}

	fmt.Printf("Response sent: %d %s (Content-Length: %d)\n",
		resp.StatusCode, statusText, len(resp.Body))

	// Check if this response should close the connection
	if connectionHeader, exists := resp.Headers["Connection"]; exists && strings.ToLower(connectionHeader) == "close" {
		fmt.Printf("Closing connection to %s as requested\n", c.addr)
		// Signal done channel to close connection gracefully
		go c.cleanup()
	}

	return nil
}

func (c *Client) writeErrorResponse(statusCode int, message string) {
	resp := &HTTPResponse{
		StatusCode: statusCode,
		Headers:    map[string]string{"Content-Type": "text/plain"},
		Body:       []byte(message),
	}
	c.writeResponse(resp)
}

func (c *Client) isClosed() bool {
	c.mutex.RLock()
	defer c.mutex.RUnlock()
	return c.closed
}

func getStatusText(statusCode int) string {
	switch statusCode {
	case 200:
		return "OK"
	case 201:
		return "Created"
	case 400:
		return "Bad Request"
	case 404:
		return "Not Found"
	case 500:
		return "Internal Server Error"
	default:
		return "Unknown"
	}
}
