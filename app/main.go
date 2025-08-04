package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type HTTPRequest struct {
	Method  string
	Path    string
	Headers map[string]string
	Body    []byte
}

type HTTPResponse struct {
	StatusCode int
	Headers    map[string]string
	Body       string
}

type Server struct {
	directory string
}

type Client struct {
	encodings []string
}

func main() {
	fmt.Println("Starting HTTP server on port 4221...")

	var directory string
	if len(os.Args) > 1 && os.Args[1] == "--directory" && len(os.Args) > 2 {
		directory = os.Args[2]
	} else {
		directory = "." // default to current directory
	}

	server := &Server{directory: directory}

	listener, err := net.Listen("tcp", "0.0.0.0:4221")
	if err != nil {
		fmt.Printf("Failed to bind to port 4221: %v\n", err)
		os.Exit(1)
	}
	defer listener.Close()

	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Printf("Error accepting connection: %v\n", err)
			continue
		}

		go server.handleConnection(conn)
	}
}

func (s *Server) handleConnection(conn net.Conn) {
	defer conn.Close()
	fmt.Printf("Connection established with %s\n", conn.RemoteAddr())

	client := &Client{}

	request, err := client.parseHTTPRequest(conn)
	if err != nil {
		fmt.Printf("Error parsing request: %v\n", err)
		client.writeErrorResponse(conn, 400, "Bad Request")
		return
	}

	response := s.routeRequest(request)
	if err := client.writeResponse(conn, response); err != nil {
		fmt.Printf("Error writing response: %v\n", err)
	}
}

func (c *Client) parseHTTPRequest(conn net.Conn) (*HTTPRequest, error) {
	reader := bufio.NewReader(conn)

	// Read request line
	requestLine, _, err := reader.ReadLine()
	if err != nil {
		return nil, fmt.Errorf("failed to read request line: %w", err)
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
			request.Headers[headerParts[0]] = headerParts[1]
		}
	}

	// get Content-Encoding header
	contentEncoding, exists := request.Headers["Accept-Encoding"]
	if exists {
		c.encodings = strings.Split(contentEncoding, ",")
	}

	// Read body if Content-Length is present
	if contentLengthStr, exists := request.Headers["Content-Length"]; exists {
		contentLength, err := strconv.Atoi(contentLengthStr)
		if err == nil && contentLength > 0 {
			request.Body = make([]byte, contentLength)
			_, err := io.ReadFull(reader, request.Body)
			if err != nil {
				return nil, fmt.Errorf("failed to read body: %w", err)
			}
		}
	}

	return request, nil
}

func (s *Server) routeRequest(req *HTTPRequest) *HTTPResponse {
	fmt.Printf("Handling %s request for path: %s\n", req.Method, req.Path)

	switch {
	case req.Path == "/":
		return handleRoot()
	case strings.HasPrefix(req.Path, "/echo/"):
		return handleEcho(req.Path)
	case req.Path == "/user-agent":
		return handleUserAgent(req)
	case req.Method == "GET" && strings.HasPrefix(req.Path, "/files/"):
		return s.handleGetFile(req.Path)
	case req.Method == "POST" && strings.HasPrefix(req.Path, "/files/"):
		return s.handleUploadFile(req)
	default:
		return handleNotFound()
	}
}

func handleRoot() *HTTPResponse {
	return &HTTPResponse{
		StatusCode: 200,
		Headers:    map[string]string{},
		Body:       "",
	}
}

func handleEcho(path string) *HTTPResponse {
	echoMessage := strings.TrimPrefix(path, "/echo/")
	return &HTTPResponse{
		StatusCode: 200,
		Headers: map[string]string{
			"Content-Type": "text/plain",
		},
		Body: echoMessage,
	}
}

func handleUserAgent(req *HTTPRequest) *HTTPResponse {
	userAgent := req.Headers["User-Agent"]
	if userAgent == "" {
		userAgent = "Unknown"
	}

	return &HTTPResponse{
		StatusCode: 200,
		Headers: map[string]string{
			"Content-Type": "text/plain",
		},
		Body: userAgent,
	}
}

func (s *Server) handleGetFile(path string) *HTTPResponse {
	fileName := strings.TrimPrefix(path, "/files/")
	if fileName == "" {
		return &HTTPResponse{
			StatusCode: 400,
			Headers:    map[string]string{"Content-Type": "text/plain"},
			Body:       "File path cannot be empty",
		}
	}

	// Use filepath.Join to safely combine directory and filename
	filePath := filepath.Join(s.directory, fileName)

	data, err := os.ReadFile(filePath)
	if err != nil {
		return &HTTPResponse{
			StatusCode: 404,
			Headers:    map[string]string{"Content-Type": "text/plain"},
			Body:       fmt.Sprintf("File not found: %s", fileName),
		}
	}

	return &HTTPResponse{
		StatusCode: 200,
		Headers: map[string]string{
			"Content-Type":   "application/octet-stream",
			"Content-Length": strconv.Itoa(len(data)),
		},
		Body: string(data),
	}
}

func (s *Server) handleUploadFile(req *HTTPRequest) *HTTPResponse {
	fileName := strings.TrimPrefix(req.Path, "/files/")
	if fileName == "" {
		return &HTTPResponse{
			StatusCode: 400,
			Headers:    map[string]string{"Content-Type": "text/plain"},
			Body:       "File path cannot be empty",
		}
	}

	// Use filepath.Join to safely combine directory and filename
	filePath := filepath.Join(s.directory, fileName)

	if err := os.WriteFile(filePath, req.Body, 0644); err != nil {
		return &HTTPResponse{
			StatusCode: 500,
			Headers:    map[string]string{"Content-Type": "text/plain"},
			Body:       fmt.Sprintf("Failed to write file: %s", err),
		}
	}

	return &HTTPResponse{
		StatusCode: 201,
		Headers:    map[string]string{},
		Body:       "",
	}
}

func handleNotFound() *HTTPResponse {
	return &HTTPResponse{
		StatusCode: 404,
		Headers:    map[string]string{},
		Body:       "",
	}
}

func (c *Client) writeResponse(conn net.Conn, resp *HTTPResponse) error {
	statusText := getStatusText(resp.StatusCode)

	// Write status line
	if _, err := fmt.Fprintf(conn, "HTTP/1.1 %d %s\r\n", resp.StatusCode, statusText); err != nil {
		return err
	}

	// Set Content-Length header
	resp.Headers["Content-Length"] = strconv.Itoa(len(resp.Body))

	// fmt.Printf("client encoding is %s\n", c.encoding)

	for _, encoding := range c.encodings {
		if strings.TrimSpace(encoding) == "gzip" {
			resp.Headers["Content-Encoding"] = "gzip"
			break
		}
	}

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
	if resp.Body != "" {
		if _, err := conn.Write([]byte(resp.Body)); err != nil {
			return err
		}
	}

	fmt.Printf("Response sent: %d %s\n", resp.StatusCode, statusText)
	return nil
}

func (c *Client) writeErrorResponse(conn net.Conn, statusCode int, message string) {
	resp := &HTTPResponse{
		StatusCode: statusCode,
		Headers:    map[string]string{"Content-Type": "text/plain"},
		Body:       message,
	}
	c.writeResponse(conn, resp)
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
