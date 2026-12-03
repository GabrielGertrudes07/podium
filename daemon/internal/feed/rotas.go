package feed

import (
	"encoding/json"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/remoto"
)

// DispositivoLocal é a chave da marca de quem usa o token mestre (o app do Mac); o celular usa o id do dispositivo.
const DispositivoLocal = "local"

func dispositivo(r *http.Request) string {
	if id := remoto.DeviceID(r); id != "" {
		return id
	}
	return DispositivoLocal
}

// RegisterRoutes registra GET /v1/feed?desde= e POST /v1/feed/visto.
func RegisterRoutes(mux *http.ServeMux, s *Servico) {
	mux.HandleFunc("GET /v1/feed", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.Ler(r.Context(), dispositivo(r), r.URL.Query().Get("desde"))
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		api.WriteJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("POST /v1/feed/visto", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Ate string `json:"ate"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body)
		v, err := s.MarcarVisto(r.Context(), dispositivo(r), body.Ate)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		api.WriteJSON(w, http.StatusOK, api.FeedVisto{VistoEm: v})
	})
}
