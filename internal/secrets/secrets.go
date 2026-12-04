// Package secrets 提供 AES-256-GCM 可逆加密，用于密码入 SQLite 前的保护。
// 密文格式：v1:<base64(nonce‖ciphertext)>，nonce 12 字节随机。
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const prefix = "v1:"

type Cipher struct {
	gcm cipher.AEAD
}

func New(key []byte) (*Cipher, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Cipher{gcm: gcm}, nil
}

func (c *Cipher) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, c.gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("生成 nonce 失败: %w", err)
	}
	sealed := c.gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return prefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func (c *Cipher) Decrypt(encoded string) (string, error) {
	if !strings.HasPrefix(encoded, prefix) {
		return "", errors.New("密文格式不受支持")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, prefix))
	if err != nil {
		return "", errors.New("密文 base64 解码失败")
	}
	ns := c.gcm.NonceSize()
	if len(raw) < ns+1 {
		return "", errors.New("密文长度异常")
	}
	plain, err := c.gcm.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", errors.New("解密失败（密钥不符或密文被篡改）")
	}
	return string(plain), nil
}
