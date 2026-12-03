package ciclo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 52: o esforço único. O banco é a fonte; a pasta <projeto>/.podium/esforcos/<slug> é artefato. Um esforço que só existe como
// pasta é ADOTADO pela orquestradora que o chama: nasce uma linha de effort (estado executando, sem proposta) e os NN-*.md da pasta são
// registrados em effort_plano. Nenhuma executora antiga é vinculada (só as abertas depois, com plano=). Linha que já existe nunca é
// recriada: id, estado e dono ficam.

// reArquivoPlano reconhece o arquivo de um plano: NN-qualquer-coisa.md (o criar_plano gera NN-plano.md; planos escritos à mão têm nomes livres).
var reArquivoPlano = regexp.MustCompile(`^(\d{1,3})-[^/]+\.md$`)

// NumeroDoPlano devolve o NN do nome de um arquivo de plano (ok=false se o nome não é de plano).
func NumeroDoPlano(arquivo string) (int, bool) {
	m := reArquivoPlano.FindStringSubmatch(filepath.Base(arquivo))
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	return n, n > 0
}

const (
	maxArquivoPlano = 64 << 10
	maxTituloPlano  = 200
	maxDonePlano    = 4000
)

var (
	reTituloPlano  = regexp.MustCompile(`^Plano\s+\d+\s*[—–-]\s*`)
	reProntoQuando = regexp.MustCompile(`(?i)^##\s+Pronto quando\s*$`)
)

// lerPlanoArq extrai o título (1º "# ", sem o prefixo "Plano NN —") e a seção "Pronto quando" de um plano em markdown.
func lerPlanoArq(nome string, md string) (titulo, done string) {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	emDone := false
	var corpo []string
	for _, l := range strings.Split(md, "\n") {
		t := strings.TrimRight(l, " \t")
		switch {
		case titulo == "" && strings.HasPrefix(t, "# "):
			titulo = strings.TrimSpace(reTituloPlano.ReplaceAllString(strings.TrimPrefix(t, "# "), ""))
		case reProntoQuando.MatchString(t):
			emDone = true
		case strings.HasPrefix(t, "## "):
			emDone = false
		case emDone:
			corpo = append(corpo, l)
		}
	}
	if titulo == "" {
		titulo = strings.TrimSuffix(filepath.Base(nome), ".md")
	}
	return cortarUTF8(titulo, maxTituloPlano), cortarUTF8(strings.TrimSpace(strings.Join(corpo, "\n")), maxDonePlano)
}

var reStatusPlano = regexp.MustCompile(`(?i)^\s*Status\s*\(plano[^)]*\)\s*:\s*(conclu[ií]do|arquivado)\b`)

// statusPlanoArq lê a linha "Status (plano NN, dd/mm): concluído|arquivado ..." gravada no .md (a última vale). Devolve "concluido",
// "arquivado" ou "" (sem linha: o plano segue o banco/pendente).
func statusPlanoArq(md string) string {
	est := ""
	for _, l := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		if m := reStatusPlano.FindStringSubmatch(l); m != nil {
			est = "arquivado"
			if strings.HasPrefix(strings.ToLower(m[1]), "conclu") {
				est = "concluido"
			}
		}
	}
	return est
}

// statusDoArquivo lê o status do plano em path (erro de leitura = sem status; o arquivo nunca derruba o estado).
func statusDoArquivo(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxArquivoPlano))
	if err != nil {
		return ""
	}
	return statusPlanoArq(string(b))
}

