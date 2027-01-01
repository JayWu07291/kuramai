package cliproto

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const ProtocolVersion = 2

type Outcome string

const (
	OutcomeOK      Outcome = "ok"
	OutcomePartial Outcome = "partial"
	OutcomeError   Outcome = "error"
)

const (
	ExitOK         = 0
	ExitError      = 1
	ExitUsage      = 2
	ExitDiverged   = 3
	ExitAuthFailed = 4
	ExitPartial    = 5
)

type Envelope struct {
	ProtocolVersion int             `json:"protocol_version"`
	Outcome         Outcome         `json:"outcome"`
	Data            json.RawMessage `json:"data,omitempty"`
	Sync            *SyncResult     `json:"sync"`
	Error           *Error          `json:"error"`
}

type SyncResult struct {
	PullUpdated bool   `json:"pull_updated"`
	Uploaded    bool   `json:"uploaded"`
	Seq         uint64 `json:"seq"`
	Error       *Error `json:"error"`
}

type HelpResult struct {
	Help string `json:"help"`
}

func OKEnvelope(data any, sync *SyncResult) (Envelope, error) {
	raw, err := encodeData(data)
	return Envelope{ProtocolVersion: ProtocolVersion, Outcome: OutcomeOK, Data: raw, Sync: sync}, err
}

func PartialEnvelope(data any, sync *SyncResult, cause *Error) (Envelope, error) {
	raw, err := encodeData(data)
	return Envelope{ProtocolVersion: ProtocolVersion, Outcome: OutcomePartial, Data: raw, Sync: sync, Error: cause}, err
}

func ErrorEnvelope(cause *Error) Envelope {
	return Envelope{ProtocolVersion: ProtocolVersion, Outcome: OutcomeError, Error: cause}
}

func (e Envelope) ExitCode() int {
	switch e.Outcome {
	case OutcomeOK:
		return ExitOK
	case OutcomePartial:
		return ExitPartial
	default:
		return e.Error.ExitCode()
	}
}

func (e Envelope) Write(w io.Writer) error {
	raw, err := marshal(e)
	if err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return buf.Bytes(), err
}

func encodeData(data any) (json.RawMessage, error) {
	raw, err := marshal(data)
	if err != nil {
		return nil, err
	}
	raw = bytes.TrimSpace(raw)
	if isNull(raw) {
		return nil, errors.New("回應缺少 data")
	}
	return raw, nil
}

func isNull(raw json.RawMessage) bool {
	return len(raw) == 0 || string(raw) == "null"
}

func decodeEnvelope(resp Response) (Envelope, error) {
	raw, err := singleValue(resp.Stdout)
	if err != nil {
		return Envelope{}, err
	}
	var head *struct {
		ProtocolVersion int `json:"protocol_version"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return Envelope{}, fmt.Errorf("%w：%w", ErrInvalidOutput, err)
	}
	if head == nil {
		return Envelope{}, fmt.Errorf("%w：內容是 null", ErrInvalidOutput)
	}
	if head.ProtocolVersion != ProtocolVersion {
		return Envelope{}, fmt.Errorf("%w：收到 %d，支援 %d", ErrUnsupportedProtocol, head.ProtocolVersion, ProtocolVersion)
	}
	var env Envelope
	var keys map[string]json.RawMessage
	if err := errors.Join(json.Unmarshal(raw, &env), json.Unmarshal(raw, &keys)); err != nil {
		return Envelope{}, fmt.Errorf("%w：%w", ErrInvalidOutput, err)
	}
	if err := errors.Join(checkKeys(keys, env.Outcome), env.check(resp.ExitCode)); err != nil {
		return Envelope{}, fmt.Errorf("%w：%w", ErrInconsistentEnvelope, err)
	}
	return env, nil
}

func checkKeys(keys map[string]json.RawMessage, outcome Outcome) error {
	for _, key := range []string{"protocol_version", "outcome", "sync", "error"} {
		if _, ok := keys[key]; !ok {
			return fmt.Errorf("封套缺少 %s", key)
		}
	}
	if _, hasData := keys["data"]; hasData == (outcome == OutcomeError) {
		return fmt.Errorf("outcome %s 的 data 存在=%t", outcome, hasData)
	}
	return nil
}

func singleValue(stdout []byte) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(stdout))
	var raw json.RawMessage
	err := dec.Decode(&raw)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, ErrTruncatedOutput
	}
	if err != nil {
		return nil, fmt.Errorf("%w：%w", ErrInvalidOutput, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w：封套後還有其他內容", ErrInvalidOutput)
	}
	return raw, nil
}

func (e Envelope) check(exitCode int) error {
	hasData := !isNull(e.Data)
	switch e.Outcome {
	case OutcomeOK:
		if !hasData || e.Error != nil || (e.Sync != nil && e.Sync.Error != nil) {
			return errors.New("ok 必須帶 data 且不得帶錯誤")
		}
	case OutcomePartial:
		if !hasData || e.Error == nil {
			return errors.New("partial 必須同時帶 data 與 error")
		}
		if e.Error.Code == CodeSyncIncomplete && (e.Sync == nil || e.Sync.Error == nil) {
			return errors.New("SYNC_INCOMPLETE 必須帶 sync.error")
		}
	case OutcomeError:
		if hasData || e.Error == nil {
			return errors.New("error 必須帶 error 且不得帶 data")
		}
	default:
		return fmt.Errorf("不認得的 outcome %q", e.Outcome)
	}
	if e.Error != nil {
		if err := e.Error.validate(); err != nil {
			return err
		}
	}
	if e.Sync != nil && e.Sync.Error != nil {
		if err := e.Sync.Error.validate(); err != nil {
			return err
		}
	}
	if want := e.ExitCode(); exitCode != want {
		return fmt.Errorf("outcome %s 的 exit code 是 %d，要 %d", e.Outcome, exitCode, want)
	}
	return nil
}
