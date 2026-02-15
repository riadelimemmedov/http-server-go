package main

import (
	"flag"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strings"
)

// Ensures gofmt doesn't remove the "net" and "os" imports above (feel free to remove this!)
var _ = net.Listen
var _ = os.Exit

var fileSystem fs.FS

func main() {
	directory := flag.String("directory", ".", "The directory serve files from")
	flag.Parse()

	fileSystem = os.DirFS(*directory)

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
	fmt.Println("Received request: ", request)
	requestLine := strings.Split(request, "\r\n")[0]
	fmt.Println("Request line: ", requestLine)
	parts := strings.Split(requestLine, " ")
	if len(parts) < 2 {
		fmt.Println("Invalid HTTP request line: ", requestLine)
		return
	}

	path := parts[1]
	headers := parseHeaders(request)

	if path == "/" {
		c.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))
	} else if strings.HasPrefix(path, "/echo/") {
		echoStr := strings.TrimPrefix(path, "/echo/")
		response := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s", len(echoStr), echoStr)
		c.Write([]byte(response))
	} else if path == "/user-agent" {
		userAgent := headers["User-Agent"]
		response := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s", len(userAgent), userAgent)
		c.Write([]byte(response))
	} else if strings.HasPrefix(path, "/files/") {
		handleFileRequest(c, path)
	} else {
		c.Write([]byte("HTTP/1.1 404 Not Found\r\n\r\n"))
	}

}

// parseHeaders is a helper function to parse HTTP headers from the request string
func parseHeaders(request string) map[string]string {
	//Create an empty map to store our headers
	headers := make(map[string]string)

	//Split the entire requests to individual lines
	lines := strings.Split(request, "\r\n")

	//We get only header value from come reqeust from the client
	for i := 1; i < len(lines); i++ {
		line := lines[i]

		// An empty line signals the end of the headers and the start of the body,

		// curl -v -X POST \
		// --header "User-Agent: MyApp/1.0" \
		//   --data "hello world" \
		// http://localhost:4221/test when send that format server receiver that curl as an that format:
		// 		POST /test HTTP/1.1\r\n
		// Host: localhost:4221\r\n
		// User-Agent: MyApp/1.0\r\n
		// Content-Length: 11\r\n
		// \r\n
		// hello world
		//! \r\n single => That is end of accept header
		//! \r\n\r\n => End of the header + Empty line

		if line == "" {
			break
		}

		// Each header line look like "Header-Name: value"
		// We use SplitN with limit 2 to split only on the FIRST colon
		parts := strings.SplitN(line, ": ", 2)
		if len(parts) == 2 {
			// parts[0] is the header name,parts[1] ist= the header value
			headers[parts[0]] = parts[1]
		}
	}

	return headers
}

func handleFileRequest(c net.Conn, path string) {
	//Extract the filename from the path
	//If path is "/files/foo",filename becomes "foo"
	fileName := strings.TrimPrefix(path, "/files/")

	fileContents, err := fs.ReadFile(fileSystem, fileName)

	if err != nil {
		fmt.Printf("Error reading file %s: %v\n", fileName, err)
		c.Write([]byte("HTTP/1.1 404 Not Found\r\n\r\n"))
		return
	}

	response := fmt.Sprintf(
		"HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nContent-Length: %d\r\n\r\n%s",
		len(fileContents),
		fileContents,
	)

	c.Write([]byte(response))
}