// pastaDeLeitura devolve a pasta do esforço se ela JÁ existe (no projeto ou na reserva dos dados); nunca cria nada.
func (s *Service) pastaDeLeitura(folder, slug string) string {
	var cands []string
	if filepath.IsAbs(folder) {
		cands = append(cands, filepath.Join(folder, PastaPodium, "esforcos", slug))
	}
	if s.opt.DataDir != "" {
		cands = append(cands, filepath.Join(s.opt.DataDir, "esforcos", slug))
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return ""
}

// registrarPlanos grava no banco os NN-*.md da pasta (só arquivos regulares; link simbólico não entra). Idempotente.
func (s *Service) registrarPlanos(ctx context.Context, e store.Effort, dir string) error {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, en := range ents {
		n, ok := NumeroDoPlano(en.Name())
		if !ok || !en.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, en.Name())
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, maxArquivoPlano))
		f.Close()
		if err != nil {
			continue
		}
		titulo, done := lerPlanoArq(en.Name(), string(b))
		pl := store.EffortPlano{EffortID: e.ID, N: n, Title: titulo, Done: done, Path: path, CreatedAt: s.now()}
		lerCamposPlano(string(b)).paraBanco(&pl) // plano 190: arquivos, recursos e depende_de declarados no .md
		if _, err := s.st.UpsertEffortPlano(ctx, pl); err != nil {
			return err
		}
	}
	return nil
}

// reregistrar atualiza os planos em arquivo de um esforço sem proposta (a pasta pode ter ganhado planos desde a adoção).
func (s *Service) reregistrar(ctx context.Context, e store.Effort) {
	if e.Version != 0 {
		return
	}
	mae, err := s.st.GetSession(ctx, e.OrchestratorID)
	if err != nil {
		return
	}
	if dir := s.pastaDeLeitura(mae.Folder, e.Slug); dir != "" {
		_ = s.registrarPlanos(ctx, e, dir)
	}
}

var muAdocao sync.Mutex // duas adoções do mesmo esforço (criar_plano simultâneos) uma por vez; a linha única é garantida pelo UNIQUE do banco

// Adotar devolve o esforço da orquestradora pelo nome, criando a linha a partir da pasta quando ela só existe como pasta (criar=false)
// ou quando o chamador acabou de escrever nela (criar=true: criar_plano). Esforço de OUTRA orquestradora viva: erro que diz quem é a dona.
func (s *Service) Adotar(ctx context.Context, mae, nome string, criar bool) (store.Effort, error) {
	slug, err := Slug(nome)
	if err != nil {
		return store.Effort{}, invalid("esforco: %v", err)
	}
	muAdocao.Lock()
	defer muAdocao.Unlock()
	if e, err := s.st.GetEffortBySlug(ctx, mae, slug); err == nil {
		s.reregistrar(ctx, e)
		return e, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.Effort{}, err
	}
	m, err := s.st.GetSession(ctx, mae)
	if err != nil {
		return store.Effort{}, mapNF(err)
	}
	if !m.Orchestrator { // só orquestradora adota: executora, decisora e sessão comum seguem vendo "não encontrado"
		return store.Effort{}, ErrNotFound
	}
	outros, err := s.st.ListEffortsBySlug(ctx, slug)
	if err != nil {
		return store.Effort{}, err
	}
	for _, o := range outros {
		if o.OrchestratorID == mae {
			continue
		}
		if dona, err := s.st.GetSession(ctx, o.OrchestratorID); err == nil && dona.EndedAt == nil {
			return store.Effort{}, &ForbiddenError{Msg: fmt.Sprintf("o esforço %q já é da orquestradora %q (id %s), que está viva: para assumi-lo use assumir_esforco (o dono decide)", slug, dona.Title, dona.ID)}
		}
	}
	dir := s.pastaDeLeitura(m.Folder, slug)
	if dir == "" && !criar {
		return store.Effort{}, ErrNotFound
	}
	agora := s.now()
	e, novo, err := s.st.InsertEffort(ctx, store.Effort{ID: api.NewUUIDv7(), OrchestratorID: mae, Slug: slug, Title: strings.TrimSpace(nome),
		State: api.EffortExecutando, CreatedAt: agora, UpdatedAt: agora})
	if err != nil {
		return store.Effort{}, err
	}
	if dir != "" {
		if err := s.registrarPlanos(ctx, e, dir); err != nil {
			return e, err
		}
	}
	if novo {
		s.publicar(ctx, e.ID, api.EventEffortUpdated)
	}
	return e, nil
}

// Planos em arquivo no estado do esforço (leitura): ver montar.
func estadoDaExecutora(x store.EffortSessionRow) string {
	switch {
	case x.Concluded:
		return "concluido"
	case x.Ended:
		return "encerrado"
	}
	return "rodando"
}

