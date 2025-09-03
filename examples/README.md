# BlazeWave-Pulse Examples

Real-time WebSocket demos showcasing BlazeWave-Pulse's capabilities with binary protocol optimization.

## Quick Start

```bash
cd examples
go mod tidy

# Run Chat Demo (Port 8880)
go run chat/*.go

# Run Shared Mascot Demo (Port 8881)  
go run shared-mascot/*.go
```

## Available Demos

### [Chat Demo](./chat/README.md)
**Port: 8880**

Real-time group chat with auto-generated usernames, instant messaging, and system notifications.

**Features:**
- Real-time message delivery
- Auto-generated usernames
- System notifications
- Auto-reconnection

### [Shared Mascot Demo](./shared-mascot/README.md)
**Port: 8881**

Collaborative real-time demo where multiple users control the Golang mascot simultaneously.

**Features:**
- Mouse following
- Drag & drop control
- Interactive buttons (reset, center, random)
- Live user presence
- Real-time position sync

## Architecture

Both demos demonstrate:
- Binary protocol for optimal performance
- Event-driven architecture with command pattern
- Robust session management
- Efficient multi-client broadcasting
- Modern responsive UI
