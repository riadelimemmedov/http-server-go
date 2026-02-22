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

func handleConnection(c net.Conn) {
	defer c.Close()

	fmt.Println("📞 New connection established")
	requestCount := 0

	for {
		requestCount++
		fmt.Printf("\n--- Processing request #%d on this connection ---\n", requestCount)

		shouldContinue := handleSingleRequest(c)

		if !shouldContinue {
			fmt.Printf("🔌 Closing connection after %d requests\n", requestCount)
			break
		}

		fmt.Println("✅ Request completed, keeping connection alive for next request")
	}
}

func handleSingleRequest(c net.Conn) bool {
	buffer := make([]byte, 4096)
	n, err := c.Read(buffer)
	if err != nil {
		if err != io.EOF {
			fmt.Println("Error reading from connection: ", err.Error())
		}
		return false
	}

	request := string(buffer[:n])
	requestLine := strings.Split(request, "\r\n")[0]
	fmt.Println("Request line: ", requestLine)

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
	connectionHeader := strings.ToLower(strings.TrimSpace(headers["Connection"]))
	shouldClose := (connectionHeader == "close")

	if shouldClose {
		fmt.Println("🔴 Client requested connection close")
	}

	// Route the request (passing shouldClose so responses can include the header)
	if path == "/" {
		sendResponse(c, "HTTP/1.1 200 OK", "", "", shouldClose)

	} else if strings.HasPrefix(path, "/echo/") {
		handleEchoGet(c, path, headers, shouldClose)

	} else if path == "/user-agent" {
		handleUserAgent(c, headers, shouldClose)

	} else if strings.HasPrefix(path, "/files/") {
		switch method {
		case "GET":
			handleFileGet(c, path, shouldClose)
		case "POST":
			handleFilePost(c, path, request, headers, shouldClose)
		default:
			sendResponse(c, "HTTP/1.1 405 Method Not Allowed", "", "", shouldClose)
		}

	} else {
		sendResponse(c, "HTTP/1.1 404 Not Found", "", "", shouldClose)
	}

	return !shouldClose
}

// sendResponse - helper to send responses with optional Connection: close header
func sendResponse(c net.Conn, statusLine string, contentType string, body string, includeConnectionClose bool) {
	var response strings.Builder

	response.WriteString(statusLine)
	response.WriteString("\r\n")

	if contentType != "" {
		response.WriteString("Content-Type: ")
		response.WriteString(contentType)
		response.WriteString("\r\n")
	}

	if body != "" {
		response.WriteString(fmt.Sprintf("Content-Length: %d\r\n", len(body)))
	}

	// ✅ NEW: Include Connection: close header if requested
	if includeConnectionClose {
		response.WriteString("Connection: close\r\n")
	}

	response.WriteString("\r\n")

	if body != "" {
		response.WriteString(body)
	}

	c.Write([]byte(response.String()))
}

func handleUserAgent(c net.Conn, headers map[string]string, shouldClose bool) {
	userAgent := headers["User-Agent"]

	var response strings.Builder
	response.WriteString("HTTP/1.1 200 OK\r\n")
	response.WriteString("Content-Type: text/plain\r\n")
	response.WriteString(fmt.Sprintf("Content-Length: %d\r\n", len(userAgent)))

	// ✅ Include Connection: close if requested
	if shouldClose {
		response.WriteString("Connection: close\r\n")
	}

	response.WriteString("\r\n")
	response.WriteString(userAgent)

	c.Write([]byte(response.String()))
}

func handleEchoGet(c net.Conn, path string, headers map[string]string, shouldClose bool) {
	echoStr := strings.TrimPrefix(path, "/echo/")

	acceptEncoding := headers["Accept-Encoding"]
	supportsGzip := supportsGzipEncoding(acceptEncoding)

	var responseHeaders strings.Builder
	var body []byte

	responseHeaders.WriteString("HTTP/1.1 200 OK\r\n")
	responseHeaders.WriteString("Content-Type: text/plain\r\n")

	if supportsGzip {
		compressedBody, err := compressGzip([]byte(echoStr))
		if err != nil {
			// Fallback to uncompressed
			body = []byte(echoStr)
			responseHeaders.WriteString(fmt.Sprintf("Content-Length: %d\r\n", len(body)))
		} else {
			body = compressedBody
			responseHeaders.WriteString("Content-Encoding: gzip\r\n")
			responseHeaders.WriteString(fmt.Sprintf("Content-Length: %d\r\n", len(body)))
			fmt.Printf("✅ Compressed %d bytes -> %d bytes\n", len(echoStr), len(body))
		}
	} else {
		body = []byte(echoStr)
		responseHeaders.WriteString(fmt.Sprintf("Content-Length: %d\r\n", len(body)))
	}

	// ✅ Include Connection: close if requested
	if shouldClose {
		responseHeaders.WriteString("Connection: close\r\n")
	}

	responseHeaders.WriteString("\r\n")

	// Send headers and body
	c.Write([]byte(responseHeaders.String()))
	c.Write(body)
}