// prepararPlanoArquivo valida a abertura de uma executora que cumpre um plano em arquivo (criar_sessao plano=). Esforço que ainda não
// existe é adotado (o criar_plano já o criaria). Só vale em esforço sem proposta e em execução.
func (s *Service) prepararPlanoArquivo(ctx context.Context, req *api.CreateSessionRequest, slug string) (*Vinculo, error) {
	if req.Papel != api.PapelExecutar || req.PlanN < 1 {
		return nil, invalid("plano_arquivo só vale com papel executar e plan_n (o número do arquivo do plano)")
	}
	mae := *req.ParentID
	e, err := s.st.GetEffortBySlug(ctx, mae, slug)
	if errors.Is(err, store.ErrNotFound) {
		e, err = s.Adotar(ctx, mae, slug, true)
	}
	if err != nil {
		return nil, err
	}
	if e.Version > 0 {
		return nil, conflict("o esforço %q tem proposta aprovada (ciclo): abra a executora com papel=executar plano_n=<n da proposta>, não com o arquivo do plano", slug)
	}
	if e.State != api.EffortExecutando {
		return nil, conflict("o esforço %q está em %s: só dá para abrir executora com plano em arquivo em executando", slug, e.State)
	}
	s.reregistrar(ctx, e) // plano 190: os campos do .md valem como estão agora (o plano pode ter sido editado depois de registrado)
	pa, err := s.st.EffortPlanoN(ctx, e.ID, req.PlanN)
	if errors.Is(err, store.ErrNotFound) {
		return nil, invalid("o plano %d não está registrado no esforço %q (arquivo NN-*.md na pasta do esforço)", req.PlanN, slug)
	} else if err != nil {
		return nil, err
	}
	ses, err := s.st.EffortSessions(ctx, e.ID)
	if err != nil {
		return nil, err
	}
	subst := SubstituiDe(ctx) // rotação: a sessão que está sendo trocada não conta como viva
	temExecutora := false
	for _, x := range ses {
		if x.Papel == api.PapelExecutar && x.PlanN == req.PlanN {
			temExecutora = true
			if !x.Ended && !x.Concluded && x.SessionID != subst {
				return nil, conflict("o plano %d já tem executora viva (%s)", req.PlanN, x.SessionID)
			}
		}
	}
	if !temExecutora { // banco vence arquivo: só o plano sem executora é barrado pela linha de status do .md
		if pa, err := s.st.EffortPlanoN(ctx, e.ID, req.PlanN); err == nil {
			if est := statusDoArquivo(pa.Path); est != "" {
				return nil, conflict("o plano %d está %s (linha Status no arquivo): não é trabalho a abrir", req.PlanN, est)
			}
		}
	}
	if err := s.aplicarRegrasDoPlano(ctx, e, pa, ses, subst); err != nil { // plano 190: série, recurso ocupado, dependência pendente
		return nil, err
	}
	return &Vinculo{EffortID: e.ID, Papel: api.PapelExecutar, PlanN: req.PlanN}, nil
}

// planoDoEsforco é planoDe com a volta para o plano em arquivo (esforço sem proposta): a verificação do "Pronto quando" lê o que o
// registro guardou.
func (s *Service) planoDoEsforco(ctx context.Context, e store.Effort, n int) (*api.EffortPlan, error) {
	pl, err := s.planoDe(ctx, e, n)
	if err == nil || e.Version != 0 {
		return pl, err
	}
	p, perr := s.st.EffortPlanoN(ctx, e.ID, n)
	if perr != nil {
		return nil, err
	}
	return &api.EffortPlan{N: p.N, Title: p.Title, Done: p.Done, Risk: api.RiscoPlanoMedio}, nil
}

// ---- assumir_esforco ----

// Perguntar abre, na fila do dono, o pedido de uma orquestradora (queue.Service.Pedir). Ligado pelo daemon; nil = recurso desligado.
type Perguntar func(ctx context.Context, sessionID, texto string) (api.QueueItem, bool, error)

type assumir struct {
	mu       sync.Mutex
	pergunta Perguntar
	pedidos  map[string]assumirPedido // item da fila → o que aprovar faz
}

