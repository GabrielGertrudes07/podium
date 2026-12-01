package anexo

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Handler é POST /v1/sessions/{id}/anexos?name=<nome>: o corpo são os bytes do arquivo (qualquer Content-Type;
// o tipo vem do conteúdo). `vivo` confere a sessão e devolve a pasta dela: erro = a rota o devolve a `falha`; sem erro, pode anexar.
// Imagem e PDF vão para o data-dir; qualquer outro tipo, para <pasta da sessão>/.podium/anexos (plano 25; pasta "" = só imagem e PDF).
func Handler(st *Store, vivo func(ctx context.Context, id string) (pasta string, err error), falha func(w http.ResponseWriter, err error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		pasta, err := vivo(r.Context(), id)
		if err != nil {
			falha(w, err)
			return
		}
		if r.ContentLength > MaxBytes {
			api.WriteError(w, http.StatusRequestEntityTooLarge, api.CodeTooLarge, ErrGrande.Error())
			return
		}
		out, err := st.SaveEm(id, r.URL.Query().Get("name"), r.Body, pasta)
		switch {
		case err == nil:
			api.WriteJSON(w, http.StatusCreated, api.AnexoSalvo{Path: out.Path, Name: out.Nome, Bytes: out.Bytes, Type: out.Tipo})
		case errors.Is(err, ErrGrande):
			api.WriteError(w, http.StatusRequestEntityTooLarge, api.CodeTooLarge, err.Error())
		case errors.Is(err, ErrTipo), errors.Is(err, ErrVazio):
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, err.Error())
		case errors.Is(err, ErrPastaProjeto):
			api.WriteError(w, http.StatusUnprocessableEntity, api.CodeInvalidRequest, err.Error())
		case errors.Is(err, ErrSessao):
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "sessão não encontrada")
		default:
			log.Printf("anexo: %v", err) // detalhe só no log; o dono vê a mensagem genérica
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui gravar o anexo no disco do Podium")
		}
	}
}
