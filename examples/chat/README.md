# Chat Demo

Real-time group chat application with auto-generated usernames and instant messaging.

## Demo Preview

![Mascot Demo Animation](static/chat_example.gif)

*Above: Animated demo of the mascot being moved and multiple users interacting in real time.*

## Features

- Real-time message delivery
- Auto-generated usernames (e.g., "HappyPanda123")
- System notifications for user join/leave
- Auto-reconnection on connection loss
- Modern responsive UI

## Getting Started

```bash
cd examples
go run chat/*.go
```

Open [http://localhost:8880](http://localhost:8880) in your browser.

## Usage

1. Open multiple browser tabs to simulate multiple users
2. Each connection gets a unique auto-generated username
3. Start chatting and see real-time message delivery

## Project Structure

```
chat/
├── main.go              # Chat server
├── handlers.go          # Message handlers
├── static/
│   ├── index.html       # Chat frontend
│   └── chat_example.gif # Demo animation
└── README.md
```

## Protocol

- **Binary Protocol**: 16-byte header + JSON payload
- **Operations**: JOIN (0), MESSAGE (1), SYSTEM (2), LEAVE (3), ERROR (99)
- **Message Flow**: Connect → Join → Send Messages → Broadcast to all clients 