package blazewavepulse

// outFrame is one encoded server frame waiting in a session queue.
type outFrame struct {
	buf      *refBuf
	n        int32
	queuedAt int64
}

func (f outFrame) bytes() []byte {
	if f.buf == nil || f.n <= 0 {
		return nil
	}
	return f.buf.bytes(int(f.n))
}

func serverFrameHeaderLen(payloadLen int) int {
	if payloadLen >= 126 && payloadLen <= 0xFFFF {
		return 4
	}
	if payloadLen > 0xFFFF {
		return 10
	}
	return 2
}

func encodeBroadcastFrame(version, operation, sequence int32, body []byte) outFrame {
	payloadLen := _protoRawHeaderSize + len(body)
	hdrLen := serverFrameHeaderLen(payloadLen)
	n := hdrLen + payloadLen
	buf := defaultBufs.acquire(n)
	wire := buf.bytes(n)
	wire[0] = 0x82
	switch hdrLen {
	case 2:
		wire[1] = byte(payloadLen)
	case 4:
		wire[1] = 126
		wire[2] = byte(payloadLen >> 8)
		wire[3] = byte(payloadLen)
	default:
		wire[1] = 127
		for i := 0; i < 8; i++ {
			wire[2+i] = byte(payloadLen >> (56 - 8*i))
		}
	}
	fillProtoHeader(wire[hdrLen:hdrLen+_protoRawHeaderSize], &Proto{
		Version: version, Operation: operation, Sequence: sequence, Body: body,
	})
	copy(wire[hdrLen+_protoRawHeaderSize:], body)
	return outFrame{buf: buf, n: int32(n)}
}

func serverFramePayload(frame []byte) ([]byte, bool) {
	if len(frame) < 2 {
		return nil, false
	}
	n := int(frame[1] & 0x7f)
	off := 2
	switch n {
	case 126:
		if len(frame) < 4 {
			return nil, false
		}
		n = int(frame[2])<<8 | int(frame[3])
		off = 4
	case 127:
		if len(frame) < 10 {
			return nil, false
		}
		n = 0
		for i := 0; i < 8; i++ {
			n = n<<8 | int(frame[2+i])
		}
		off = 10
	}
	if n < 0 || len(frame) < off+n {
		return nil, false
	}
	return frame[off : off+n], true
}

func decodeOutFrame(frame outFrame) (Proto, error) {
	payload, ok := serverFramePayload(frame.bytes())
	if !ok {
		return Proto{}, ErrProtoPackLen
	}
	var msg Proto
	if err := msg.ReadBinary(payload); err != nil {
		return Proto{}, err
	}
	return msg, nil
}
