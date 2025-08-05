package main

import (
	"fmt"
	"net"
	"os"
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
	Body       []byte
}

func main() {
	fmt.Println("Starting HTTP server on port 4221...")

	directory := parseDirectoryArg()
	server := NewServer(directory)

	listener, err := net.Listen("tcp", "0.0.0.0:4221")
	if err != nil {
		fmt.Printf("Failed to bind to port 4221: %v\n", err)
		os.Exit(1)
	}
	defer listener.Close()

	fmt.Printf("Server listening on port 4221, serving files from: %s\n", directory)

	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Printf("Error accepting connection: %v\n", err)
			continue
		}

		go server.handleConnection(conn)
	}
}

func parseDirectoryArg() string {
	if len(os.Args) >= 3 && os.Args[1] == "--directory" {
		return os.Args[2]
	}
	return "." // default to current directory
}
