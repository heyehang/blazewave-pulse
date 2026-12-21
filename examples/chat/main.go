package main

import (
	"log"
	"net/http"

	"github.com/heyehang/blazewave-pulse/examples/internal"
)

// ChatServer handles WebSocket chat connections using the optimized base server
type ChatServer struct {
	*internal.BaseServer
	encoder internal.ProtocolEncoder
}

// NewChatServer creates and configures a new chat server
func NewChatServer() *ChatServer {
	encoder := &internal.JSONProtocolEncoder{}
	cs := &ChatServer{
		BaseServer: internal.NewBaseServer(encoder),
		encoder:    encoder,
	}

	cs.setupHandlers()
	cs.SetupCommonHandlers()
	return cs
}

// setupHandlers configures message handlers using Command pattern
func (cs *ChatServer) setupHandlers() {
	registry := cs.GetMessageRegistry()

	// Register handlers
	registry.RegisterHandler(NewUserJoinHandler(cs))
	registry.RegisterHandler(NewUserMessageHandler(cs))
}

func main() {
	server := NewChatServer()
	http.Handle("/", http.FileServer(http.Dir("./chat/static/")))
	http.Handle("/ws", server)
	log.Println("🚀 Chat server running at http://localhost:8880")
	log.Fatal(http.ListenAndServe(":8880", nil))
}
