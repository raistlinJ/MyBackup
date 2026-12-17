// Copyright © 2026 Jaime C. Acosta

package shares

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
)

const videoResumePrefix = "v1."

type videoResumeGrant struct {
	Path    string
	Session string
}

// SealVideoResume hides the guest cookie in a credential scoped to one video.
// The download route still checks that the underlying guest session is active.
func (s *Store) SealVideoResume(id, path, session string) (string, error) {
	box, err := s.videoResumeCipher()
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(videoResumeGrant{path, session})
	if err != nil {
		return "", err
	}
	return videoResumePrefix + base64.RawURLEncoding.EncodeToString(box.Seal(nil, nil, payload, []byte(id))), nil
}

func (s *Store) OpenVideoResume(id, token string) (path, session string, err error) {
	encoded, valid := strings.CutPrefix(token, videoResumePrefix)
	if !valid || !validHex(id, idBytes) {
		return "", "", ErrUnavailable
	}
	sealed, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", "", ErrUnavailable
	}
	box, err := s.videoResumeCipher()
	if err != nil {
		return "", "", err
	}
	payload, err := box.Open(nil, nil, sealed, []byte(id))
	if err != nil {
		return "", "", ErrUnavailable
	}
	var grant videoResumeGrant
	if err := json.Unmarshal(payload, &grant); err != nil || !validHex(grant.Session, secretBytes) {
		return "", "", ErrUnavailable
	}
	return grant.Path, grant.Session, nil
}

func (s *Store) videoResumeCipher() (cipher.AEAD, error) {
	key := hmac.New(sha256.New, s.linkKey)
	key.Write([]byte("mybackup shared video resume v1"))
	block, err := aes.NewCipher(key.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
