// Package config loads configuration without exposing secrets in errors.
package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const maxSecretSize = 64 << 10

// Secret accepts either NAME or NAME_FILE. A file may end in one line ending.
func Secret(name string) (string, error) {
	value := os.Getenv(name)
	path := os.Getenv(name + "_FILE")
	if value != "" && path != "" {
		return "", fmt.Errorf("%s and %s_FILE cannot both be set", name, name)
	}
	if path == "" {
		return value, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("cannot read %s_FILE", name)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSecretSize+1))
	if err != nil || len(data) > maxSecretSize {
		return "", fmt.Errorf("cannot read %s_FILE", name)
	}
	value = strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if value == "" || strings.ContainsAny(value, "\r\n\x00") {
		return "", errors.New(name + "_FILE must contain a non-empty single-line value")
	}
	return value, nil
}
