package c2

import (
	"encoding/base64"
	"os"
)

// The purpose of these thin wrappers:
//   - Make logic in manager.go / handlers more straightforward, avoiding repeated `import os`;
//   - Make it easy to abstract behind interfaces later (e.g. an internal/storage implementation) for unit tests.

func osMkdirAll(path string, perm os.FileMode) error {
	return os.MkdirAll(path, perm)
}

func osWriteFile(path string, data []byte, perm os.FileMode) error {
	return os.WriteFile(path, data, perm)
}

func base64Decode(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}
