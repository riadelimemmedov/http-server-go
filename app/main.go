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

// func main() {
// 	// You can use print statements as follows for debugging, they'll be visible when running tests.
// 	fmt.Println("Logs from your program will appear here!")

// 	// TODO: Uncomment the code below to pass the first stage
// 	l, err := net.Listen("tcp", "0.0.0.0:4221")
// 	fmt.Println("Listening on localhost:4221")

// 	if err != nil {
// 		fmt.Println("Failed to bind to port 4221")
// 		os.Exit(1)
// 	}

// 	for {
// 		// Accept connections which is send from client as an curl or postman request
// 		conn, err := l.Accept()
// 		if err != nil {
// 			fmt.Println("Error accepting connection: ", err.Error())
// 			os.Exit(1)
// 		}

// 		// Handle connection async format with go routing for prevent IO blocking issues
// 		go func(c net.Conn) {
// 			defer c.Close()

// 			//Read the incoming reqeust,for prevent reset by peer problem
// 			buffer := make([]byte, 1024)
// 			c.Read(buffer)

// 			//Write the raw HTTP response
// 			response := "HTTP/1.1 200 OK\r\n\r\n"
// 			c.Write([]byte(response))

// 		}(conn)
// 	}
// }

func main() {
	fmt.Println("Logs from your program will appear here...")
	l, err := net.Listen("tcp", "0.0.0.0:4221")
	if err != nil {
		fmt.Println("Failed to bind to port 4221")
		os.Exit(1)
	}
	defer l.Close()

	for {
		conn, err := l.Accept()
		if err != nil {
			fmt.Println("Error accepting connection: ", err.Error())
			continue
		}
		go handleConnection(conn)
	}
}

func handleConnection(c net.Conn) {
	defer c.Close()

	buffer := make([]byte, 1024)
	n, err := c.Read(buffer)
	if err != nil {
		fmt.Println("Error reading from connection: ", err.Error())
		return
	}

	request := string(buffer[:n])
	requestLine := strings.Split(request, "\r\n")[0]
	parts := strings.Split(requestLine, " ")
	if len(parts) < 2 {
		fmt.Println("Invalid HTTP request line: ", requestLine)
		return
	}

	path := parts[1]
	if path == "/" {
		c.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))
	} else {
		c.Write([]byte("HTTP/1.1 404 Not Found\r\n\r\n"))
	}

}
