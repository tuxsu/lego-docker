package storage_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/tuxsu/lego-docker/internal/storage"
)

func TestAtomicJSONPreservesPreviousOnEncodingFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "result.json")
	if err := storage.WriteJSON(path, map[string]int{"revision": 1}); err != nil {
		t.Fatal(err)
	}
	if err := storage.WriteJSON(path, make(chan int)); err == nil {
		t.Fatal("unsupported value accepted")
	}
	var result struct {
		Revision int `json:"revision"`
	}
	if err := storage.ReadJSON(path, &result); err != nil || result.Revision != 1 {
		t.Fatalf("previous result lost: %+v, %v", result, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary files remain: %v, %v", entries, err)
	}
}

func TestReadersNeverSeePartialJSON(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("atomic rename during an open read is a Linux production contract")
	}
	path := filepath.Join(t.TempDir(), "state.json")
	if err := storage.WriteJSON(path, map[string]int{"revision": 0}); err != nil {
		t.Fatal(err)
	}
	var readers sync.WaitGroup
	finished := make(chan struct{})
	readers.Add(1)
	go func() {
		defer readers.Done()
		for {
			select {
			case <-finished:
				return
			default:
				var result map[string]int
				if err := storage.ReadJSON(path, &result); err != nil {
					t.Errorf("reader observed incomplete state: %v", err)
					return
				}
			}
		}
	}()
	for revision := 1; revision <= 25; revision++ {
		if err := storage.WriteJSON(path, map[string]int{"revision": revision}); err != nil {
			t.Error(err)
			break
		}
	}
	close(finished)
	readers.Wait()
}

func TestLockContentionCancellationAndReuse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "certificate.lock")
	release, err := storage.Lock(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if unexpectedRelease, err := storage.Lock(ctx, path); !errors.Is(err, context.DeadlineExceeded) {
		if unexpectedRelease != nil {
			_ = unexpectedRelease()
		}
		t.Fatalf("contending lock: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if err := release(); err != nil {
		t.Fatalf("release must be idempotent: %v", err)
	}
	release, err = storage.Lock(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("persistent lock file removed: %v", err)
	}
}

func TestLockReleasedAfterProcessDeath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "process.lock")
	command := exec.Command(os.Args[0], "-test.run=^TestLockProcessHelper$")
	command.Env = append(os.Environ(), "LEGO_TEST_LOCK="+path)
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	input, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = command.Process.Kill()
		_ = command.Wait()
	}()
	ready := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(output)
		if scanner.Scan() {
			ready <- scanner.Text()
		} else {
			ready <- ""
		}
	}()
	select {
	case line := <-ready:
		if line != "locked" {
			t.Fatalf("helper failed: %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("helper did not acquire lock")
	}
	if err := command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = command.Wait()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	release, err := storage.Lock(ctx, path)
	if err != nil {
		t.Fatalf("OS did not release lock: %v", err)
	}
	defer release()
}

func TestLockProcessHelper(t *testing.T) {
	path := os.Getenv("LEGO_TEST_LOCK")
	if path == "" {
		return
	}
	release, err := storage.Lock(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, _ = os.Stdout.WriteString("locked\n")
	var buffer [1]byte
	_, _ = os.Stdin.Read(buffer[:])
}

func TestRejectLinksAndApplyPrivatePermissions(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "private.json")
	if err := storage.WriteJSON(path, json.RawMessage(`{"ok":true}`)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("state permissions: %o", info.Mode().Perm())
	}
	link := filepath.Join(directory, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := storage.WriteFile(link, []byte("bad"), 0600); err == nil {
		t.Fatal("symlink accepted")
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "{\"ok\":true}\n" {
		t.Fatalf("symlink target overwritten: %q, %v", content, err)
	}
}
