// Package push envia Web Push (RFC 8030, cifra RFC 8291 aes128gcm, VAPID RFC 8292) aos celulares pareados.
// Implementação mínima só com a biblioteca padrão: o corpo é sempre um de poucos textos fixos (ver mensagens.go).
package push

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var b64 = base64.RawURLEncoding

// decodeB64 aceita base64url com ou sem preenchimento (o navegador manda sem).
func decodeB64(s string) ([]byte, error) { return b64.DecodeString(strings.TrimRight(s, "=")) }

// Keys é o par VAPID: a privada fica em <data-dir>/vapid.key (modo 600); a pública (65 bytes) vai ao navegador.
type Keys struct {
	priv *ecdsa.PrivateKey
	pub  string // base64url do ponto não comprimido
}

// LoadOrCreateKeys lê <dir>/vapid.key (32 bytes em base64url); se não existir, gera e grava com modo 600.
func LoadOrCreateKeys(dir string) (*Keys, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "vapid.key")
	if b, err := os.ReadFile(path); err == nil {
		if d, err := decodeB64(strings.TrimSpace(string(b))); err == nil && len(d) == 32 {
			return keysFrom(d)
		}
		return nil, fmt.Errorf("%s inválido: apague o arquivo para gerar outro par (as assinaturas de push precisam refazer)", path)
	}
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	d := k.Bytes()
	if err := os.WriteFile(path, []byte(b64.EncodeToString(d)+"\n"), 0o600); err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, err
	}
	return keysFrom(d)
}

func keysFrom(d []byte) (*Keys, error) {
	priv, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), d)
	if err != nil {
		return nil, err
	}
	k, err := ecdh.P256().NewPrivateKey(d)
	if err != nil {
		return nil, err
	}
	return &Keys{priv: priv, pub: b64.EncodeToString(k.PublicKey().Bytes())}, nil
}

// PublicKey é a chave pública para PushManager.subscribe (applicationServerKey).
func (k *Keys) PublicKey() string { return k.pub }

// authorization monta o cabeçalho "vapid t=<jwt>, k=<chave>" para o serviço de push do endpoint (aud = origem dele).
func (k *Keys) authorization(aud, subject string, now time.Time) (string, error) {
	head, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "ES256"})
	claims, _ := json.Marshal(map[string]any{"aud": aud, "exp": now.Add(12 * time.Hour).Unix(), "sub": subject})
	signing := b64.EncodeToString(head) + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, k.priv, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64) // r||s, 32 bytes cada (formato do JWS)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + signing + "." + b64.EncodeToString(sig) + ", k=" + k.pub, nil
}
