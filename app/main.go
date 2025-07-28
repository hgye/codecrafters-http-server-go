package main

import (
	"fmt"
	"net"
	"os"
	"strings"
)

// Ensures gofmt doesn't remove the "net" and "os" imports above (feel free to remove this!)
var _ = net.Listen
var _ = os.Exit

func main() {
	// You can use print statements as follows for debugging, they'll be visible when running tests.
	fmt.Println("Logs from your program will appear here!")

	// Uncomment this block to pass the first stage
	//
	l, err := net.Listen("tcp", "0.0.0.0:4221")
	if err != nil {
		fmt.Println("Failed to bind to port 4221")
		os.Exit(1)
	}

	for {
		conn, err := l.Accept()
		if err != nil {
			fmt.Println("Error accepting connection: ", err.Error())
			os.Exit(1)
		}

		go handleConnection(conn)
	}
}

func handleConnection(conn net.Conn) {
	defer conn.Close()
	fmt.Println("Connection established with", conn.RemoteAddr())

	// read request,read full request from the connection
	readBuffer := make([]byte, 1024)
	var request []byte
	for {
		n, err := conn.Read(readBuffer)
		if err != nil {
			if err.Error() != "EOF" {
				fmt.Println("Error reading request: ", err.Error())
				return
			}
			if n == 0 {
				break // No more data to read
			}
		}
		fmt.Println("Received request:", string(readBuffer[:n]))
		request = append(request, readBuffer[:n]...)
		if n < len(readBuffer) {
			break // Exit loop if we read less than the buffer size
		}
	}

	urlPath, err := handleRequest(request)
	if err != nil {
		fmt.Println("Error handling request:", err.Error())
		return // should write 500 Internal Server Error response
	}

	if urlPath == "/" {
		// write 200 OK response
		response := "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n"
		_, err := conn.Write([]byte(response))
		if err != nil {
			fmt.Println("Error writing response: ", err.Error())
			return
		}
	} else if strings.HasPrefix(urlPath, "/echo/") {
		// write 200 OK response with echo
		echoMessage := strings.TrimPrefix(urlPath, "/echo/")
		response := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s", len(echoMessage), echoMessage)
		_, err := conn.Write([]byte(response))
		if err != nil {
			fmt.Println("Error writing response: ", err.Error())
			return
		}
		fmt.Println("Response sent for echo path:", urlPath)
	} else {
		// write 404 Not Found response
		response := "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n"
		_, err := conn.Write([]byte(response))
		if err != nil {
			fmt.Println("Error writing response: ", err.Error())
			return
		}
		fmt.Println("Response sent for path:", urlPath)
	}
}

func handleRequest(request []byte) (string, error) {
	// This function can be used to process the request further if needed.
	// For now, it just prints the request.
	fmt.Println("Handling request:", string(request))
	// You can add more logic here to handle different types of requests.
	// get first line of request then split it by space
	requestLines := string(request)
	firstLine := requestLines[:len(requestLines)-1] // Remove the last newline character
	parts := strings.Split(firstLine, " ")
	if len(parts) < 2 {
		fmt.Println("Invalid request format")
		return "", fmt.Errorf("invalid request format")
	}
	fmt.Println("Request Method:", parts[0])
	if parts[1] == "/" {
		fmt.Println("Request Path: /")
	} else {
		fmt.Println("Request Path:", parts[1])
	}
	return parts[1], nil
}
