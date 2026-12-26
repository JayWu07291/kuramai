package sync

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func testCreds(t *testing.T, env string) Credentials {
	t.Helper()
	id, key := testKey(t)
	return Credentials{Env: env, Endpoint: "https://example.invalid", Bucket: "ledger-test", AccessKeyID: "test-access", SecretAccessKey: "test-secret", KeyID: id, Key: key}
}

func TestAPairingStringDecodesBackOnlyForTheSameChannel(t *testing.T) {
	t.Parallel()
	creds := testCreds(t, "test")
	raw, err := EncodePair(creds)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "kuramai-pair:v1:") || strings.Contains(raw, "=") {
		t.Errorf("配對字串 %q 要以 kuramai-pair:v1: 開頭且不帶 = 填充", raw[:20])
	}
	got, err := DecodePair(raw, "test")
	if err != nil || !reflect.DeepEqual(got, creds) {
		t.Fatalf("解回 %+v（%v），要 %+v", got, err, creds)
	}
	if _, err := DecodePair(raw, "prod"); !errors.Is(err, ErrEnvMismatch) {
		t.Errorf("測試配對字串給正式 App 得到 %v，要 ErrEnvMismatch", err)
	}
}

func TestMalformedPairingStringsAreRejected(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "example", PairPrefix, PairPrefix + "!!!", PairPrefix + "e30", "kuramai-pair:v1:example"} {
		if _, err := DecodePair(raw, "test"); !errors.Is(err, ErrInvalidPairing) {
			t.Errorf("%q 得到 %v，要 ErrInvalidPairing", raw, err)
		}
	}
}

func TestARecoveryKeyRoundTripsAndRejectsAnyCorruption(t *testing.T) {
	t.Parallel()
	id, key := testKey(t)
	raw, err := EncodeRecoveryKey(id, key)
	if err != nil {
		t.Fatal(err)
	}
	gotID, gotKey, err := DecodeRecoveryKey(raw)
	if err != nil || gotID != id || !reflect.DeepEqual(gotKey, key) {
		t.Fatalf("解回 %s（%v），要 %s", gotID, err, id)
	}
	body := strings.TrimPrefix(raw, "kuramai-key:v1:")
	flip := []byte(body)
	if flip[10] == 'A' {
		flip[10] = 'B'
	} else {
		flip[10] = 'A'
	}
	for name, bad := range map[string]string{
		"改 1 字":    "kuramai-key:v1:" + string(flip),
		"截斷":       raw[:len(raw)-4],
		"缺前綴":      body,
		"非 base64": "kuramai-key:v1:" + body[:len(body)-1] + "*",
	} {
		if _, _, err := DecodeRecoveryKey(bad); !errors.Is(err, ErrCorruptRecoveryKey) {
			t.Errorf("%s 得到 %v，要 ErrCorruptRecoveryKey", name, err)
		}
	}
}