func handleFileGet(c net.Conn, path string, shouldClose bool) {
	fileName := strings.TrimPrefix(path, "/files/")
	fileContents, err := fs.ReadFile(fileSystem, fileName)

	if err != nil {
		fmt.Printf("Error reading file %s: %v\n", fileName, err)
		sendResponse(c, "HTTP/1.1 404 Not Found", "", "", shouldClose)
		return
	}

	var response strings.Builder
	response.WriteString("HTTP/1.1 200 OK\r\n")
	response.WriteString("Content-Type: application/octet-stream\r\n")
	response.WriteString(fmt.Sprintf("Content-Length: %d\r\n", len(fileContents)))

	// ✅ Include Connection: close if requested
	if shouldClose {
		response.WriteString("Connection: close\r\n")
	}

	response.WriteString("\r\n")

	c.Write([]byte(response.String()))
	c.Write(fileContents)
}

func handleFilePost(c net.Conn, path string, request string, headers map[string]string, shouldClose bool) {
	filename := strings.TrimPrefix(path, "/files/")
	cleanFilename := validateFilePath(c, filename)
	if cleanFilename == "" {
		return
	}

	body := extractBody(request)

	if contentLengthStr, ok := headers["Content-Length"]; ok {
		contentLength, err := strconv.Atoi(contentLengthStr)
		if err == nil && contentLength != len(body) {
			fmt.Printf("Warning: Content-Length (%d) != body size (%d)\n", contentLength, len(body))
		}
	}

	fullPath := filepath.Join(filesDirectory, cleanFilename)
	err := os.WriteFile(fullPath, []byte(body), 0644)
	if err != nil {
		fmt.Printf("Error writing file %s: %v\n", fullPath, err)
		sendResponse(c, "HTTP/1.1 500 Internal Server Error", "", "", shouldClose)
		return
	}

	fmt.Printf("✅ Created file: %s (%d bytes)\n", fullPath, len(body))

	var response strings.Builder
	response.WriteString("HTTP/1.1 201 Created\r\n")

	// ✅ Include Connection: close if requested
	if shouldClose {
		response.WriteString("Connection: close\r\n")
	}

	response.WriteString("\r\n")

	c.Write([]byte(response.String()))
}

func compressGzip(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	gzipWriter := gzip.NewWriter(&buf)

	_, err := gzipWriter.Write(data)
	if err != nil {
		return nil, err
	}

	err = gzipWriter.Close()
	if err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func supportsGzipEncoding(acceptEncoding string) bool {
	if acceptEncoding == "" {
		return false
	}

	encodings := strings.Split(acceptEncoding, ",")
	for _, encoding := range encodings {
		encoding = strings.TrimSpace(encoding)
		if strings.ToLower(encoding) == "gzip" {
			return true
		}
	}

	return false
}

func parseHeaders(request string) map[string]string {
	headers := make(map[string]string)
	lines := strings.Split(request, "\r\n")

	for i := 1; i < len(lines); i++ {
		line := lines[i]
		if line == "" {
			break
		}
		parts := strings.SplitN(line, ": ", 2)
		if len(parts) == 2 {
			headers[parts[0]] = parts[1]
		}
	}

	return headers
}

func validateFilePath(c net.Conn, filename string) string {
	cleanFilename := filepath.Clean(filename)

	if strings.HasPrefix(cleanFilename, "..") || strings.Contains(cleanFilename, "/") {
		fmt.Printf("Invalid filename for POST\n")
		c.Write([]byte("HTTP/1.1 403 Forbidden\r\n\r\n"))
		return ""
	}

	return cleanFilename
}

func extractBody(request string) string {
	parts := strings.Split(request, "\r\n\r\n")
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}
