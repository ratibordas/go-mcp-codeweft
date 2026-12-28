//go:build !windows

package project

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"
)

// Lock the directory inode, so aliases contend across local clients and
// read-only checkouts need no lock file. Closing the descriptor releases it.
func LockWriter(ctx context.Context, root string) (*os.File, error) {
	dir, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			dir.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			dir.Close()
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}
