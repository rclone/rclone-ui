package datadir

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const Identifier = "org.rclone.ui"

const (
	AppDB      = "app.db"
	AgentsFile = "agents.json"
	LockFile   = "core.lock"
	LogsDir    = "logs"
	RunDirName = "run"
	CacheDir   = "cache"
	// ConfigsDir holds a folder for each config file other than rclone's default, with that
	// file's own AppDB and CacheDir.
	ConfigsDir = "configs"
)

var ErrLocked = errors.New("the data directory is in use by another copy of Rclone UI")

// Default returns the OS local data directory joined with Identifier. That is
// ~/Library/Application Support on macOS, $XDG_DATA_HOME (or ~/.local/share) on Linux, and
// %LOCALAPPDATA% on Windows. A portable copy uses the data folder next to its executable
// instead.
func Default() (string, error) {
	if root, ok := Portable(); ok {
		return filepath.Join(root, PortableDir), nil
	}
	local, err := localDataDir()
	if err != nil {
		return "", fmt.Errorf("could not resolve the local data directory: %w", err)
	}
	return filepath.Join(local, Identifier), nil
}

// Lock creates dir (0700) if needed and takes an OS lock on <dir>/core.lock. It keeps trying until
// wait has passed. The lock is released when the process ends (or execs), so a crash never leaves
// it held.
func Lock(ctx context.Context, dir string, wait time.Duration) (release func(), err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, LockFile)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		ok, err := tryLock(f)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if ok {
			return func() {
				unlock(f)
				_ = f.Close()
			}, nil
		}
		left := time.Until(deadline)
		if left <= 0 {
			_ = f.Close()
			return nil, fmt.Errorf("%w (%s is held); stop it first", ErrLocked, path)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(min(left, 250*time.Millisecond)):
		}
	}
}

// A Unix socket's path has a length limit (sun_path is 104 bytes on macOS, including the NUL, and
// 108 on Linux and Windows). So the children's sockets are kept in a short folder of their own
// (SocketDir). MaxSocketName is the longest socket name that the folder leaves room for.
const (
	maxSocketPath = 103
	MaxSocketName = 24
)

// RunDir returns the folder for children.json and the children's one-time key files. It is
// override when given, or else <data>/run, however long that path is. The folder is created with
// mode 0700 and must belong to this user.
func RunDir(dataDir, override string) (string, error) {
	dir := override
	if dir == "" {
		abs, err := filepath.Abs(dataDir)
		if err != nil {
			return "", err
		}
		dir = filepath.Join(abs, RunDirName)
	}
	return privateDir(dir)
}

// SocketDir returns the folder for the children's sockets. It is override when given
// ($APP_RUN_DIR), or else $XDG_RUNTIME_DIR/rcui-<8 hex>, or else <temp>/rcui-<uid>-<8 hex>. The
// hex comes from a hash of the data dir's absolute path, so two data dirs never share a folder. A
// socket's path there stays short however long the data dir's path is. The folder is created with
// mode 0700 and must belong to this user.
func SocketDir(dataDir, override string) (string, error) {
	dir := override
	if dir == "" {
		abs, err := filepath.Abs(dataDir)
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256([]byte(abs))
		tag := hex.EncodeToString(sum[:4])
		if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" && filepath.IsAbs(xdg) {
			dir = filepath.Join(xdg, "rcui-"+tag)
		} else {
			dir = filepath.Join(os.TempDir(), "rcui-"+uidPrefix()+tag)
		}
	}
	return privateDir(dir)
}

func privateDir(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := ownPrivateDir(dir); err != nil {
		return "", fmt.Errorf("%s: %w", dir, err)
	}
	return dir, nil
}
