package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type Server struct {
	directory string
	clients   map[string]*Client // Use map for faster lookup
	mutex     sync.RWMutex       // Protect clients map
}

type ClientMessage struct {
	Client   *Client
	Request  *HTTPRequest
	Response chan *HTTPResponse // Response channel for this specific request
}

func NewServer(directory string) *Server {
	return &Server{
		directory: directory,
		clients:   make(map[string]*Client),
	}
}

func (s *Server) handleConnection(conn net.Conn) {
	clientAddr := conn.RemoteAddr().String()

	s.mutex.Lock()
	client, exists := s.clients[clientAddr]
	if !exists {
		client = NewClient(conn)
		s.clients[clientAddr] = client
		fmt.Printf("New client connected: %s\n", clientAddr)

		// Start client goroutines
		go client.readLoop(s)
		go client.writeLoop()
	}
	s.mutex.Unlock()

	if exists {
		fmt.Printf("Existing client reconnected: %s\n", clientAddr)
		client.updateConnection(conn)
	}
}

func (s *Server) removeClient(clientAddr string) {
	s.mutex.Lock()
	delete(s.clients, clientAddr)
	s.mutex.Unlock()
	fmt.Printf("Client disconnected: %s\n", clientAddr)
}

func (s *Server) processRequest(clientMsg *ClientMessage) {
	response := s.routeRequest(clientMsg.Request)

	// Check if client requested connection close and add appropriate header
	if connectionHeader, exists := clientMsg.Request.Headers["Connection"]; exists && strings.ToLower(connectionHeader) == "close" {
		response.Headers["Connection"] = "close"
	}

	// Apply compression if supported
	if clientMsg.Client.supportsGzip() && shouldCompress(response) {
		if err := clientMsg.Client.compressResponse(response); err != nil {
			fmt.Printf("Error compressing response: %v\n", err)
		}
	}

	// Send response back through the response channel
	select {
	case clientMsg.Response <- response:
		// Successfully sent
	default:
		fmt.Printf("Failed to send response - channel full\n")
	}
}

func (s *Server) routeRequest(req *HTTPRequest) *HTTPResponse {
	fmt.Printf("Handling %s request for path: %s\n", req.Method, req.Path)

	switch {
	case req.Path == "/":
		return s.handleRoot()
	case strings.HasPrefix(req.Path, "/echo/"):
		return s.handleEcho(req.Path)
	case req.Path == "/user-agent":
		return s.handleUserAgent(req)
	case req.Method == "GET" && strings.HasPrefix(req.Path, "/files/"):
		return s.handleGetFile(req.Path)
	case req.Method == "POST" && strings.HasPrefix(req.Path, "/files/"):
		return s.handleUploadFile(req)
	default:
		return s.handleNotFound()
	}
}

func (s *Server) handleRoot() *HTTPResponse {
	return &HTTPResponse{
		StatusCode: 200,
		Headers:    map[string]string{"Content-Type": "text/plain"},
		Body:       []byte(""),
	}
}

func (s *Server) handleEcho(path string) *HTTPResponse {
	echoMessage := strings.TrimPrefix(path, "/echo/")
	return &HTTPResponse{
		StatusCode: 200,
		Headers: map[string]string{
			"Content-Type": "text/plain",
		},
		Body: []byte(echoMessage),
	}
}

func (s *Server) handleUserAgent(req *HTTPRequest) *HTTPResponse {
	userAgent := req.Headers["User-Agent"]
	if userAgent == "" {
		userAgent = "Unknown"
	}

	return &HTTPResponse{
		StatusCode: 200,
		Headers: map[string]string{
			"Content-Type": "text/plain",
		},
		Body: []byte(userAgent),
	}
}

func (s *Server) handleGetFile(path string) *HTTPResponse {
	fileName := strings.TrimPrefix(path, "/files/")
	if fileName == "" {
		return &HTTPResponse{
			StatusCode: 400,
			Headers:    map[string]string{"Content-Type": "text/plain"},
			Body:       []byte("File path cannot be empty"),
		}
	}

	// Security: prevent directory traversal
	if strings.Contains(fileName, "..") {
		return &HTTPResponse{
			StatusCode: 400,
			Headers:    map[string]string{"Content-Type": "text/plain"},
			Body:       []byte("Invalid file path"),
		}
	}

	filePath := filepath.Join(s.directory, fileName)
	data, err := os.ReadFile(filePath)
	if err != nil {
		return &HTTPResponse{
			StatusCode: 404,
			Headers:    map[string]string{"Content-Type": "text/plain"},
			Body:       []byte(fmt.Sprintf("File not found: %s", fileName)),
		}
	}

	return &HTTPResponse{
		StatusCode: 200,
		Headers: map[string]string{
			"Content-Type":   "application/octet-stream",
			"Content-Length": strconv.Itoa(len(data)),
		},
		Body: data,
	}
}

func (s *Server) handleUploadFile(req *HTTPRequest) *HTTPResponse {
	fileName := strings.TrimPrefix(req.Path, "/files/")
	if fileName == "" {
		return &HTTPResponse{
			StatusCode: 400,
			Headers:    map[string]string{"Content-Type": "text/plain"},
			Body:       []byte("File path cannot be empty"),
		}
	}

	// Security: prevent directory traversal
	if strings.Contains(fileName, "..") {
		return &HTTPResponse{
			StatusCode: 400,
			Headers:    map[string]string{"Content-Type": "text/plain"},
			Body:       []byte("Invalid file path"),
		}
	}

	filePath := filepath.Join(s.directory, fileName)
	if err := os.WriteFile(filePath, req.Body, 0644); err != nil {
		return &HTTPResponse{
			StatusCode: 500,
			Headers:    map[string]string{"Content-Type": "text/plain"},
			Body:       []byte(fmt.Sprintf("Failed to write file: %s", err)),
		}
	}

	return &HTTPResponse{
		StatusCode: 201,
		Headers:    map[string]string{},
		Body:       []byte(""),
	}
}

func (s *Server) handleNotFound() *HTTPResponse {
	return &HTTPResponse{
		StatusCode: 404,
		Headers:    map[string]string{"Content-Type": "text/plain"},
		Body:       []byte("Not Found"),
	}
}

func shouldCompress(resp *HTTPResponse) bool {
	// Only compress text content and if body is not empty
	contentType, exists := resp.Headers["Content-Type"]
	if !exists {
		return false
	}

	return len(resp.Body) > 0 &&
		(strings.HasPrefix(contentType, "text/") ||
			strings.HasPrefix(contentType, "application/json"))
}
