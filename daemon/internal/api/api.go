// Package api expõe a API HTTP do daemon.
package api

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
)

// Version é preenchida no build (-ldflags) quando houver release.
var Version = "dev"

// NewHandler monta as rotas do daemon.
func NewHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": Version})
	})
	return mux
}

// ValidateBind recusa endereços que expõem o daemon fora da máquina/Tailscale.
// Regra do projeto: nunca ouvir em 0.0.0.0, [::] ou porta sem host.
func ValidateBind(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("endereço inválido %q: %w", addr, err)
	}
	if host == "" {
		return fmt.Errorf("endereço %q sem host: informe 127.0.0.1 ou o IP do Tailscale", addr)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("host %q deve ser um IP", host)
	}
	if ip.IsUnspecified() {
		return fmt.Errorf("endereço %q expõe o daemon em todas as interfaces", addr)
	}
	return nil
}
