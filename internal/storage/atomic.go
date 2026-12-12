// Package storage owns the atomic writes shared by user settings, history and indexes.
package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func WriteJSON(path string, value any) error {
	return write(path, func(file *os.File) error {
		return json.NewEncoder(file).Encode(value)
	})
}

func WriteFile(path string, contents []byte) error {
	return write(path, func(file *os.File) error {
		_, err := file.Write(contents)
		return err
	})
}

func write(path string, encode func(*os.File) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".write-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = encode(file)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}
