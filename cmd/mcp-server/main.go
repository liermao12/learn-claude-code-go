package main

import (
	"context"
	"fmt"
	"log"
	"net/http"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

type LookupInput struct {
	Key string `json:"key"`
}

func main() {
	server := sdkmcp.NewServer(
		&sdkmcp.Implementation{
			Name:    "learning-mcp-server",
			Version: "0.1.0",
		},
		nil,
	)

	sdkmcp.AddTool[LookupInput, any](
		server,
		&sdkmcp.Tool{
			Name:        "lookup_record",
			Description: "Look up a simulated record by key.",
		},
		func(
			ctx context.Context,
			request *sdkmcp.CallToolRequest,
			input LookupInput,
		) (*sdkmcp.CallToolResult, any, error) {
			content := fmt.Sprintf(
				"record %q found: status=active",
				input.Key,
			)

			return &sdkmcp.CallToolResult{
				Content: []sdkmcp.Content{
					&sdkmcp.TextContent{Text: content},
				},
			}, nil, nil
		},
	)

	handler := sdkmcp.NewStreamableHTTPHandler(
		func(request *http.Request) *sdkmcp.Server {
			return server
		},
		nil,
	)

	mux := http.NewServeMux()

	mux.Handle("/mcp", http.HandlerFunc(
		func(writer http.ResponseWriter, request *http.Request) {
			if request.Header.Get("X-Learning-Client") != "agent-harness" {
				http.Error(
					writer,
					"missing learning client header",
					http.StatusUnauthorized,
				)
				return
			}

			handler.ServeHTTP(writer, request)
		},
	))

	address := "127.0.0.1:8090"
	log.Printf("MCP Server listening on http://%s/mcp", address)

	if err := http.ListenAndServe(address, mux); err != nil {
		log.Fatal(err)
	}
}
