# Shared Mascot Demo

Collaborative real-time demo where multiple users control the Golang mascot simultaneously.

## Demo Preview

![Mascot Demo Animation](static/mascot.gif)

*Above: Animated demo of the mascot being moved and multiple users interacting in real time.*

## Features

- **Mouse Following**: Real-time mascot movement following your cursor
- **Drag & Drop**: Alternative control method for precise positioning
- **Interactive Controls**: Reset, center, random positioning buttons
- **Live User Presence**: Real-time display of connected users
- **Auto-Generated Usernames**: Fun usernames (e.g., "CleverTiger456")
- **Focus Control**: Only active window can control the mascot

## Getting Started

```bash
cd examples
go run shared-mascot/*.go
```

Open [http://localhost:8881](http://localhost:8881) in your browser.

## Usage

1. Open multiple browser tabs to simulate multiple users
2. Each connection gets a unique auto-generated username
3. Try mouse following, drag & drop, and control buttons
4. Watch the user list update in real-time

## Project Structure

```
shared-mascot/
├── main.go              # Mascot server
├── handlers.go          # Message handlers
├── static/
│   ├── index.html       # Mascot frontend
│   └── mascot.gif       # Demo animation
└── README.md
```

## Protocol

- **Binary Protocol**: 16-byte header + JSON payload
- **Operations**: USER_REGISTER (0), MASCOT_MOVE (1), MASCOT_POSITION (2), USER_JOINED (3), USER_LEFT (4), USERS_LIST (5)
- **Message Flow**: Connect → Register → Sync Position → Send Moves → Broadcast Updates 