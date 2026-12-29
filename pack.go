package main

import (
	"archive/zip"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	encMagic      = "QJENC1"
	encSaltSize   = 16
	encKeyLen     = 32
	encIterations = 100_000
)

func deriveKey(passphrase string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, passphrase, salt, encIterations, encKeyLen)
}

func encryptBytes(plain []byte, passphrase string) ([]byte, error) {
	salt := make([]byte, encSaltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	key, err := deriveKey(passphrase, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	ciphertext := gcm.Seal(nil, nonce, plain, nil)

	var buf bytes.Buffer
	buf.WriteString(encMagic)
	buf.Write(salt)
	buf.Write(nonce)
	buf.Write(ciphertext)
	return buf.Bytes(), nil
}

func decryptBytes(data []byte, passphrase string) ([]byte, error) {
	headerLen := len(encMagic) + encSaltSize
	if len(data) < headerLen || string(data[:len(encMagic)]) != encMagic {
		return nil, errors.New("not a valid encrypted QJ archive")
	}
	salt := data[len(encMagic):headerLen]
	key, err := deriveKey(passphrase, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonceStart := headerLen
	nonceEnd := nonceStart + gcm.NonceSize()
	if len(data) < nonceEnd {
		return nil, errors.New("corrupted encrypted QJ archive")
	}
	nonce := data[nonceStart:nonceEnd]
	ciphertext := data[nonceEnd:]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, errors.New("decryption failed: wrong passphrase or corrupted file")
	}
	return plain, nil
}

// PackVault compresses a folder vault into a standard .qjz zip archive.
// If passphrase is non-empty, the archive is encrypted with AES-256-GCM.
func PackVault(vaultDir, outPath, passphrase string) error {
	absRoot, err := filepath.Abs(vaultDir)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(strings.ToLower(outPath), ".qjz") {
		outPath += ".qjz"
	}

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)

	walkErr := filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return err
		}
		w, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(w, in)
		return err
	})

	if closeErr := zw.Close(); walkErr != nil {
		return walkErr
	} else if closeErr != nil {
		return closeErr
	}

	payload := zipBuf.Bytes()
	if passphrase != "" {
		payload, err = encryptBytes(payload, passphrase)
		if err != nil {
			return err
		}
	}

	tmpPath := outPath + ".tmp"
	if err := os.WriteFile(tmpPath, payload, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpPath, outPath)
}

// UnpackVault extracts a plain or AES-256-GCM encrypted .qjz archive into destDir,
// blocking zip-slip path traversal.
func UnpackVault(zipPath, destDir, passphrase string) error {
	raw, err := os.ReadFile(zipPath)
	if err != nil {
		return err
	}

	if bytes.HasPrefix(raw, []byte(encMagic)) {
		if passphrase == "" {
			return errors.New("archive is encrypted; pass -key <passphrase> or set QJ_KEY")
		}
		raw, err = decryptBytes(raw, passphrase)
		if err != nil {
			return err
		}
	}

	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return err
	}

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return err
	}

	for _, file := range zr.File {
		target := filepath.Join(absDest, filepath.FromSlash(file.Name))
		absTarget, err := filepath.Abs(target)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(absDest, absTarget)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("zip-slip blocked: %q escapes destination", file.Name)
		}

		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(absTarget, 0o755); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(absTarget), 0o755); err != nil {
			return err
		}
		rc, err := file.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(absTarget)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		rc.Close()
		out.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}