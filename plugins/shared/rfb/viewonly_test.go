package rfb

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"testing"
	"time"
)

func cutText(n int32, payload string) []byte {
	msg := []byte{msgClientCutText, 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(msg[4:], uint32(n))
	return append(msg, payload...)
}

func TestFilterViewOnlyDropsInputAndKeepsDisplayMessages(t *testing.T) {
	pixelFormat := append([]byte{msgSetPixelFormat, 0, 0, 0}, make([]byte, 16)...)
	encodings := []byte{msgSetEncodings, 0, 0, 2, 0, 0, 0, 0, 0xff, 0xff, 0xfe, 0xfe}
	update := []byte{msgFramebufferUpdateRequest, 1, 0, 0, 0, 0, 0, 10, 0, 10}
	continuous := []byte{msgEnableContinuousUpdates, 1, 0, 0, 0, 0, 0, 10, 0, 10}
	fence := []byte{msgClientFence, 0, 0, 0, 0, 0, 0, 1, 2, 'a', 'b'}
	audio := []byte{msgQEMU, qemuAudio, 0, 2, 1, 2, 0, 0, 0xac, 0x44}
	input := [][]byte{
		{msgKeyEvent, 1, 0, 0, 0, 0, 0, 'a'},
		{msgPointerEvent, 1, 0, 5, 0, 5},
		cutText(5, "hello"),
		cutText(-4, "\x00\x00\x00\x01"),
		{msgQEMU, qemuExtendedKeyEvent, 0, 1, 0, 0, 0, 'a', 0, 0, 0, 0x1e},
		{msgXVP, 0, 1, 4},
		append([]byte{msgSetDesktopSize, 0, 0x07, 0x80, 0x04, 0x38, 1, 0}, make([]byte, 16)...),
	}

	var in bytes.Buffer
	var want bytes.Buffer
	for _, m := range [][]byte{pixelFormat, encodings, update, continuous, fence, audio} {
		in.Write(m)
		want.Write(m)
		for _, drop := range input {
			in.Write(drop)
		}
	}
	var out bytes.Buffer
	if err := FilterViewOnly(&out, &in); err != nil {
		t.Fatalf("filter: %v", err)
	}
	if !bytes.Equal(out.Bytes(), want.Bytes()) {
		t.Fatalf("forwarded %v\nwant      %v", out.Bytes(), want.Bytes())
	}
}

func TestFilterViewOnlyRejectsUnknownMessages(t *testing.T) {
	if err := FilterViewOnly(io.Discard, bytes.NewReader([]byte{200, 1, 2, 3})); err == nil {
		t.Fatal("an unknown message cannot be skipped and must end the stream")
	}
}

func TestBridgeDesktopViewOnlyNeverForwardsInput(t *testing.T) {
	browserSide, browser := pipe(t)
	upstreamSide, upstream := pipe(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	si := buildServerInit(10, 10, "vm")
	go func() { _ = BridgeDesktop(ctx, browserSide, upstreamSide, si, true) }()

	clientHandshake(t, browser)
	if _, err := io.ReadFull(browser, make([]byte, len(si))); err != nil {
		t.Fatal(err)
	}
	update := []byte{msgFramebufferUpdateRequest, 0, 0, 0, 0, 0, 0, 10, 0, 10}
	go func() {
		_, _ = browser.Write([]byte{msgKeyEvent, 1, 0, 0, 0, 0, 0, 'a'})
		_, _ = browser.Write(cutText(3, "pwn"))
		_, _ = browser.Write(update)
	}()
	_ = upstream.SetReadDeadline(time.Now().Add(5 * time.Second))
	got := make([]byte, len(update))
	if _, err := io.ReadFull(upstream, got); err != nil || !bytes.Equal(got, update) {
		t.Fatalf("upstream got %v (%v), want only the update request", got, err)
	}
}
