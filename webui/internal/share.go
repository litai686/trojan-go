package internal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const SharePrefix = "TGD1:"

const (
	shareVersion = 1
	maxShareSize = 32 * 1024
)

var shareKey = sha256.Sum256([]byte("trojan-go-desktop:profile-share:v1"))

type sharePayload struct {
	Version int           `json:"v"`
	Name    string        `json:"name"`
	Config  ProfileConfig `json:"config"`
}

func EncodeProfile(name string, cfg ProfileConfig) (string, error) {
	body, err := json.Marshal(sharePayload{Version: shareVersion, Name: name, Config: cfg})
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(shareKey[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, body, []byte(SharePrefix))
	return SharePrefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

func DecodeProfile(token string) (string, ProfileConfig, error) {
	compact := compactShareToken(token)
	if compact == "" {
		return "", ProfileConfig{}, errors.New("配置信息为空")
	}
	if len(compact) > maxShareSize {
		return "", ProfileConfig{}, errors.New("配置信息过长")
	}
	if !strings.HasPrefix(compact, SharePrefix) {
		return "", ProfileConfig{}, errors.New("配置信息格式不正确")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(compact, SharePrefix))
	if err != nil {
		return "", ProfileConfig{}, errors.New("配置信息格式不正确")
	}
	block, err := aes.NewCipher(shareKey[:])
	if err != nil {
		return "", ProfileConfig{}, errors.New("解密配置信息失败")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", ProfileConfig{}, errors.New("解密配置信息失败")
	}
	if len(raw) <= gcm.NonceSize() {
		return "", ProfileConfig{}, errors.New("配置信息已损坏")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(SharePrefix))
	if err != nil {
		return "", ProfileConfig{}, errors.New("配置信息已损坏或不是本客户端生成的密文")
	}
	var p sharePayload
	if err := json.Unmarshal(plain, &p); err != nil {
		return "", ProfileConfig{}, errors.New("配置信息内容无效")
	}
	if p.Version != shareVersion {
		return "", ProfileConfig{}, fmt.Errorf("配置信息版本不受支持")
	}
	p.Name = strings.TrimSpace(p.Name)
	if utf8.RuneCountInString(p.Name) > 64 {
		p.Name = string([]rune(p.Name)[:64])
	}
	return p.Name, p.Config, nil
}

func compactShareToken(token string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(token))
}
