package main

import (
	"bytes"
	"io"
	"testing"
)

func TestWriteThenReadRoundTrips(t *testing.T) {
	var buf bytes.Buffer
	payload := []byte(`{"type":"done","path":"/x"}`)
	if err := WriteMessage(&buf, payload); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := ReadMessage(&buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("got %q want %q", got, payload)
	}
}

func TestWriteUsesLittleEndianLengthPrefix(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteMessage(&buf, []byte("ab")); err != nil {
		t.Fatal(err)
	}
	got := buf.Bytes()
	want := []byte{0x02, 0x00, 0x00, 0x00, 'a', 'b'}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestReadReturnsEOFOnClosedPipe(t *testing.T) {
	_, err := ReadMessage(bytes.NewReader(nil))
	if err != io.EOF {
		t.Fatalf("got %v want EOF", err)
	}
}
