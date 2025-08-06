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
	writeChan         chan *HTTPResponse
	doneChan          chan struct{}
	closed            bool
	mutex             sync.RWMutex
}

func NewClient(conn net.Conn) *Client {
	return &Client{
		conn:      conn,
		addr:      conn.RemoteAddr().String(),
		writeChan: make(chan *HTTPResponse, 10),
		doneChan:  make(chan struct{}),
	}
}

func (c *Client) updateConnection(conn net.Conn) {

	// Lock and check closed directly
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.closed {
		conn.Close()
		return
	}
	if c.conn != nil {
		c.conn.Close()
	}
	c.conn = conn
}

// Simplified read loop with direct processing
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
			request, err := c.parseHTTPRequest()
			if err != nil {
				if err == io.EOF {
					fmt.Printf("Client %s disconnected\n", c.addr)
				} else {
					fmt.Printf("Error parsing request from %s: %v\n", c.addr, err)
					// Queue error response safely
					c.queueErrorResponse(400, "Bad Request")
				}
				return
			}

			// Process request directly
			response := server.routeRequest(request)

			// Handle Connection header from request
			if connectionHeader, exists := request.Headers["Connection"]; exists && strings.ToLower(connectionHeader) == "close" {
				response.Headers["Connection"] = "close"
			}

			// Apply compression if supported
			if c.supportsGzip() && shouldCompress(response) {
				if err := c.compressResponse(response); err != nil {
					fmt.Printf("Error compressing response: %v\n", err)
				}
			}

			// Queue response for writing
			select {
			case c.writeChan <- response:
				// Successfully queued
			case <-c.doneChan:
				return
			}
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
			return nil, fmt.Errorf("invalid Content-Length: %w", err)
		}

		// Limit request body size (e.g., 10MB)
		const maxBodySize = 10 * 1024 * 1024
		if contentLength > maxBodySize {
			return nil, fmt.Errorf("request body too large: %d bytes", contentLength)
		}

		if contentLength > 0 {
			request.Body = make([]byte, contentLength)
			_, err := io.ReadFull(reader, request.Body)
			if err != nil {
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
	c.mutex.RLock()
	closed := c.closed
	conn := c.conn
	c.mutex.RUnlock()

	if closed || conn == nil {
		return fmt.Errorf("client connection unavailable")
	}

	// Ensure Connection header is always present
	if _, exists := resp.Headers["Connection"]; !exists {
		// Default behavior: close for errors, keep-alive for success
		if resp.StatusCode >= 400 {
			resp.Headers["Connection"] = "close"
		} else {
			resp.Headers["Connection"] = "keep-alive"
		}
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

// Safe error response queuing (replaces writeErrorResponse)
func (c *Client) queueErrorResponse(statusCode int, message string) {
	resp := &HTTPResponse{
		StatusCode: statusCode,
		Headers:    map[string]string{"Content-Type": "text/plain"},
		Body:       []byte(message),
	}

	select {
	case c.writeChan <- resp:
		// Successfully queued
	case <-c.doneChan:
		// Client shutting down
	}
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
	case 413:
		return "Request Entity Too Large"
	case 500:
		return "Internal Server Error"
	default:
		return "Unknown"
	}
}
