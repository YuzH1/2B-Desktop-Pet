package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestHandoffTicketParsing(t *testing.T) {
	const nonce = "cd000000000000000000000000000000"
	got := handoffArgument(4321, [16]byte{0xcd})
	p, n, ok := parseHandoffArgument(got)
	if !ok || p != 4321 || n != nonce {
		t.Fatalf("valid ticket rejected: %s %v %q", got, p, n)
	}
	for _, arg := range []string{"", handoffPrefix, handoffPrefix + "0:" + nonce, handoffPrefix + "01:" + nonce,
		handoffPrefix + "4294967296:" + nonce, handoffPrefix + "1:" + nonce + ":x", handoffPrefix + "1:" + nonce[1:],
		handoffPrefix + "1:xd" + nonce[2:]} {
		if _, _, ok := parseHandoffArgument(arg); ok {
			t.Errorf("invalid ticket was accepted: %q", arg)
		}
	}
}

func TestCommitUpdateRevertsUnacknowledgedSelection(t *testing.T) {
	record := installRecord{Tag: "v1.9.4", Digest: "new", Size: 1}
	for _, prior := range [][]byte{nil, []byte(`{"tag":"v1.9.3","digest":"old","size":1}`)} {
		dir := t.TempDir()
		path := filepath.Join(dir, updateState)
		if prior != nil {
			if err := os.WriteFile(path, prior, 0600); err != nil {
				t.Fatal(err)
			}
		}
		lost := errors.New("the replacement stopped before commit")
		err := commitUpdate(dir, record, func() error {
			v, err := os.ReadFile(path)
			if err != nil || !bytes.Contains(v, []byte(record.Tag)) {
				t.Errorf("the validated selection has to exist before signalling the replacement: %s, %v", v, err)
			}
			return lost
		})
		if !errors.Is(err, lost) {
			t.Fatalf("failed signal must be diagnosed: %v", err)
		}
		b, err := os.ReadFile(path)
		if prior != nil && (err != nil || !bytes.Equal(prior, b)) || prior == nil && !os.IsNotExist(err) {
			t.Fatalf("the unacknowledged version remained selected: %q, %v", b, err)
		}
		if err = commitUpdate(dir, record, func() error { return nil }); err != nil {
			t.Fatalf("could not commit a confirmed replacement: %v", err)
		}
		b, err = os.ReadFile(path)
		if err != nil || !bytes.Contains(b, []byte(record.Tag)) {
			t.Fatalf("successful replacement not saved: %s %v", b, err)
		}
	}
}

func TestCommitUpdateNeverSignalsWhenSelectionCannotBeWritten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	signalled := false
	if err := commitUpdate(dir, installRecord{Tag: "v1.9.4"}, func() error {
		signalled = true
		return nil
	}); err == nil || signalled {
		t.Fatalf("selection must exist before signalling: err=%v signalled=%v", err, signalled)
	}
}
