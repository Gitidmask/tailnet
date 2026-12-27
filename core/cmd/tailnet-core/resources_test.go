package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestP1ApplyDefaultMemoryLimitHelper(t *testing.T) {
	var logs []string
	logf := func(format string, args ...any) {
		logs = append(logs, format)
	}

	var setValues []int64
	setLimit := func(value int64) int64 {
		setValues = append(setValues, value)
		return 1234
	}
	applied := applyDefaultMemoryLimit(
		func(string) (string, bool) { return "", false },
		setLimit,
		logf,
	)
	if !applied || !reflect.DeepEqual(setValues, []int64{512 << 20}) {
		t.Fatalf("unset GOMEMLIMIT: applied=%v setValues=%v, want 512 MiB", applied, setValues)
	}
	if len(logs) != 1 || !strings.Contains(strings.ToLower(logs[0]), "512") {
		t.Fatalf("unset GOMEMLIMIT logs = %v, want default explanation", logs)
	}

	logs = nil
	setValues = nil
	applied = applyDefaultMemoryLimit(
		func(key string) (string, bool) {
			if key == "GOMEMLIMIT" {
				return "1GiB", true
			}
			return "", false
		},
		setLimit,
		logf,
	)
	if applied || len(setValues) != 0 {
		t.Fatalf("set GOMEMLIMIT: applied=%v setValues=%v, want override preserved", applied, setValues)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "GOMEMLIMIT") {
		t.Fatalf("set GOMEMLIMIT logs = %v, want override explanation", logs)
	}

	logs = nil
	setValues = nil
	applied = applyDefaultMemoryLimit(
		func(string) (string, bool) { return "", true },
		setLimit,
		logf,
	)
	if !applied || !reflect.DeepEqual(setValues, []int64{512 << 20}) {
		t.Fatalf("empty GOMEMLIMIT: applied=%v setValues=%v, want default", applied, setValues)
	}
}

func TestP1RotatingLogWriteTriggersRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tailnet-core.log")
	file, err := openRotatingLog(path, 32)
	if err != nil {
		t.Fatalf("openRotatingLog() = %v", err)
	}
	t.Cleanup(func() { _ = file.Close() })

	if _, err := file.Write(bytes.Repeat([]byte("a"), 20)); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(bytes.Repeat([]byte("b"), 20)); err != nil {
		t.Fatal(err)
	}
	oldData, err := os.ReadFile(path + ".old")
	if err != nil {
		t.Fatalf("read rotated log: %v", err)
	}
	if len(oldData) != 40 {
		t.Fatalf("rotated log size = %d, want 40", len(oldData))
	}
	activeData, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(activeData) != 0 {
		t.Fatalf("active log after rotation = %q, want empty", activeData)
	}
	if _, err := file.Write([]byte("next")); err != nil {
		t.Fatal(err)
	}
	activeData, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(activeData) != "next" {
		t.Fatalf("active log = %q, want next", activeData)
	}
	if _, err := os.Stat(path + ".old.old"); !os.IsNotExist(err) {
		t.Fatalf("unexpected second old log: %v", err)
	}
}
