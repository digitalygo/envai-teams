package pii

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
)

const envelopeVersion = 1

const (
	recordScope = "scope"
	recordTurn  = "turn"
)

type Keyring struct {
	currentID string
	current   []byte
	previous  map[string][]byte
}

type envelope struct {
	Version    int    `json:"v"`
	KeyID      string `json:"kid"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ct"`
}

func NewKeyring(keyID, encodedKey string) (*Keyring, error) {
	return NewKeyringWithPrevious(keyID, encodedKey, nil)
}

func NewKeyringWithPrevious(keyID, encodedKey string, previous map[string]string) (*Keyring, error) {
	if !validKeyID(keyID) {
		return nil, ErrInvalidKey
	}
	current, err := decodeKEK(encodedKey)
	if err != nil {
		return nil, ErrInvalidKey
	}
	keys := make(map[string][]byte, len(previous))
	for id, encoded := range previous {
		if id == keyID || !validKeyID(id) {
			return nil, ErrInvalidKey
		}
		key, decodeErr := decodeKEK(encoded)
		if decodeErr != nil {
			return nil, ErrInvalidKey
		}
		keys[id] = key
	}
	return &Keyring{currentID: keyID, current: current, previous: keys}, nil
}

func validKeyID(keyID string) bool {
	if keyID == "" || len(keyID) > 64 {
		return false
	}
	for _, r := range keyID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == ':' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func decodeKEK(encoded string) ([]byte, error) {
	trimmed := bytes.TrimSpace([]byte(encoded))
	key, err := base64.StdEncoding.DecodeString(string(trimmed))
	if err != nil {
		key, err = base64.RawStdEncoding.DecodeString(string(trimmed))
	}
	if err != nil || len(key) != 32 {
		return nil, ErrInvalidKey
	}
	return key, nil
}

func (k *Keyring) encrypt(kind string, scope Scope, turnID string, revision int64, value any) (string, error) {
	plaintext, err := json.Marshal(value)
	if err != nil {
		return "", ErrCorrupt
	}
	block, err := aes.NewCipher(k.current)
	if err != nil {
		return "", ErrCorrupt
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", ErrCorrupt
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", ErrCorrupt
	}
	ciphertext := gcm.Seal(nil, nonce, plaintext, recordAAD(kind, scope, turnID, revision))
	encoded, err := json.Marshal(envelope{
		Version:    envelopeVersion,
		KeyID:      k.currentID,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	})
	if err != nil {
		return "", ErrCorrupt
	}
	return string(encoded), nil
}

func (k *Keyring) decrypt(kind string, scope Scope, turnID string, revision int64, encoded string, value any) error {
	var wrapped envelope
	if err := json.Unmarshal([]byte(encoded), &wrapped); err != nil {
		return ErrCorrupt
	}
	if wrapped.Version != envelopeVersion || wrapped.KeyID == "" || wrapped.Nonce == "" || wrapped.Ciphertext == "" {
		return ErrCorrupt
	}
	key := k.current
	if wrapped.KeyID != k.currentID {
		previous, found := k.previous[wrapped.KeyID]
		if !found {
			return ErrCorrupt
		}
		key = previous
	}
	nonce, err := base64.StdEncoding.DecodeString(wrapped.Nonce)
	if err != nil {
		return ErrCorrupt
	}
	ciphertext, err := base64.StdEncoding.DecodeString(wrapped.Ciphertext)
	if err != nil {
		return ErrCorrupt
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return ErrCorrupt
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(nonce) != gcm.NonceSize() || len(ciphertext) < gcm.Overhead() {
		return ErrCorrupt
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, recordAAD(kind, scope, turnID, revision))
	if err != nil {
		return ErrCorrupt
	}
	if err = json.Unmarshal(plaintext, value); err != nil {
		return ErrCorrupt
	}
	return nil
}

func recordAAD(kind string, scope Scope, turnID string, revision int64) []byte {
	var buffer bytes.Buffer
	buffer.WriteString("envai-pii-record-v2")
	writeAADField(&buffer, kind)
	writeAADField(&buffer, scope.ProjectID)
	writeAADField(&buffer, scope.WorkspaceID)
	writeAADField(&buffer, scope.ChatID)
	writeAADField(&buffer, turnID)
	var revisionBytes [8]byte
	binary.BigEndian.PutUint64(revisionBytes[:], uint64(revision))
	buffer.Write(revisionBytes[:])
	return buffer.Bytes()
}

func writeAADField(buffer *bytes.Buffer, value string) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(value)))
	buffer.Write(length[:])
	buffer.WriteString(value)
}
