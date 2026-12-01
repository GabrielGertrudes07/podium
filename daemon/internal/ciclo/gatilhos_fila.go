package ciclo

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 20: a fila de gatilhos que esperam a vez (uma decisora viva por esforço) sobrevive ao reinício do daemon. Sem tabela nova: um
// arquivo na pasta do esforço, ao lado do ESTADO.md, regravado a cada mudança da fila e apagado quando ela esvazia. O gatilho que já
// virou decisora não está aqui (a sessão dele é do esforço e o resume a retoma); o id do evento segue no arquivo, então reabrir um
// gatilho que o daemon já tinha aberto antes de cair cai na mesma chave de idempotência e não duplica a sessão.

// NomeGatilhos é o arquivo da fila de gatilhos pendentes na pasta do esforço.
const NomeGatilhos = "GATILHOS.json"

type eventoSalvo struct {
	Gatilho string `json:"gatilho"`
	Sessao  string `json:"sessao,omitempty"`
	Texto   string `json:"texto,omitempty"`
	Chave   string `json:"chave,omitempty"`
	Alto    bool   `json:"alto,omitempty"`
	ID      string `json:"id"`
}

// dirDaFila é a pasta do esforço ("" se não deu para resolver: a fila daquele esforço fica só em memória).
func (s *Service) dirDaFila(ctx context.Context, effortID string) string {
	e, err := s.st.GetEffort(ctx, effortID)
	if err != nil {
		return ""
	}
	mae, err := s.st.GetSession(ctx, e.OrchestratorID)
	if err != nil {
		return ""
	}
	dir, err := PastaDoEsforco(mae.Folder, s.opt.DataDir, e.Slug)
	if err != nil {
		return ""
	}
	return dir
}

// persistir grava (ou apaga, se vazia) a fila do esforço. Chamar com d.mu preso. Falha só é registrada: a fila em memória segue valendo.
func (d *decisoras) persistir(effortID string) {
	dir := d.dirs[effortID]
	if dir == "" {
		return
	}
	path := filepath.Join(dir, NomeGatilhos)
	if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSymlink != 0 {
		log.Printf("podiumd: %s é um link simbólico: não escrevo", path)
		return
	}
	if len(d.fila[effortID]) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			log.Printf("podiumd: fila de gatilhos do esforço %s: %v", effortID, err)
		}
		return
	}
	var lista []eventoSalvo
	for _, e := range d.fila[effortID] {
		lista = append(lista, eventoSalvo{e.Gatilho, e.Sessao, e.Texto, e.Chave, e.Alto, e.id})
	}
	b, _ := json.Marshal(lista)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		log.Printf("podiumd: fila de gatilhos do esforço %s: %v", effortID, err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		log.Printf("podiumd: fila de gatilhos do esforço %s: %v", effortID, err)
	}
}

// carregar traz para a memória a fila gravada do esforço, uma vez só (as seguintes são no-op). Chamar com d.mu preso. Vem antes de
// qualquer gravação (Gatilho, RetomarGatilhos): persistir regrava o arquivo inteiro com o que está em memória, então um gatilho que
// chegasse antes de RetomarGatilhos ler o arquivo apagaria a fila salva. Arquivo ilegível ou gatilho desconhecido é descartado com aviso.
func (d *decisoras) carregar(effortID, dir string) {
	if dir == "" || d.carregados[effortID] {
		return
	}
	d.carregados[effortID] = true
	d.dirs[effortID] = dir
	b, err := os.ReadFile(filepath.Join(dir, NomeGatilhos))
	if err != nil {
		return
	}
	var lista []eventoSalvo
	if err := json.Unmarshal(b, &lista); err != nil {
		log.Printf("podiumd: fila de gatilhos do esforço %s ilegível, descartada: %v", effortID, err)
		return
	}
	// os salvos vêm na frente do que chegou depois do reinício: é a ordem em que entraram
	var salvos []Evento
	for _, x := range lista {
		ev := Evento{Gatilho: x.Gatilho, Sessao: x.Sessao, Texto: limitarTexto(x.Texto, maxTextoEvento), Chave: x.Chave, Alto: x.Alto, id: x.ID}
		if _, ok := guiaDoGatilho[ev.Gatilho]; !ok || ev.id == "" || d.vistos[effortID+"|"+ev.dedup()] {
			continue
		}
		d.vistos[effortID+"|"+ev.dedup()] = true
		salvos = append(salvos, ev)
	}
	d.fila[effortID] = append(salvos, d.fila[effortID]...)
}

// RetomarGatilhos (chamar uma vez, depois de LigarDecisora): recarrega a fila gravada dos esforços ainda abertos e reabre a decisora
// do primeiro de cada um. Arquivo ilegível ou gatilho desconhecido é descartado com aviso (nunca trava o início do daemon).
func (s *Service) RetomarGatilhos(ctx context.Context) {
	d := s.decisoraEstado()
	if d == nil || s.opt.Abrir == nil {
		return
	}
	es, err := s.st.ListEfforts(ctx, "")
	if err != nil {
		log.Printf("podiumd: fila de gatilhos: %v", err)
		return
	}
	for _, e := range es {
		if e.State == api.EffortConcluido || e.State == api.EffortRecusado {
			continue
		}
		dir := s.dirDaFila(ctx, e.ID)
		if dir == "" {
			continue
		}
		d.mu.Lock()
		d.carregar(e.ID, dir)
		d.persistir(e.ID)
		temFila := len(d.fila[e.ID]) > 0
		d.mu.Unlock()
		if temFila {
			id := e.ID
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				s.avancarDecisora(context.Background(), id)
			}()
		}
	}
}
