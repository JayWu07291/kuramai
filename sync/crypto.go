package sync

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"fmt"
	"io"
)

const (
	snapshotMagic   = "KRM1"
	snapshotVersion = 0x01
	keyIDSize       = 8
	keySize         = 32
	nonceSize       = 12
	versionOffset   = len(snapshotMagic)
	keyIDOffset     = versionOffset + 1
	nonceOffset     = keyIDOffset + keyIDSize
	headerSize      = nonceOffset + nonceSize
)

func NewSnapshotKey(r io.Reader) (keyID string, key []byte, err error) {
	raw := make([]byte, keyIDSize+keySize)
	if _, err := io.ReadFull(r, raw); err != nil {
		return "", nil, fmt.Errorf("產生快照金鑰：%w", err)
	}
	return hex.EncodeToString(raw[:keyIDSize]), raw[keyIDSize:], nil
}

func SealSnapshot(rawDB []byte, keyID string, key []byte, r io.Reader) ([]byte, error) {
	id, err := decodeKeyID(keyID)
	if err != nil {
		return nil, err
	}
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	var zipped bytes.Buffer
	zw := gzip.NewWriter(&zipped)
	if _, err := zw.Write(rawDB); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	header := make([]byte, headerSize, headerSize+zipped.Len()+aead.Overhead())
	copy(header, snapshotMagic)
	header[versionOffset] = snapshotVersion
	copy(header[keyIDOffset:], id)
	nonce := header[nonceOffset:]
	if _, err := io.ReadFull(r, nonce); err != nil {
		return nil, fmt.Errorf("產生 GCM nonce：%w", err)
	}
	return aead.Seal(header, nonce, zipped.Bytes(), header), nil
}

func PeekKeyID(blob []byte) (string, error) {
	if len(blob) < headerSize || string(blob[:versionOffset]) != snapshotMagic {
		return "", fmt.Errorf("快照檔頭不是 %s：%w", snapshotMagic, ErrCorruptSnapshot)
	}
	if blob[versionOffset] != snapshotVersion {
		return "", fmt.Errorf("快照格式版本 %d 不認得：%w", blob[versionOffset], ErrCorruptSnapshot)
	}
	return hex.EncodeToString(blob[keyIDOffset:nonceOffset]), nil
}

func OpenSnapshot(blob []byte, keys map[string][]byte) (rawDB []byte, keyID string, err error) {
	keyID, err = PeekKeyID(blob)
	if err != nil {
		return nil, "", err
	}
	key, ok := keys[keyID]
	if !ok {
		return nil, keyID, ErrRecoveryKeyRequired{KeyID: keyID}
	}
	aead, err := newGCM(key)
	if err != nil {
		return nil, keyID, err
	}
	header := blob[:headerSize]
	zipped, err := aead.Open(nil, header[nonceOffset:], blob[headerSize:], header)
	if err != nil {
		return nil, keyID, fmt.Errorf("快照解密失敗：%w", ErrCorruptSnapshot)
	}
	zr, err := gzip.NewReader(bytes.NewReader(zipped))
	if err != nil {
		return nil, keyID, fmt.Errorf("快照解壓縮：%w", ErrCorruptSnapshot)
	}
	rawDB, err = io.ReadAll(zr)
	if err != nil {
		return nil, keyID, fmt.Errorf("快照解壓縮：%w", ErrCorruptSnapshot)
	}
	return rawDB, keyID, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("快照金鑰要 %d bytes，收到 %d bytes", keySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func decodeKeyID(keyID string) ([]byte, error) {
	id, err := hex.DecodeString(keyID)
	if err != nil || len(id) != keyIDSize || hex.EncodeToString(id) != keyID {
		return nil, fmt.Errorf("key_id %q 要是 16 碼小寫 hex", keyID)
	}
	return id, nil
}
