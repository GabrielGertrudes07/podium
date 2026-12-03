package ajuste

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

const (
	maxCorpo       = 64 << 10
	maxCorpoImport = 1 << 20
)

// RegisterRoutes monta as rotas /v1/config* (desenho das Configurações). scopeFrom devolve o dono do token de escopo da requisição
// ("" = token mestre): configuração é do dono, então token de escopo leva 403 (o Guard já nega por padrão; aqui é a segunda trava).
func RegisterRoutes(mux *http.ServeMux, s *Service, scopeFrom func(*http.Request) string) {
	mestre := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if scopeFrom != nil && scopeFrom(r) != "" {
				api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só o token mestre altera a configuração")
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /v1/config/catalogo", mestre(func(w http.ResponseWriter, r *http.Request) {
		cat := s.Catalogo()
		b, err := json.Marshal(cat)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui montar o catálogo")
			return
		}
		sum := sha256.Sum256(b)
		etag := `"` + hex.EncodeToString(sum[:8]) + `"`
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "no-cache")
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(append(b, '\n'))
	}))
	mux.HandleFunc("GET /v1/config", mestre(func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Config(r.Context(), r.URL.Query().Get("projeto"))
		if err != nil {
			erroHTTP(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, v)
	}))
	mux.HandleFunc("PATCH /v1/config", mestre(func(w http.ResponseWriter, r *http.Request) {
		var req api.ConfigPatchRequest
		if !lerCorpo(w, r, maxCorpo, &req) {
			return
		}
		res, err := s.Alterar(r.Context(), req, true)
		if err != nil {
			erroHTTP(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, api.ConfigPatchResponse{Versao: res.Versao, Valores: res.Valores, Impacto: res.Impacto, Lote: res.Lote})
	}))
	mux.HandleFunc("POST /v1/config/simular", mestre(func(w http.ResponseWriter, r *http.Request) {
		var req api.ConfigPatchRequest
		if !lerCorpo(w, r, maxCorpo, &req) {
			return
		}
		res, err := s.Alterar(r.Context(), req, false)
		var inv *ErroInvalido
		if errors.As(err, &inv) && len(inv.Erros) > 0 {
			api.WriteJSON(w, http.StatusOK, api.ConfigSimulacao{Diferencas: []api.ConfigDiferenca{}, Impacto: ImpactoDe(nil), Erros: inv.Erros})
			return
		}
		if err != nil {
			erroHTTP(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, api.ConfigSimulacao{Diferencas: res.Diferencas, Impacto: res.Impacto, Erros: map[string]string{}})
	}))
	mux.HandleFunc("GET /v1/config/historico", mestre(func(w http.ResponseWriter, r *http.Request) {
		limite, _ := strconv.Atoi(r.URL.Query().Get("limite"))
		lotes, err := s.Historico(r.Context(), limite)
		if err != nil {
			erroHTTP(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, api.ConfigHistorico{Lotes: lotes})
	}))
	mux.HandleFunc("POST /v1/config/historico/{lote}/desfazer", mestre(func(w http.ResponseWriter, r *http.Request) {
		res, err := s.Desfazer(r.Context(), r.PathValue("lote"))
		if err != nil {
			erroHTTP(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, api.ConfigPatchResponse{Versao: res.Versao, Valores: res.Valores, Impacto: res.Impacto, Lote: res.Lote})
	}))
	mux.HandleFunc("GET /v1/config/export", mestre(func(w http.ResponseWriter, r *http.Request) {
		arq, err := s.Exportar(r.Context(), r.URL.Query().Get("caminhos") == "1")
		if err != nil {
			erroHTTP(w, err)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="podium-config.json"`)
		api.WriteJSON(w, http.StatusOK, arq)
	}))
	mux.HandleFunc("POST /v1/config/import", mestre(func(w http.ResponseWriter, r *http.Request) {
		modo := r.URL.Query().Get("modo")
		if modo != "simular" && modo != "aplicar" {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "informe ?modo=simular ou ?modo=aplicar")
			return
		}
		corpo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCorpoImport))
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "arquivo grande demais (máximo 1 MB) ou ilegível")
			return
		}
		res, err := s.Importar(r.Context(), corpo, modo == "aplicar")
		if err != nil {
			erroHTTP(w, err)
			return
		}
		if modo == "aplicar" && len(res.Invalidos) > 0 {
			api.WriteJSON(w, http.StatusBadRequest, api.ConfigErros{Error: api.ErrorBody{Code: api.CodeInvalidRequest, Message: "o arquivo tem valores inválidos; nada foi aplicado"}, Erros: res.Invalidos})
			return
		}
		api.WriteJSON(w, http.StatusOK, res)
	}))
}

func lerCorpo(w http.ResponseWriter, r *http.Request, max int64, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"versao": n, "projeto": "...", "valores": {"<chave>": valor | null}}`)
		return false
	}
	return true
}

func erroHTTP(w http.ResponseWriter, err error) {
	var inv *ErroInvalido
	var ver *ErroVersao
	var trv *ErroTravado
	var conf *ErroConflito
	var nf *ErroNaoEncontrado
	switch {
	case errors.As(err, &inv):
		if len(inv.Erros) > 0 {
			api.WriteJSON(w, http.StatusBadRequest, api.ConfigErros{Error: api.ErrorBody{Code: api.CodeInvalidRequest, Message: "alguns valores não valem; nada foi gravado"}, Erros: inv.Erros})
			return
		}
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, inv.Error())
	case errors.As(err, &ver):
		api.WriteJSON(w, http.StatusConflict, api.ConfigConflito{Error: api.ErrorBody{Code: api.CodeVersaoDesatualizada, Message: ver.Error() + "; recarregue e tente de novo"}, Versao: ver.Atual, Valores: ver.Valores.Valores})
	case errors.As(err, &trv):
		api.WriteError(w, http.StatusConflict, api.CodeTravadoPorAmbiente, trv.Msg)
	case errors.As(err, &conf):
		api.WriteError(w, http.StatusConflict, api.CodeConflict, conf.Msg)
	case errors.As(err, &nf):
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, nf.Msg)
	default:
		api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui processar a configuração")
	}
}

// EspelharLegado embrulha o servidor: depois de uma resposta 2xx de uma rota antiga que grava na meta (RotasLegado), traz o valor para a
// tabela ajuste ANTES de os cabeçalhos saírem (o app que lê /v1/config em seguida já enxerga o novo valor e a versão sobe).
func EspelharLegado(s *Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !RotasLegado[r.Method+" "+r.URL.Path] {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(&espelho{ResponseWriter: w, s: s, r: r}, r)
	})
}

type espelho struct {
	http.ResponseWriter
	s       *Service
	r       *http.Request
	enviado bool
}

func (e *espelho) WriteHeader(code int) {
	if !e.enviado {
		e.enviado = true
		if code < 300 {
			_ = e.s.Sincronizar(e.r.Context()) // erro aqui não derruba a resposta: a próxima leitura sincroniza de novo
		}
	}
	e.ResponseWriter.WriteHeader(code)
}

func (e *espelho) Write(b []byte) (int, error) {
	if !e.enviado {
		e.WriteHeader(http.StatusOK)
	}
	return e.ResponseWriter.Write(b)
}
