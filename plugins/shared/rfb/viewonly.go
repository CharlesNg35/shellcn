package rfb

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
)

// Client→server messages beyond the core set that browsers send.
const (
	msgEnableContinuousUpdates = 150
	msgClientFence             = 248
	msgXVP                     = 250
	msgSetDesktopSize          = 251
	qemuAudio                  = 1
)

// FilterViewOnly relays the browser's RFB messages from src to dst and drops
// every one that acts on the remote: keys, pointer, clipboard, scancodes,
// power operations and resize requests. Display negotiation passes through.
// An unknown message ends the stream, since its length cannot be skipped.
func FilterViewOnly(dst io.Writer, src io.Reader) error {
	r := bufio.NewReader(src)
	for {
		msg, forward, err := readClientMessage(r)
		if err != nil {
			return ignoreEOF(err)
		}
		if !forward {
			continue
		}
		if _, err := dst.Write(msg); err != nil {
			return err
		}
	}
}

// readClientMessage reads one whole client message and reports whether a
// view-only session may forward it. Dropped clipboard payloads are skipped
// without being buffered.
func readClientMessage(r *bufio.Reader) ([]byte, bool, error) {
	t, err := r.ReadByte()
	if err != nil {
		return nil, false, err
	}
	fixed := func(n int, forward bool) ([]byte, bool, error) {
		msg := make([]byte, 1+n)
		msg[0] = t
		_, err := io.ReadFull(r, msg[1:])
		return msg, forward, err
	}
	switch t {
	case msgSetPixelFormat:
		return fixed(19, true)
	case msgFramebufferUpdateRequest:
		return fixed(9, true)
	case msgEnableContinuousUpdates:
		return fixed(9, true)
	case msgKeyEvent:
		return fixed(7, false)
	case msgPointerEvent:
		return fixed(5, false)
	case msgXVP:
		return fixed(3, false)
	case msgSetEncodings:
		head, _, err := fixed(3, true)
		if err != nil {
			return nil, false, err
		}
		n := int(binary.BigEndian.Uint16(head[2:]))
		body := make([]byte, 4*n)
		if _, err := io.ReadFull(r, body); err != nil {
			return nil, false, err
		}
		return append(head, body...), true, nil
	case msgClientFence:
		head, _, err := fixed(8, true)
		if err != nil {
			return nil, false, err
		}
		body := make([]byte, int(head[8]))
		if _, err := io.ReadFull(r, body); err != nil {
			return nil, false, err
		}
		return append(head, body...), true, nil
	case msgClientCutText:
		head := make([]byte, 7)
		if _, err := io.ReadFull(r, head); err != nil {
			return nil, false, err
		}
		n := int64(int32(binary.BigEndian.Uint32(head[3:])))
		if n < 0 {
			n = -n
		}
		_, err := io.CopyN(io.Discard, r, n)
		return nil, false, err
	case msgSetDesktopSize:
		head := make([]byte, 7)
		if _, err := io.ReadFull(r, head); err != nil {
			return nil, false, err
		}
		_, err := io.CopyN(io.Discard, r, 16*int64(head[5]))
		return nil, false, err
	case msgQEMU:
		sub, err := r.ReadByte()
		if err != nil {
			return nil, false, err
		}
		switch sub {
		case qemuExtendedKeyEvent:
			_, err := io.CopyN(io.Discard, r, 10)
			return nil, false, err
		case qemuAudio:
			op := make([]byte, 2)
			if _, err := io.ReadFull(r, op); err != nil {
				return nil, false, err
			}
			msg := append([]byte{t, sub}, op...)
			if binary.BigEndian.Uint16(op) == 2 {
				format := make([]byte, 6)
				if _, err := io.ReadFull(r, format); err != nil {
					return nil, false, err
				}
				msg = append(msg, format...)
			}
			return msg, true, nil
		}
		return nil, false, fmt.Errorf("unsupported qemu client message %d", sub)
	}
	return nil, false, fmt.Errorf("unsupported rfb client message %d", t)
}