type assumirPedido struct{ effortID, nova string }

func (s *Service) assumirEstado() *assumir {
	s.assumirOnce.Do(func() { s.assumirSt = &assumir{pedidos: map[string]assumirPedido{}} })
	return s.assumirSt
}

// LigarAssumir liga o pedido ao dono (a fila) para assumir_esforco.
func (s *Service) LigarAssumir(p Perguntar) {
	a := s.assumirEstado()
	a.mu.Lock()
	a.pergunta = p
	a.mu.Unlock()
}

// PedirAssumir (assumir_esforco): a orquestradora nova pede ao dono para ficar com um esforço que é de outra orquestradora viva. Vai à
// fila do dono (pedido_orquestradora, tipo que já existe); aprovado, o esforço passa para ela (AssumirDecidido). Idempotente: o mesmo pedido
// pendente devolve o mesmo item. Esforço que já é dela, ou de orquestradora encerrada, não precisa de pedido.
func (s *Service) PedirAssumir(ctx context.Context, nova, nome string) (api.QueueItem, error) {
	slug, err := Slug(nome)
	if err != nil {
		return api.QueueItem{}, invalid("esforco: %v", err)
	}
	a := s.assumirEstado()
	a.mu.Lock()
	pergunta := a.pergunta
	a.mu.Unlock()
	if pergunta == nil {
		return api.QueueItem{}, conflict("assumir_esforco está desligado neste daemon")
	}
	if _, err := s.st.GetEffortBySlug(ctx, nova, slug); err == nil {
		return api.QueueItem{}, conflict("o esforço %q já é desta orquestradora", slug)
	}
	m, err := s.st.GetSession(ctx, nova)
	if err != nil {
		return api.QueueItem{}, mapNF(err)
	}
	outros, err := s.st.ListEffortsBySlug(ctx, slug)
	if err != nil {
		return api.QueueItem{}, err
	}
	for _, o := range outros {
		dona, err := s.st.GetSession(ctx, o.OrchestratorID)
		if err != nil || dona.EndedAt != nil {
			continue
		}
		texto := fmt.Sprintf("A orquestradora %q (id %s) pede para assumir o esforço %q, que hoje é da orquestradora %q (id %s, ainda viva). Aprovar passa o esforço para ela (planos, estado e histórico seguem; as executoras já abertas continuam reportando à orquestradora de origem). Negar deixa tudo como está.",
			cortarUTF8(m.Title, 80), m.ID, slug, cortarUTF8(dona.Title, 80), dona.ID)
		it, _, err := pergunta(ctx, nova, texto)
		if err != nil {
			return api.QueueItem{}, err
		}
		a.mu.Lock()
		a.pedidos[it.ID] = assumirPedido{effortID: o.ID, nova: nova}
		a.mu.Unlock()
		return it, nil
	}
	return api.QueueItem{}, conflict("o esforço %q não tem outra orquestradora viva: chame estado_esforco e ele é adotado da pasta", slug)
}

// AssumirDecidido é o gancho de decisão da fila: pedido de assumir_esforco aprovado transfere o esforço para a orquestradora que pediu
// (TransferEffort: id, estado e planos preservados; colisão de slug segue a regra de moverEsforco). Negado ou outro item: nada.
func (s *Service) AssumirDecidido(it api.QueueItem) {
	a := s.assumirEstado()
	a.mu.Lock()
	p, ok := a.pedidos[it.ID]
	delete(a.pedidos, it.ID)
	a.mu.Unlock()
	if !ok || it.Status != api.QueueAprovado {
		return
	}
	ctx := context.Background()
	e, movido, err := s.st.TransferEffort(ctx, p.effortID, p.nova, s.now())
	if err != nil {
		log.Printf("podiumd: assumir_esforco: transferir %s para %s: %v", p.effortID, p.nova, err)
		return
	}
	if movido {
		s.publicar(ctx, e.ID, api.EventEffortUpdated)
		s.avisar(ctx, e, "esforco_assumido", fmt.Sprintf("o dono aprovou: o esforço %q agora é seu (use estado_esforco).", e.Slug))
	}
}
