// Copyright © 2026 Jaime C. Acosta

package main

import (
	"errors"
	"io/fs"
	"os"

	"github.com/compose-spec/compose-go/v2/dotenv"
)

type envFile map[string]string

func readEnvFile(filename string) (envFile, error) {
	file, err := os.Open(filename)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()

	values, err := dotenv.ParseWithLookup(file, os.LookupEnv)
	if err != nil {
		// Parser errors can quote the source line, which may contain credentials.
		return nil, errors.New("could not parse .env. Check assignments and quoting")
	}
	return values, nil
}

func (file envFile) get(name string) string {
	if value, ok := os.LookupEnv(name); ok {
		return value
	}
	return file[name]
}

func (file envFile) or(name, fallback string) string {
	if value := file.get(name); value != "" {
		return value
	}
	return fallback
}
