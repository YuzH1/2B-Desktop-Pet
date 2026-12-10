package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const handoffPrefix = "--2b-handoff-v1="

func handoffArgument(pid uint32, nonce [16]byte) string {
	return handoffPrefix + strconv.FormatUint(uint64(pid), 10) + ":" + hex.EncodeToString(nonce[:])
}

func parseHandoffArgument(arg string) (pid uint32, nonce string, ok bool) {
	if !strings.HasPrefix(arg, handoffPrefix) {
		return 0, "", false
	}
	parent, token, split := strings.Cut(arg[len(handoffPrefix):], ":")
	n, err := strconv.ParseUint(parent, 10, 32)
	if !split || n == 0 || err != nil || strconv.FormatUint(n, 10) != parent || len(token) != 32 {
		return 0, "", false
	}
	if _, err := hex.DecodeString(token); err != nil || strings.ToLower(token) != token {
		return 0, "", false
	}
	return uint32(n), token, true
}

// Used only after the replacement has drawn a visible frame. A failed
// signal must not make a later launch pick a candidate that never committed.
func commitUpdate(root string, selected installRecord, signal func() error) error {
	path := filepath.Join(root, updateState)
	previous, err := readSmall(path, 4096)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	data, err := json.Marshal(selected)
	if err != nil {
		return err
	}
	if err = atomicUpdateWrite(path, data); err != nil {
		return err
	}
	if err := signal(); err != nil {
		var restore error
		if previous == nil {
			restore = os.Remove(path)
		} else {
			restore = atomicUpdateWrite(path, previous)
		}
		if restore != nil {
			return fmt.Errorf("%w；且无法还原更新记录：%v", err, restore)
		}
		return err
	}
	return nil
}
