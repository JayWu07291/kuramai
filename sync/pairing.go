package sync

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"strings"
)

const recoveryKeySize = keyIDSize + keySize + 4

var (
	PairPrefix        = strings.Join([]string{"kuramai-pair", "v1", ""}, ":")
	RecoveryKeyPrefix = strings.Join([]string{"kuramai-key", "v1", ""}, ":")
)

type pairPayload struct {
	Env             string `json:"env"`
	Endpoint        string `json:"endpoint"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	KeyID           string `json:"key_id"`
	Key             string `json:"key"`
}

func EncodePair(creds Credentials) (string, error) {
	if err := creds.Validate(); err != nil {
		return "", err
	}
	raw, err := json.Marshal(pairPayload{
		Env: creds.Env, Endpoint: creds.Endpoint, Bucket: creds.Bucket,
		AccessKeyID: creds.AccessKeyID, SecretAccessKey: creds.SecretAccessKey,
		KeyID: creds.KeyID, Key: base64.RawURLEncoding.EncodeToString(creds.Key),
	})
	if err != nil {
		return "", err
	}
	return PairPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func DecodePair(raw, expectedChannel string) (Credentials, error) {
	body, ok := strings.CutPrefix(strings.TrimSpace(raw), PairPrefix)
	if !ok {
		return Credentials{}, fmt.Errorf("配對字串要以 %s 開頭：%w", PairPrefix, ErrInvalidPairing)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return Credentials{}, fmt.Errorf("配對字串不是 base64url：%w", ErrInvalidPairing)
	}
	var p pairPayload
	if err := json.Unmarshal(decoded, &p); err != nil {
		return Credentials{}, fmt.Errorf("配對字串內容不是 JSON：%w", ErrInvalidPairing)
	}
	key, err := base64.RawURLEncoding.DecodeString(p.Key)
	if err != nil {
		return Credentials{}, fmt.Errorf("配對字串的 key 不是 base64url：%w", ErrInvalidPairing)
	}
	creds := Credentials{
		Env: p.Env, Endpoint: p.Endpoint, Bucket: p.Bucket,
		AccessKeyID: p.AccessKeyID, SecretAccessKey: p.SecretAccessKey,
		KeyID: p.KeyID, Key: key,
	}
	if err := creds.Validate(); err != nil {
		return Credentials{}, fmt.Errorf("%w：%w", ErrInvalidPairing, err)
	}
	if creds.Env != expectedChannel {
		return Credentials{}, fmt.Errorf("配對字串是 %s 環境，這個 App 是 %s：%w", creds.Env, expectedChannel, ErrEnvMismatch)
	}
	return creds, nil
}

func EncodeRecoveryKey(keyID string, key []byte) (string, error) {
	id, err := decodeKeyID(keyID)
	if err != nil {
		return "", err
	}
	if len(key) != keySize {
		return "", fmt.Errorf("快照金鑰要 %d bytes，收到 %d bytes", keySize, len(key))
	}
	raw := make([]byte, 0, recoveryKeySize)
	raw = append(append(raw, id...), key...)
	raw = binary.BigEndian.AppendUint32(raw, crc32.ChecksumIEEE(raw))
	return RecoveryKeyPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func DecodeRecoveryKey(raw string) (keyID string, key []byte, err error) {
	body, ok := strings.CutPrefix(strings.TrimSpace(raw), RecoveryKeyPrefix)
	if !ok {
		return "", nil, fmt.Errorf("復原金鑰要以 %s 開頭：%w", RecoveryKeyPrefix, ErrCorruptRecoveryKey)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil || len(decoded) != recoveryKeySize {
		return "", nil, fmt.Errorf("復原金鑰長度或編碼不對：%w", ErrCorruptRecoveryKey)
	}
	if binary.BigEndian.Uint32(decoded[keyIDSize+keySize:]) != crc32.ChecksumIEEE(decoded[:keyIDSize+keySize]) {
		return "", nil, fmt.Errorf("復原金鑰校驗碼不符：%w", ErrCorruptRecoveryKey)
	}
	return fmt.Sprintf("%x", decoded[:keyIDSize]), decoded[keyIDSize : keyIDSize+keySize], nil
}
