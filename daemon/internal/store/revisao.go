package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// Plano 58: o resultado da última revisão automática de cada PR. A revisora (session) grava; a integradora (ciclo) lê para
// recusar PR sem revisão completa ou com achado grave aberto. Um registro por PR, sempre o do último sha revisado: um push novo
// muda o sha e o registro antigo deixa de valer (a integradora compara com o sha atual do PR quando o conhece).

// RevisaoPR é o que a integradora precisa saber da revisão de um PR.
type RevisaoPR struct {
	SHA      string `json:"sha"`
	Completa bool   `json:"completa"` // a revisora leu 100% dos arquivos do diff (conferido pelo daemon)
	Graves   int    `json:"graves"`   // achados graves publicados nesta revisão
	Lidos    int    `json:"lidos"`
	Total    int    `json:"total"`
	Modelo   string `json:"modelo,omitempty"`
}

func chaveRevisaoPR(pr int) string { return fmt.Sprintf("revisao_ultima:%d", pr) }

// GravarRevisaoPR guarda o resultado da revisão do PR (substitui o anterior).
func (s *Store) GravarRevisaoPR(ctx context.Context, pr int, r RevisaoPR) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.SetMeta(ctx, chaveRevisaoPR(pr), string(b))
}

// RevisaoDoPR devolve a última revisão gravada do PR; ok=false se nunca terminou uma revisão.
func (s *Store) RevisaoDoPR(ctx context.Context, pr int) (r RevisaoPR, ok bool) {
	v, err := s.GetMeta(ctx, chaveRevisaoPR(pr))
	if err != nil || json.Unmarshal([]byte(v), &r) != nil {
		return RevisaoPR{}, false
	}
	return r, true
}
