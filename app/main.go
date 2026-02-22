package main

import (
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Ensures gofmt doesn't remove the "net" and "os" imports above (feel free to remove this!)
var _ = net.Listen
var _ = os.Exit

var fileSystem fs.FS
var filesDirectory string

func main() {
	directory := flag.String("directory", ".", "The directory serve files from")
	flag.Parse()

	filesDirectory = *directory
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

// handleConnection manages persistent connections - can handle multiple requests
func handleConnection(c net.Conn) {
	defer c.Close()

	fmt.Println("New connection established")
	requestCount := 0

	// Loop to handle multiple requests on the same connection
	for {
		requestCount++
		fmt.Printf("\n--- Processing request #%d on this connection ---\n", requestCount)

		// Handle one request
		shouldContinue := handleSingleRequest(c)

		if !shouldContinue {
			fmt.Printf("Closing connection after %d requests\n", requestCount)
			break
		}

		fmt.Println("✅ Request completed, keeping connection alive for next request")
	}
}

func handleSingleRequest(c net.Conn) bool {
	// Read request
	buffer := make([]byte, 4098)
	n, err := c.Read(buffer)
	if err != nil {
		if err != io.EOF {
			fmt.Println("Error reading from connection: ", err.Error())
		}
		return false
	}

	request := string(buffer[:n])
	requestLine := strings.Split(request, "\r\n")[0]
	parts := strings.Split(requestLine, " ")
	if len(parts) < 3 {
		fmt.Println("Invalid HTTP request line: ", requestLine)
		c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
		return false
	}

	method := parts[0]
	path := parts[1]
	headers := parseHeaders(request)

	// Check if client wants to close the connection
	connectionHeader := strings.ToLower(headers["Connection"])
	shouldClose := (connectionHeader == "close")

	// Route the request
	if path == "/" {
		c.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))

	} else if strings.HasPrefix(path, "/echo/") {
		handleEchoGet(c, path, headers)

	} else if path == "/user-agent" {
		handleUserAgent(c, headers)

	} else if strings.HasPrefix(path, "/files/") {
		switch method {
		case "GET":
			handleFileGet(c, path)
		case "POST":
			handleFilePost(c, path, request, headers)
		default:
			c.Write([]byte("HTTP/1.1 405 Method Not Allowed\r\n\r\n"))
		}

	} else {
		c.Write([]byte("HTTP/1.1 404 Not Found\r\n\r\n"))
	}

	// Return whether to keep connection open
	// In HTTP/1.1, default is to keep alive unless client says "Connection: close"
	return !shouldClose

}

// handleUserAgent - separated for clarity
func handleUserAgent(c net.Conn, headers map[string]string) {
	userAgent := headers["User-Agent"]
	response := fmt.Sprintf(
		"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s",
		len(userAgent),
		userAgent,
	)
	c.Write([]byte(response))
}

func handleEchoGet(c net.Conn, path string, headers map[string]string) {
	echoStr := strings.TrimPrefix(path, "/echo/")

	// Check if client accepts gzip encoding
	acceptEncoding := headers["Accept-Encoding"]
	supportsGzip := supportsGzipEncoding(acceptEncoding)

	var response string
	var body []byte

	if supportsGzip {
		//Compress the body
		compressedBody, err := compressGzip([]byte(echoStr))
		if err != nil {
			fmt.Printf("Error compressing body: %v\n", err)
			// Fallback to uncompressed
			response = fmt.Sprintf(
				"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n",
				len(echoStr),
			)
			body = []byte(echoStr)
		} else {
			// Send compressed response
			response = fmt.Sprintf(
				"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\n\r\n",
				len(compressedBody),
			)
			body = compressedBody
			fmt.Printf("✅ Compressed %d bytes -> %d bytes\n", len(echoStr), len(compressedBody))
		}
	} else {
		// Client doesn't support gzip, send normal response
		response = fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s",
			len(echoStr),
			echoStr,
		)
		fmt.Println("❌ Client doesn't support gzip - sending normal response")
	}
	c.Write([]byte(response))
	c.Write(body)
}

// supportsGzipEncoding checks if "gzip" is in the Accept-Encoding header
// Handles both single encoding and comma-separated list
func supportsGzipEncoding(acceptEncoding string) bool {
	if acceptEncoding == "" {
		return false
	}

	//Split by comma to handle multiple encodings
	encodings := strings.Split(acceptEncoding, ",")
	for _, encoding := range encodings {
		encoding = strings.TrimSpace(encoding)
		if strings.ToLower(encoding) == "gzip" {
			return true
		}
	}
	return false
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

func handleFileGet(c net.Conn, path string) {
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

func handleFilePost(c net.Conn, path string, request string, headers map[string]string) {
	filename := strings.TrimPrefix(path, "/files/")
	cleanFilename := validateFilePath(c, filename)
	if cleanFilename == "" {
		return
	}

	body := extractBody(request)

	// Validate Content-Length if present
	if contentLengthStr, ok := headers["Content-Length"]; ok {
		contentLength, err := strconv.Atoi(contentLengthStr)
		if err == nil && contentLength != len(body) {
			fmt.Printf("Warning: Content-Length (%d) != body size (%d)\n", contentLength, len(body))
		}
	}

	// Build full path to write the file
	fullPath := filepath.Join(filesDirectory, cleanFilename)

	// Write the file to the disk
	err := os.WriteFile(fullPath, []byte(body), 0644)
	if err != nil {
		fmt.Printf("Error writing file %s: %v\n", fullPath, err)
		c.Write([]byte("HTTP/1.1 500 Internal Server Error\r\n\r\n"))
		return
	}

	fmt.Printf("✅ Created file: %s (%d bytes)\n", fullPath, len(body))
	c.Write([]byte("HTTP/1.1 201 Created\r\n\r\n"))
}

func validateFilePath(c net.Conn, filename string) string {
	// Security: validate filename (no path traversal)
	cleanFilename := filepath.Clean(filename)

	if strings.HasPrefix(cleanFilename, "..") || strings.Contains(cleanFilename, "/") {
		fmt.Printf("Invalid filename for POST")
		c.Write([]byte("HTTP/1.1 403 Forbidden\r\n\r\n"))
		return ""
	}

	return cleanFilename
}

func extractBody(request string) string {
	parts := strings.Split(request, "\r\n\r\n")
	if len(parts) < 2 { //Body not exists)))
		return ""
	}
	return parts[1]
}

// compressGzip compress data using gzip
func compressGzip(data []byte) ([]byte, error) {
	var buf bytes.Buffer

	// Create a gzip writer
	gzipWriter := gzip.NewWriter(&buf)

	//Write the data to the gzip write
	_, err := gzipWriter.Write(data)
	if err != nil {
		return nil, err
	}

	//Close write flush all data to cpu
	err = gzipWriter.Close()
	if err != nil {
		return nil, err
	}

	//return the compressed data
	return buf.Bytes(), nil
}
