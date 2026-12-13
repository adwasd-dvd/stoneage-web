package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var errSaveInUse = errors.New("存档已被另一个服务端进程占用")

func lockSave(dbPath string) (*os.File, error) {
	if dbPath == "" {
		return nil, fmt.Errorf("未配置存档路径")
	}
	path, err := filepath.EvalSymlinks(dbPath)
	if os.IsNotExist(err) {
		// A new database has no file to resolve yet.
		dir, dirErr := filepath.EvalSymlinks(filepath.Dir(dbPath))
		if dirErr != nil {
			return nil, dirErr
		}
		path = filepath.Join(dir, filepath.Base(dbPath))
		if _, statErr := os.Lstat(path); !os.IsNotExist(statErr) {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	// Keep the lock file in place so all instances contend on the same inode.
	// Closing the descriptor (including on process exit) releases the lock.
	file, err := os.OpenFile(path+".saserver.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockSaveFile(file); err != nil {
		file.Close()
		return nil, fmt.Errorf("锁定存档 %s: %w", dbPath, err)
	}
	return file, nil
}
