/**
 * Shared WebSocket Protocol Handler
 * Provides common functionality for binary protocol encoding/decoding and WebSocket management
 */
class WebSocketProtocol {
  constructor() {
    // Binary protocol constants
    this.PROTO_PACK_SIZE = 4;
    this.PROTO_HEADER_SIZE = 2;
    this.PROTO_VER_SIZE = 2;
    this.PROTO_OP_SIZE = 4;
    this.PROTO_SEQ_SIZE = 4;
    this.PROTO_RAW_HEADER_SIZE =
      this.PROTO_PACK_SIZE +
      this.PROTO_HEADER_SIZE +
      this.PROTO_VER_SIZE +
      this.PROTO_OP_SIZE +
      this.PROTO_SEQ_SIZE;

    this.ws = null;
    this.isConnected = false;
    this.reconnectAttempts = 0;
    this.maxReconnectAttempts = 5;
    this.reconnectDelay = 3000;
  }

  /**
   * Encode a message to binary protocol format
   */
  encodeBinaryMessage(version, operation, sequence, body) {
    const bodyBytes = new TextEncoder().encode(body);
    const packLen = this.PROTO_RAW_HEADER_SIZE + bodyBytes.length;
    const buffer = new ArrayBuffer(packLen);
    const view = new DataView(buffer);

    // Write header (Big Endian)
    view.setUint32(0, packLen, false); // packLen
    view.setUint16(4, this.PROTO_RAW_HEADER_SIZE, false); // headerLen
    view.setUint16(6, version, false); // version
    view.setUint32(8, operation, false); // operation
    view.setUint32(12, sequence, false); // sequence

    // Write body
    const bodyView = new Uint8Array(buffer, this.PROTO_RAW_HEADER_SIZE);
    bodyView.set(bodyBytes);

    return buffer;
  }

  /**
   * Decode a binary protocol message
   */
  decodeBinaryMessage(buffer) {
    if (buffer.byteLength < this.PROTO_RAW_HEADER_SIZE) {
      throw new Error(
        `Buffer too small: ${buffer.byteLength} < ${this.PROTO_RAW_HEADER_SIZE}`
      );
    }

    const view = new DataView(buffer);

    const packLen = view.getUint32(0, false);
    const headerLen = view.getUint16(4, false);
    const version = view.getUint16(6, false);
    const operation = view.getUint32(8, false);
    const sequence = view.getUint32(12, false);

    if (headerLen !== this.PROTO_RAW_HEADER_SIZE) {
      throw new Error(
        `Invalid header length: ${headerLen} != ${this.PROTO_RAW_HEADER_SIZE}`
      );
    }

    if (packLen < 0 || packLen > buffer.byteLength) {
      throw new Error(`Invalid pack length: ${packLen}`);
    }

    let body = null;
    if (packLen > this.PROTO_RAW_HEADER_SIZE) {
      const bodyBytes = new Uint8Array(
        buffer,
        this.PROTO_RAW_HEADER_SIZE,
        packLen - this.PROTO_RAW_HEADER_SIZE
      );
      body = new TextDecoder().decode(bodyBytes);
    }

    return { version, operation, sequence, body };
  }

  /**
   * Connect to WebSocket server
   */
  connect(wsUrl, onMessage, onConnect, onDisconnect, onError) {
    this.ws = new WebSocket(wsUrl);

    this.ws.onopen = () => {
      this.isConnected = true;
      this.reconnectAttempts = 0;
      console.log("✅ WebSocket connected");
      if (onConnect) onConnect();
    };

    this.ws.onmessage = (event) => {
      try {
        let data = event.data;
        if (data instanceof Blob) {
          data
            .arrayBuffer()
            .then((buffer) => {
              const msg = this.decodeBinaryMessage(buffer);
              if (onMessage) onMessage(msg);
            })
            .catch((e) => {
              console.error("Blob conversion error:", e);
              if (onError) onError("Message conversion error");
            });
          return;
        } else if (!(data instanceof ArrayBuffer)) {
          console.error("Unexpected data type:", typeof data, data);
          if (onError) onError("Unexpected message format");
          return;
        }

        const msg = this.decodeBinaryMessage(data);
        if (onMessage) onMessage(msg);
      } catch (e) {
        console.error("Message parse error:", e);
        if (onError) onError("Message parse error: " + e.message);
      }
    };

    this.ws.onclose = (event) => {
      this.isConnected = false;
      console.log(`❌ WebSocket disconnected (code: ${event.code})`);
      if (onDisconnect) onDisconnect(event.code);

      // Auto-reconnect logic
      if (
        event.code !== 1000 &&
        this.reconnectAttempts < this.maxReconnectAttempts
      ) {
        this.reconnectAttempts++;
        console.log(
          `🔄 Reconnecting in ${this.reconnectDelay / 1000}s... (attempt ${
            this.reconnectAttempts
          }/${this.maxReconnectAttempts})`
        );
        setTimeout(() => {
          this.connect(wsUrl, onMessage, onConnect, onDisconnect, onError);
        }, this.reconnectDelay);
      }
    };

    this.ws.onerror = () => {
      console.error("❌ WebSocket error");
      if (onError) onError("Connection error");
    };
  }

  /**
   * Send a message
   */
  send(operation, data) {
    if (!this.isConnected || !this.ws) {
      console.warn("⚠️ Cannot send message: not connected");
      return false;
    }

    const messageBuffer = this.encodeBinaryMessage(
      1,
      operation,
      (Date.now() / 1000) | 0,
      JSON.stringify(data)
    );
    this.ws.send(messageBuffer);
    return true;
  }

  /**
   * Disconnect from WebSocket
   */
  disconnect() {
    if (this.ws) {
      this.ws.close(1000, "User disconnect");
      this.ws = null;
    }
    this.isConnected = false;
  }
}

/**
 * Utility functions
 */
class Utils {
  /**
   * Generate a random username
   */
  static generateRandomUsername() {
    const adjectives = [
      "Happy",
      "Clever",
      "Brave",
      "Wise",
      "Swift",
      "Bright",
      "Calm",
      "Eager",
      "Friendly",
      "Gentle",
      "Lucky",
      "Smart",
      "Quick",
      "Bold",
      "Kind",
      "Cool",
      "Wild",
      "Sweet",
      "Sharp",
      "Fast",
    ];
    const nouns = [
      "Panda",
      "Tiger",
      "Eagle",
      "Dolphin",
      "Lion",
      "Wolf",
      "Bear",
      "Fox",
      "Cat",
      "Dog",
      "Rabbit",
      "Owl",
      "Shark",
      "Falcon",
      "Dragon",
      "Phoenix",
      "Turtle",
      "Butterfly",
      "Penguin",
      "Koala",
    ];

    const adjective = adjectives[Math.floor(Math.random() * adjectives.length)];
    const noun = nouns[Math.floor(Math.random() * nouns.length)];
    const number = Math.floor(Math.random() * 1000);

    return `${adjective}${noun}${number}`;
  }

  /**
   * Format current time
   */
  static getCurrentTime() {
    return new Date().toLocaleTimeString();
  }

  /**
   * Constrain a position within bounds
   */
  static constrainPosition(x, y, minX, minY, maxX, maxY) {
    const constrainedX = Math.max(minX, Math.min(x, maxX));
    const constrainedY = Math.max(minY, Math.min(y, maxY));
    return { x: constrainedX, y: constrainedY };
  }

  /**
   * Calculate distance between two points
   */
  static calculateDistance(x1, y1, x2, y2) {
    const dx = x2 - x1;
    const dy = y2 - y1;
    return Math.sqrt(dx * dx + dy * dy);
  }
}
