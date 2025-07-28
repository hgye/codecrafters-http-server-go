package main

import (
	"fmt"
	"net"
	"os"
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

		go func(conn net.Conn) {
			defer conn.Close()
			fmt.Println("Connection established with", conn.RemoteAddr())

			// write 200 OK response
			response := "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n"
			_, err := conn.Write([]byte(response))
			if err != nil {
				fmt.Println("Error writing response: ", err.Error())
				return
			}
		}(conn)
	}
}
