package remoto

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// PushAPI é o que as rotas de push precisam do pacote push (interface para não acoplar e para o fake).
type PushAPI interface {
	PublicKey() string
	Subscribe(ctx context.Context, deviceID, endpoint, p256dh, auth string) error
	Unsubscribe(ctx context.Context, deviceID, endpoint string) error
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo JSON inválido: "+err.Error())
		return false
	}
	return true
}

func internal(w http.ResponseWriter, err error) {
	log.Printf("podiumd: erro interno: %v", err) // nunca token, código nem hash: o erro vem do SQLite
	api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
}

// adminOnly bloqueia o token de dispositivo: celular não administra celular. O token local e o de escopo chegam aqui
// pelo Guard (que já recusa escopo fora de /v1/sessions).
func adminOnly(w http.ResponseWriter, r *http.Request) bool {
	if DeviceID(r) != "" {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só o app do Mac cria, lista e revoga dispositivos")
		return false
	}
	return true
}

// PairURL monta o link de pareamento; o código vai no fragmento (#), que nenhum servidor nem log de proxy recebe.
func (rm *Remote) PairURL(code string) string {
	base := strings.TrimRight(rm.PublicURL, "/")
	if base == "" {
		for _, h := range rm.Hosts {
			if h = strings.TrimSpace(h); h != "" {
				base = "https://" + h
				break
			}
		}
	}
	if base == "" {
		base = "http://127.0.0.1:7420"
		if rm.AddrForLink != "" {
			base = "http://" + rm.AddrForLink
		}
	}
	return base + "/pair#" + code
}

func origem(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// Mount registra as rotas do plano 09 no mux (já atrás da borda e do token, exceto POST /v1/pair).
func (rm *Remote) Mount(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		if !adminOnly(w, r) {
			return
		}
		var req api.CreateDeviceRequest
		if !decode(w, r, &req) {
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" || utf8.RuneCountInString(name) > 80 || !utf8.ValidString(name) {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "o nome do dispositivo precisa ter de 1 a 80 caracteres")
			return
		}
		d, code, exp, err := rm.Svc.Create(r.Context(), name)
		if err != nil {
			internal(w, err)
			return
		}
		api.WriteJSON(w, http.StatusCreated, api.DevicePairing{Device: d, PairURL: rm.PairURL(code), PairCode: code, ExpiresAt: exp})
	})
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		if !adminOnly(w, r) {
			return
		}
		items, err := rm.Svc.List(r.Context())
		if err != nil {
			internal(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, api.DeviceList{Items: items})
	})
	mux.HandleFunc("DELETE /v1/devices/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !adminOnly(w, r) {
			return
		}
		switch err := rm.Svc.Revoke(r.Context(), r.PathValue("id")); {
		case errors.Is(err, ErrNotFound):
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "dispositivo não encontrado")
		case err != nil:
			internal(w, err)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("POST /v1/pair", func(w http.ResponseWriter, r *http.Request) {
		// Só JSON: text/plain de uma página qualquer não precisa de preflight e gastaria o limite de tentativas do dono.
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			api.WriteError(w, http.StatusUnsupportedMediaType, api.CodeInvalidRequest, "envie o pareamento como application/json")
			return
		}
		if rm.Pair != nil {
			if ok, wait := rm.Pair.Allow(origem(r)); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(wait))
				api.WriteError(w, http.StatusTooManyRequests, api.CodeRateLimited, "muitas tentativas de pareamento: espere um minuto")
				return
			}
		}
		var req api.PairRequest
		if !decode(w, r, &req) {
			return
		}
		res, err := rm.Svc.Pair(r.Context(), req.Code)
		switch {
		case errors.Is(err, ErrGone):
			api.WriteError(w, http.StatusGone, api.CodeGone, "código de pareamento inválido, usado ou vencido: gere outro no app do Mac")
		case err != nil:
			internal(w, err)
		default:
			w.Header().Set("Cache-Control", "no-store")
			api.WriteJSON(w, http.StatusOK, res)
		}
	})
	if rm.Push != nil {
		mux.HandleFunc("GET /v1/push/vapid-key", func(w http.ResponseWriter, _ *http.Request) {
			api.WriteJSON(w, http.StatusOK, api.VapidKey{PublicKey: rm.Push.PublicKey()})
		})
		mux.HandleFunc("POST /v1/push/subscribe", func(w http.ResponseWriter, r *http.Request) {
			id := DeviceID(r)
			if id == "" {
				api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só um dispositivo pareado assina notificações")
				return
			}
			var req api.PushSubscribeRequest
			if !decode(w, r, &req) {
				return
			}
			if err := rm.Push.Subscribe(r.Context(), id, req.Endpoint, req.Keys.P256dh, req.Keys.Auth); err != nil {
				var bad *BadSubscription
				if errors.As(err, &bad) {
					api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, bad.Msg)
					return
				}
				internal(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("DELETE /v1/push/subscribe", func(w http.ResponseWriter, r *http.Request) {
			id := DeviceID(r)
			if id == "" {
				api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só um dispositivo pareado gerencia notificações")
				return
			}
			var req api.PushUnsubscribeRequest
			if !decode(w, r, &req) {
				return
			}
			if err := rm.Push.Unsubscribe(r.Context(), id, req.Endpoint); err != nil {
				internal(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
}

// BadSubscription é a assinatura inválida (endpoint que não é https, chaves que não decodificam): vira 400.
type BadSubscription struct{ Msg string }

func (e *BadSubscription) Error() string { return e.Msg }
